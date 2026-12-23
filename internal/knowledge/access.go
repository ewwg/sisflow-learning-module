// Package knowledge is the centralized, read-only access layer for the SisFlow KB.
// Writers and Git synchronization are deliberately kept outside this package.
package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotFound         = errors.New("knowledge item not found")
	ErrInvalidRequest   = errors.New("invalid knowledge request")
	ErrCandidateChanged = errors.New("knowledge candidate changed after authorization")
)

type Audience string

const (
	AudienceInternal Audience = "internal"
	AudiencePublic   Audience = "public"
)

// AccessPolicy is resolved by trusted server code, never from an LLM/client payload.
// Private material is excluded unless an explicitly authorized caller sets IncludePrivate.
type AccessPolicy struct {
	Audience       Audience
	IncludePrivate bool
}

func (p AccessPolicy) validate() error {
	if p.Audience != AudienceInternal && p.Audience != AudiencePublic {
		return fmt.Errorf("%w: unsupported audience", ErrInvalidRequest)
	}
	return nil
}

type Store struct{ DB *sql.DB }

type SearchRequest struct {
	Query  string
	Limit  int
	Offset int
	Policy AccessPolicy
}

// SearchCandidate contains only the minimum server-side metadata required to
// authorize a KB resource. It deliberately contains no title, summary, body,
// snippets, or relation data. Content is loaded only after authorization.
type SearchCandidate struct {
	Kind       string
	Code       string
	Status     string
	Visibility string
	Version    int
	VersionID  int64
	UpdatedAt  time.Time
}

type SearchHit struct {
	Kind          string          `json:"kind"`
	Code          string          `json:"code"`
	Title         string          `json:"title"`
	Summary       string          `json:"summary"`
	Body          string          `json:"body_md"`
	BodyTruncated bool            `json:"body_truncated,omitempty"`
	Status        string          `json:"status"`
	Visibility    string          `json:"visibility"`
	Version       int             `json:"version,omitempty"`
	UpdatedAt     time.Time       `json:"updated_at"`
	TopicCode     string          `json:"topic_code,omitempty"`
	DomainCode    string          `json:"domain_code,omitempty"`
	Relations     json.RawMessage `json:"relations,omitempty"`
}

type Document struct {
	ID          int64     `json:"id"`
	Code        string    `json:"code"`
	Title       string    `json:"title"`
	Type        string    `json:"document_type"`
	Summary     string    `json:"summary"`
	Status      string    `json:"status"`
	Visibility  string    `json:"visibility"`
	VersionID   int64     `json:"version_id"`
	VersionNo   int       `json:"version_no"`
	ContentMD   string    `json:"content_md"`
	ContentHash string    `json:"content_hash"`
	GitCommit   string    `json:"git_commit_sha"`
	GitBlob     string    `json:"git_blob_sha"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// normalizeSearchRequest is deliberately database-independent so request
// validation remains covered even when integration tests have no PostgreSQL.
func normalizeSearchRequest(req SearchRequest) (query string, limit, offset int, err error) {
	query = strings.TrimSpace(req.Query)
	if query == "" {
		return "", 0, 0, fmt.Errorf("%w: query is required", ErrInvalidRequest)
	}
	limit = req.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		return "", 0, 0, fmt.Errorf("%w: limit must not exceed 100", ErrInvalidRequest)
	}
	offset = req.Offset
	if offset < 0 || offset > 1000000 {
		return "", 0, 0, fmt.Errorf("%w: offset is out of range", ErrInvalidRequest)
	}
	return query, limit, offset, nil
}

// SearchCandidates performs lexical retrieval without returning any KB content.
// Status and visibility are intentionally not filtered here: the universal
// Policy Engine is the only component that decides whether a candidate may be
// read. Archived records remain outside the searchable resource lifecycle.
func (s *Store) SearchCandidates(ctx context.Context, query string, limit, offset int) ([]SearchCandidate, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("knowledge database is not configured")
	}
	q, limit, offset, err := normalizeSearchRequest(SearchRequest{Query: query, Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}

	const searchQuery = `
		SELECT kind,code,status,visibility,version,version_id,updated_at
		FROM (
			SELECT 'note'::text AS kind,n.code,n.status,n.visibility,n.version,
			       0::bigint AS version_id,n.updated_at,
			       CASE WHEN n.status='canonical' THEN 0 ELSE 1 END AS status_rank,
			       n.importance AS importance_rank
			FROM public.kb_notes n
			WHERE n.archived_at IS NULL
			  AND (n.body_tsv @@ plainto_tsquery('russian',$1)
			       OR n.title ILIKE '%'||$1||'%'
			       OR n.code ILIKE '%'||$1||'%')
			UNION ALL
			SELECT 'document'::text AS kind,d.code,d.status,d.visibility,
			       v.version_no AS version,v.id AS version_id,d.updated_at,
			       CASE WHEN d.status='canonical' THEN 0 ELSE 1 END AS status_rank,
			       0 AS importance_rank
			FROM public.kb_documents d
			JOIN public.kb_document_versions v ON v.id=d.current_version_id
			JOIN public.kb_document_search ds ON ds.document_id=d.id AND ds.version_id=v.id
			WHERE d.archived_at IS NULL
			  AND (ds.content_tsv @@ plainto_tsquery('russian',$1)
			       OR d.title ILIKE '%'||$1||'%'
			       OR d.code ILIKE '%'||$1||'%')
		) candidates
		ORDER BY status_rank,importance_rank DESC,updated_at DESC,kind,code
		LIMIT $2 OFFSET $3`
	rows, err := s.DB.QueryContext(ctx, searchQuery, q, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("search knowledge candidates: %w", err)
	}
	defer rows.Close()
	out := make([]SearchCandidate, 0)
	for rows.Next() {
		var candidate SearchCandidate
		if err := rows.Scan(&candidate.Kind, &candidate.Code, &candidate.Status, &candidate.Visibility,
			&candidate.Version, &candidate.VersionID, &candidate.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan knowledge candidate: %w", err)
		}
		out = append(out, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate knowledge candidates: %w", err)
	}
	return out, nil
}

// LoadCandidateContent loads the content of a candidate only after its caller
// has received an allow decision from the Policy Engine. The candidate's
// status, visibility and version are rechecked in the same SQL statement that
// reads the body, preventing stale authorization from being applied after a
// resource update. Relations are deliberately not loaded here.
func (s *Store) LoadCandidateContent(ctx context.Context, candidate SearchCandidate) (SearchHit, error) {
	if s == nil || s.DB == nil {
		return SearchHit{}, errors.New("knowledge database is not configured")
	}
	candidate.Code = strings.TrimSpace(candidate.Code)
	if candidate.Code == "" || candidate.Status == "" || candidate.Visibility == "" || candidate.Version < 1 {
		return SearchHit{}, fmt.Errorf("%w: incomplete knowledge candidate", ErrInvalidRequest)
	}
	var hit SearchHit
	var err error
	switch candidate.Kind {
	case "note":
		err = s.DB.QueryRowContext(ctx, `
			SELECT 'note',n.code,n.title,COALESCE(n.summary,''),left(n.body_md,8000),
			       (length(n.body_md)>8000),n.status,n.visibility,n.version,n.updated_at,
			       t.code,dm.code
			FROM public.kb_notes n
			JOIN public.kb_topics t ON t.id=n.topic_id
			JOIN public.kb_domains dm ON dm.id=t.domain_id
			WHERE n.code=$1 AND n.archived_at IS NULL
			  AND n.status=$2 AND n.visibility=$3 AND n.version=$4 AND n.updated_at=$5`,
			candidate.Code, candidate.Status, candidate.Visibility, candidate.Version, candidate.UpdatedAt).
			Scan(&hit.Kind, &hit.Code, &hit.Title, &hit.Summary, &hit.Body, &hit.BodyTruncated,
				&hit.Status, &hit.Visibility, &hit.Version, &hit.UpdatedAt, &hit.TopicCode, &hit.DomainCode)
	case "document":
		if candidate.VersionID < 1 {
			return SearchHit{}, fmt.Errorf("%w: document candidate has no immutable version id", ErrInvalidRequest)
		}
		err = s.DB.QueryRowContext(ctx, `
			SELECT 'document',d.code,d.title,COALESCE(d.summary,''),left(v.content_md,8000),
			       (length(v.content_md)>8000),d.status,d.visibility,v.version_no,d.updated_at,
			       ''::text,''::text
			FROM public.kb_documents d
			JOIN public.kb_document_versions v ON v.id=d.current_version_id
			WHERE d.code=$1 AND d.archived_at IS NULL
			  AND d.status=$2 AND d.visibility=$3 AND v.version_no=$4
			  AND v.id=$5 AND d.updated_at=$6`,
			candidate.Code, candidate.Status, candidate.Visibility, candidate.Version,
			candidate.VersionID, candidate.UpdatedAt).
			Scan(&hit.Kind, &hit.Code, &hit.Title, &hit.Summary, &hit.Body, &hit.BodyTruncated,
				&hit.Status, &hit.Visibility, &hit.Version, &hit.UpdatedAt, &hit.TopicCode, &hit.DomainCode)
	default:
		return SearchHit{}, fmt.Errorf("%w: unsupported candidate kind %q", ErrInvalidRequest, candidate.Kind)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return SearchHit{}, ErrCandidateChanged
	}
	if err != nil {
		return SearchHit{}, fmt.Errorf("load authorized knowledge content %s:%s: %w", candidate.Kind, candidate.Code, err)
	}
	hit.Relations = json.RawMessage(`[]`)
	return hit, nil
}

func (s *Store) Search(ctx context.Context, req SearchRequest) ([]SearchHit, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("knowledge database is not configured")
	}
	if err := req.Policy.validate(); err != nil {
		return nil, err
	}
	q, limit, offset, err := normalizeSearchRequest(req)
	if err != nil {
		return nil, err
	}

	visibility := "n.visibility IN ('internal','public')"
	if req.Policy.Audience == AudiencePublic {
		visibility = "n.visibility='public'"
	}
	if req.Policy.IncludePrivate {
		visibility = "TRUE"
	}
	docVisibility := "d.visibility IN ('internal','public')"
	if req.Policy.Audience == AudiencePublic {
		docVisibility = "d.visibility='public'"
	}
	if req.Policy.IncludePrivate {
		docVisibility = "TRUE"
	}

	query := `SELECT kind,code,title,summary,body_md,body_truncated,status,visibility,version,updated_at,topic_code,domain_code,relations
	FROM (
	 SELECT 'note'::text AS kind,n.code,n.title,COALESCE(n.summary,'') AS summary,left(n.body_md,8000) AS body_md,(length(n.body_md)>8000) AS body_truncated,n.status,n.visibility,n.version,n.updated_at,
	        t.code AS topic_code,dm.code AS domain_code,
	        COALESCE((SELECT jsonb_agg(jsonb_build_object('code',linked.code,'relation',l.relation,'direction','out') ORDER BY linked.code,l.relation)
	          FROM public.kb_links l JOIN public.kb_notes linked ON linked.id=l.to_note_id
	          WHERE l.from_note_id=n.id AND linked.archived_at IS NULL),'[]'::jsonb) AS relations,
	        CASE WHEN n.status='canonical' THEN 0 ELSE 1 END AS status_rank,n.importance AS importance_rank
	 FROM public.kb_notes n JOIN public.kb_topics t ON t.id=n.topic_id JOIN public.kb_domains dm ON dm.id=t.domain_id
	 WHERE n.archived_at IS NULL AND n.status IN ('reviewed','canonical') AND ` + visibility + `
	   AND (n.body_tsv @@ plainto_tsquery('russian',$1) OR n.title ILIKE '%'||$1||'%' OR n.code ILIKE '%'||$1||'%')
	 UNION ALL
	 SELECT 'document'::text AS kind,d.code,d.title,d.summary,left(v.content_md,8000) AS body_md,(length(v.content_md)>8000) AS body_truncated,d.status,d.visibility,v.version_no,d.updated_at,
	        NULL::text AS topic_code,NULL::text AS domain_code,
	        COALESCE((SELECT jsonb_agg(jsonb_build_object('code',other.code,'relation',l.relation) ORDER BY other.code,l.relation)
	          FROM public.kb_document_links l JOIN public.kb_documents other ON other.id=l.to_document_id
	          WHERE l.from_document_id=d.id AND other.archived_at IS NULL),'[]'::jsonb) AS relations,
	        CASE WHEN d.status='canonical' THEN 0 ELSE 1 END AS status_rank,0 AS importance_rank
	 FROM public.kb_documents d JOIN public.kb_document_versions v ON v.id=d.current_version_id
	 JOIN public.kb_document_search ds ON ds.document_id=d.id AND ds.version_id=v.id
	 WHERE d.archived_at IS NULL AND d.status IN ('reviewed','canonical') AND ` + docVisibility + `
	   AND (ds.content_tsv @@ plainto_tsquery('russian',$1) OR d.title ILIKE '%'||$1||'%' OR d.code ILIKE '%'||$1||'%')
	) hits ORDER BY status_rank,importance_rank DESC,updated_at DESC,kind,code LIMIT $2 OFFSET $3`
	rows, err := s.DB.QueryContext(ctx, query, q, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("search knowledge: %w", err)
	}
	defer rows.Close()
	out := make([]SearchHit, 0)
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.Kind, &h.Code, &h.Title, &h.Summary, &h.Body, &h.BodyTruncated, &h.Status, &h.Visibility, &h.Version, &h.UpdatedAt, &h.TopicCode, &h.DomainCode, &h.Relations); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) GetNote(ctx context.Context, code string, policy AccessPolicy) (SearchHit, error) {
	if s == nil || s.DB == nil {
		return SearchHit{}, errors.New("knowledge database is not configured")
	}
	if err := policy.validate(); err != nil {
		return SearchHit{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return SearchHit{}, fmt.Errorf("%w: code is required", ErrInvalidRequest)
	}
	visibility := "n.visibility IN ('internal','public')"
	if policy.Audience == AudiencePublic {
		visibility = "n.visibility='public'"
	}
	if policy.IncludePrivate {
		visibility = "TRUE"
	}
	var h SearchHit
	err := s.DB.QueryRowContext(ctx, `SELECT 'note',n.code,n.title,COALESCE(n.summary,''),left(n.body_md,8000),(length(n.body_md)>8000),n.status,n.visibility,n.version,n.updated_at,t.code,d.code,
	 COALESCE((SELECT jsonb_agg(jsonb_build_object('code',x.code,'relation',l.relation,'direction','out') ORDER BY x.code,l.relation)
	 FROM public.kb_links l JOIN public.kb_notes x ON x.id=l.to_note_id WHERE l.from_note_id=n.id AND x.archived_at IS NULL),'[]'::jsonb)
	 FROM public.kb_notes n JOIN public.kb_topics t ON t.id=n.topic_id JOIN public.kb_domains d ON d.id=t.domain_id
	 WHERE n.code=$1 AND n.archived_at IS NULL AND n.status IN ('reviewed','canonical') AND `+visibility, code).
		Scan(&h.Kind, &h.Code, &h.Title, &h.Summary, &h.Body, &h.BodyTruncated, &h.Status, &h.Visibility, &h.Version, &h.UpdatedAt, &h.TopicCode, &h.DomainCode, &h.Relations)
	if errors.Is(err, sql.ErrNoRows) {
		return SearchHit{}, ErrNotFound
	}
	if err != nil {
		return SearchHit{}, err
	}
	return h, nil
}

func (s *Store) GetDocument(ctx context.Context, code string, policy AccessPolicy) (Document, error) {
	if s == nil || s.DB == nil {
		return Document{}, errors.New("knowledge database is not configured")
	}
	if err := policy.validate(); err != nil {
		return Document{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return Document{}, fmt.Errorf("%w: code is required", ErrInvalidRequest)
	}
	visibility := "d.visibility IN ('internal','public')"
	if policy.Audience == AudiencePublic {
		visibility = "d.visibility='public'"
	}
	if policy.IncludePrivate {
		visibility = "TRUE"
	}
	var d Document
	err := s.DB.QueryRowContext(ctx, `SELECT d.id,d.code,d.title,d.document_type,d.summary,d.status,d.visibility,v.id,v.version_no,v.content_md,v.content_hash,v.git_commit_sha,v.git_blob_sha,d.updated_at
	 FROM public.kb_documents d JOIN public.kb_document_versions v ON v.id=d.current_version_id
	 WHERE d.code=$1 AND d.archived_at IS NULL AND d.status IN ('reviewed','canonical') AND `+visibility, code).
		Scan(&d.ID, &d.Code, &d.Title, &d.Type, &d.Summary, &d.Status, &d.Visibility, &d.VersionID, &d.VersionNo, &d.ContentMD, &d.ContentHash, &d.GitCommit, &d.GitBlob, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	return d, err
}

type Tag struct{ Code, Title string }
type Source struct{ Kind, Title, URL, Locator, Quote string }
type Relation struct{ Code, Title, Relation, Direction string }
type NoteRelations struct {
	Tags      []Tag      `json:"tags"`
	Sources   []Source   `json:"sources"`
	Links     []Relation `json:"links"`
	Documents []Relation `json:"documents"`
}
type DocumentRelations struct {
	Notes     []Relation `json:"notes"`
	Documents []Relation `json:"documents"`
}

// GetNoteRelations returns only relations whose other endpoint is visible to the caller.
func (s *Store) GetNoteRelations(ctx context.Context, code string, policy AccessPolicy) (NoteRelations, error) {
	if s == nil || s.DB == nil {
		return NoteRelations{}, errors.New("knowledge database is not configured")
	}
	if err := policy.validate(); err != nil {
		return NoteRelations{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return NoteRelations{}, fmt.Errorf("%w: code is required", ErrInvalidRequest)
	}
	visibility := "n.visibility IN ('internal','public')"
	if policy.Audience == AudiencePublic {
		visibility = "n.visibility='public'"
	}
	if policy.IncludePrivate {
		visibility = "TRUE"
	}
	var noteID int64
	err := s.DB.QueryRowContext(ctx, `SELECT n.id FROM public.kb_notes n WHERE n.code=$1 AND n.archived_at IS NULL AND n.status IN ('reviewed','canonical') AND `+visibility, code).Scan(&noteID)
	if errors.Is(err, sql.ErrNoRows) {
		return NoteRelations{}, ErrNotFound
	}
	if err != nil {
		return NoteRelations{}, err
	}
	out := NoteRelations{Tags: []Tag{}, Sources: []Source{}, Links: []Relation{}, Documents: []Relation{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT t.code,t.title FROM public.kb_note_tags nt JOIN public.kb_tags t ON t.id=nt.tag_id WHERE nt.note_id=$1 ORDER BY t.code`, noteID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x Tag
		if err = rows.Scan(&x.Code, &x.Title); err != nil {
			rows.Close()
			return out, err
		}
		out.Tags = append(out.Tags, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT kind,COALESCE(title,''),COALESCE(url,''),COALESCE(locator,''),COALESCE(quote,'') FROM public.kb_sources WHERE note_id=$1 ORDER BY id`, noteID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x Source
		if err = rows.Scan(&x.Kind, &x.Title, &x.URL, &x.Locator, &x.Quote); err != nil {
			rows.Close()
			return out, err
		}
		out.Sources = append(out.Sources, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT x.code,x.title,l.relation,'out' FROM public.kb_links l JOIN public.kb_notes x ON x.id=l.to_note_id WHERE l.from_note_id=$1 AND x.archived_at IS NULL AND x.status IN ('reviewed','canonical') AND `+strings.ReplaceAll(visibility, "n.", "x.")+`
	 UNION ALL SELECT x.code,x.title,l.relation,'in' FROM public.kb_links l JOIN public.kb_notes x ON x.id=l.from_note_id WHERE l.to_note_id=$1 AND x.archived_at IS NULL AND x.status IN ('reviewed','canonical') AND `+strings.ReplaceAll(visibility, "n.", "x.")+` ORDER BY 1,3,4`, noteID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x Relation
		if err = rows.Scan(&x.Code, &x.Title, &x.Relation, &x.Direction); err != nil {
			rows.Close()
			return out, err
		}
		out.Links = append(out.Links, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT d.code,d.title,l.relation,'document' FROM public.kb_document_note_links l JOIN public.kb_documents d ON d.id=l.document_id WHERE l.note_id=$1 AND d.archived_at IS NULL AND d.status IN ('reviewed','canonical') AND `+strings.ReplaceAll(visibility, "n.", "d.")+` ORDER BY d.code,l.relation`, noteID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x Relation
		if err = rows.Scan(&x.Code, &x.Title, &x.Relation, &x.Direction); err != nil {
			rows.Close()
			return out, err
		}
		out.Documents = append(out.Documents, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	return out, nil
}

// GetDocumentRelations returns the visible note/document endpoints attached to a document.
func (s *Store) GetDocumentRelations(ctx context.Context, code string, policy AccessPolicy) (DocumentRelations, error) {
	if s == nil || s.DB == nil {
		return DocumentRelations{}, errors.New("knowledge database is not configured")
	}
	if err := policy.validate(); err != nil {
		return DocumentRelations{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return DocumentRelations{}, fmt.Errorf("%w: code is required", ErrInvalidRequest)
	}
	visibility := "d.visibility IN ('internal','public')"
	if policy.Audience == AudiencePublic {
		visibility = "d.visibility='public'"
	}
	if policy.IncludePrivate {
		visibility = "TRUE"
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT d.id FROM public.kb_documents d WHERE d.code=$1 AND d.archived_at IS NULL AND d.status IN ('reviewed','canonical') AND `+visibility, code).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return DocumentRelations{}, ErrNotFound
	}
	if err != nil {
		return DocumentRelations{}, err
	}
	out := DocumentRelations{Notes: []Relation{}, Documents: []Relation{}}
	noteVisibility := "n.visibility IN ('internal','public')"
	if policy.Audience == AudiencePublic {
		noteVisibility = "n.visibility='public'"
	}
	if policy.IncludePrivate {
		noteVisibility = "TRUE"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT n.code,n.title,l.relation,'note' FROM public.kb_document_note_links l JOIN public.kb_notes n ON n.id=l.note_id WHERE l.document_id=$1 AND n.archived_at IS NULL AND n.status IN ('reviewed','canonical') AND `+noteVisibility+` ORDER BY n.code,l.relation`, id)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x Relation
		if err = rows.Scan(&x.Code, &x.Title, &x.Relation, &x.Direction); err != nil {
			rows.Close()
			return out, err
		}
		out.Notes = append(out.Notes, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT x.code,x.title,l.relation,'out' FROM public.kb_document_links l JOIN public.kb_documents x ON x.id=l.to_document_id WHERE l.from_document_id=$1 AND x.archived_at IS NULL AND x.status IN ('reviewed','canonical') AND `+strings.ReplaceAll(visibility, "d.", "x.")+`
	 UNION ALL SELECT x.code,x.title,l.relation,'in' FROM public.kb_document_links l JOIN public.kb_documents x ON x.id=l.from_document_id WHERE l.to_document_id=$1 AND x.archived_at IS NULL AND x.status IN ('reviewed','canonical') AND `+strings.ReplaceAll(visibility, "d.", "x.")+` ORDER BY 1,3,4`, id)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x Relation
		if err = rows.Scan(&x.Code, &x.Title, &x.Relation, &x.Direction); err != nil {
			rows.Close()
			return out, err
		}
		out.Documents = append(out.Documents, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	return out, nil
}

type NoteRevision struct {
	Version       int             `json:"version"`
	Snapshot      json.RawMessage `json:"snapshot"`
	ChangedFields []string        `json:"changed_fields"`
	ChangedBy     string          `json:"changed_by,omitempty"`
	ChangedAt     time.Time       `json:"changed_at"`
}
type NoteRelationEvent struct {
	NoteVersion int             `json:"note_version"`
	EventType   string          `json:"event_type"`
	Operation   string          `json:"operation"`
	Before      json.RawMessage `json:"before_state,omitempty"`
	After       json.RawMessage `json:"after_state,omitempty"`
	ChangedBy   string          `json:"changed_by,omitempty"`
	ChangedAt   time.Time       `json:"changed_at"`
}
type NoteHistory struct {
	Revisions []NoteRevision      `json:"revisions"`
	Relations []NoteRelationEvent `json:"relation_events"`
}

// GetNoteHistory exposes immutable row snapshots and append-only relation changes.
func (s *Store) GetNoteHistory(ctx context.Context, code string, policy AccessPolicy) (NoteHistory, error) {
	if _, err := s.GetNote(ctx, code, policy); err != nil {
		return NoteHistory{}, err
	}
	var noteID int64
	if err := s.DB.QueryRowContext(ctx, `SELECT id FROM public.kb_notes WHERE code=$1`, strings.TrimSpace(code)).Scan(&noteID); err != nil {
		return NoteHistory{}, err
	}
	out := NoteHistory{Revisions: []NoteRevision{}, Relations: []NoteRelationEvent{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT version,COALESCE(snapshot,'{}'::jsonb),changed_fields,COALESCE(changed_by,''),changed_at
	 FROM public.kb_revisions WHERE note_id=$1 ORDER BY version DESC`, noteID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x NoteRevision
		if err = rows.Scan(&x.Version, &x.Snapshot, &x.ChangedFields, &x.ChangedBy, &x.ChangedAt); err != nil {
			rows.Close()
			return out, err
		}
		out.Revisions = append(out.Revisions, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT note_version,event_type,operation,COALESCE(before_state,'null'::jsonb),COALESCE(after_state,'null'::jsonb),changed_by,changed_at
	 FROM public.kb_revision_events WHERE note_id=$1 ORDER BY changed_at DESC,id DESC`, noteID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var x NoteRelationEvent
		if err = rows.Scan(&x.NoteVersion, &x.EventType, &x.Operation, &x.Before, &x.After, &x.ChangedBy, &x.ChangedAt); err != nil {
			rows.Close()
			return out, err
		}
		out.Relations = append(out.Relations, x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	return out, nil
}

// GetDocumentVersions returns the immutable Git-backed version chain for a visible document.
func (s *Store) GetDocumentVersions(ctx context.Context, code string, policy AccessPolicy) ([]Document, error) {
	current, err := s.GetDocument(ctx, code, policy)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id,d.code,d.title,d.document_type,d.summary,d.status,d.visibility,
	 v.id,v.version_no,v.content_md,v.content_hash,v.git_commit_sha,v.git_blob_sha,v.created_at
	 FROM public.kb_documents d JOIN public.kb_document_versions v ON v.document_id=d.id
	 WHERE d.id=$1 ORDER BY v.version_no DESC`, current.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Document, 0)
	for rows.Next() {
		var x Document
		if err = rows.Scan(&x.ID, &x.Code, &x.Title, &x.Type, &x.Summary, &x.Status, &x.Visibility, &x.VersionID, &x.VersionNo, &x.ContentMD, &x.ContentHash, &x.GitCommit, &x.GitBlob, &x.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
