package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

// KBHandler — тонкий CRUD над таблицами kb_*.
// Просмотр, поиск, создание, правка и архивирование. Без ролей и diff.
type KBHandler struct {
	DB *sql.DB
}

var kbCodeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(\.[a-z0-9][a-z0-9-]*){2,}$`)
var kbTagRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var kbTypes = map[string]bool{
	"concept": true, "method": true, "marker": true, "taboo": true,
	"skill": true, "script": true, "example": true, "risk": true, "question": true,
}

var kbStatuses = map[string]bool{
	"draft": true, "reviewed": true, "canonical": true, "deprecated": true,
}

var kbVisibilities = map[string]bool{
	"private": true, "internal": true, "public": true,
}

var kbRelations = map[string]bool{
	"related": true, "requires": true, "contrasts": true,
	"part_of": true, "evidence": true, "next": true, "see_also": true,
}

var kbSourceKinds = map[string]bool{
	"doc": true, "web": true, "book": true, "experience": true, "expert": true,
}

type kbNote struct {
	ID          int64      `json:"id"`
	Code        string     `json:"code"`
	Type        string     `json:"type"`
	Title       string     `json:"title"`
	Summary     string     `json:"summary"`
	BodyMD      string     `json:"body_md"`
	Status      string     `json:"status"`
	Visibility  string     `json:"visibility"`
	Importance  int        `json:"importance"`
	Version     int        `json:"version"`
	TopicCode   string     `json:"topic_code"`
	TopicTitle  string     `json:"topic_title"`
	DomainCode  string     `json:"domain_code"`
	DomainTitle string     `json:"domain_title"`
	Tags        []string   `json:"tags"`
	Links       []kbLink   `json:"links"`
	Sources     []kbSource `json:"sources"`
	Revisions   []kbRev    `json:"revisions"`
	ArchivedAt  *time.Time `json:"archived_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type kbSummary struct {
	ID          int64     `json:"id"`
	Code        string    `json:"code"`
	Type        string    `json:"type"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Status      string    `json:"status"`
	Visibility  string    `json:"visibility"`
	Importance  int       `json:"importance"`
	Version     int       `json:"version"`
	TopicCode   string    `json:"topic_code"`
	TopicTitle  string    `json:"topic_title"`
	DomainCode  string    `json:"domain_code"`
	DomainTitle string    `json:"domain_title"`
	InLinks     int       `json:"in_links"`
	Archived    bool      `json:"archived"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type kbLink struct {
	Code     string `json:"code"`
	Title    string `json:"title"`
	Relation string `json:"relation"`
	Dir      string `json:"dir"`
}

type kbSource struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Locator string `json:"locator"`
	Quote   string `json:"quote"`
}

type kbRev struct {
	Version   int       `json:"version"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	ChangedAt time.Time `json:"changed_at"`
}

type kbTopic struct {
	Code      string `json:"code"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	SortOrder int    `json:"sort_order"`
	Count     int    `json:"count"`
}

type kbDomain struct {
	Code   string    `json:"code"`
	Title  string    `json:"title"`
	Topics []kbTopic `json:"topics"`
}

type kbTag struct {
	Code  string `json:"code"`
	Title string `json:"title"`
}

// ── meta ──────────────────────────────────────────────────────────────────

func (h *KBHandler) HandleMeta(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		kbFail(w, http.StatusServiceUnavailable, "database is not configured", nil)
		return
	}
	if r.Method != http.MethodGet {
		kbFail(w, http.StatusMethodNotAllowed, "method not allowed", nil)
		return
	}

	ctx := r.Context()
	rows, err := h.DB.QueryContext(ctx, `
		SELECT d.code, d.title, t.code, t.title, t.status, t.sort_order,
		       (SELECT count(*) FROM public.kb_notes n
		         WHERE n.topic_id = t.id AND n.archived_at IS NULL)
		FROM public.kb_domains d
		JOIN public.kb_topics t ON t.domain_id = d.id
		ORDER BY d.sort_order, t.sort_order`)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	defer rows.Close()

	domains := make([]kbDomain, 0)
	index := map[string]int{}
	for rows.Next() {
		var dCode, dTitle, tCode, tTitle, tStatus string
		var sortOrder, count int
		if err := rows.Scan(&dCode, &dTitle, &tCode, &tTitle, &tStatus, &sortOrder, &count); err != nil {
			kbFail(w, http.StatusInternalServerError, err.Error(), nil)
			return
		}
		i, ok := index[dCode]
		if !ok {
			domains = append(domains, kbDomain{Code: dCode, Title: dTitle, Topics: []kbTopic{}})
			i = len(domains) - 1
			index[dCode] = i
		}
		domains[i].Topics = append(domains[i].Topics, kbTopic{
			Code: tCode, Title: tTitle, Status: tStatus, SortOrder: sortOrder, Count: count,
		})
	}

	tagRows, err := h.DB.QueryContext(ctx, `SELECT code, title FROM public.kb_tags ORDER BY code`)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	defer tagRows.Close()
	tags := make([]kbTag, 0)
	for tagRows.Next() {
		var t kbTag
		if err := tagRows.Scan(&t.Code, &t.Title); err != nil {
			kbFail(w, http.StatusInternalServerError, err.Error(), nil)
			return
		}
		tags = append(tags, t)
	}

	jsonOut(w, http.StatusOK, map[string]any{
		"domains":  domains,
		"tags":     tags,
		"types":    []string{"concept", "method", "marker", "taboo", "skill", "script", "example", "risk", "question"},
		"statuses": []string{"draft", "reviewed", "canonical", "deprecated"},
	})
}

// ── collection ────────────────────────────────────────────────────────────

func (h *KBHandler) HandleCollection(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		kbFail(w, http.StatusServiceUnavailable, "database is not configured", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.list(w, r)
	case http.MethodPost:
		h.create(w, r)
	default:
		kbFail(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	}
}

func (h *KBHandler) list(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	domain := strings.TrimSpace(r.URL.Query().Get("domain"))
	topic := strings.TrimSpace(r.URL.Query().Get("topic"))
	typ := strings.TrimSpace(r.URL.Query().Get("type"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	archived := r.URL.Query().Get("archived") == "1"

	limit := 50
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 200 {
		limit = v
	}
	offset := 0
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
		offset = v
	}

	rows, err := h.DB.QueryContext(r.Context(), `
		SELECT n.id, n.code, n.type, n.title, coalesce(n.summary, ''), n.status, n.visibility,
		       n.importance, n.version, t.code, t.title, d.code, d.title, n.updated_at,
		       (n.archived_at IS NOT NULL),
		       (SELECT count(*) FROM public.kb_links l WHERE l.to_note_id = n.id),
		       count(*) OVER() AS total
		FROM public.kb_notes n
		JOIN public.kb_topics  t ON t.id = n.topic_id
		JOIN public.kb_domains d ON d.id = t.domain_id
		WHERE ($1 = '' OR n.body_tsv @@ plainto_tsquery('russian', $1)
		                OR n.title ILIKE '%' || $1 || '%'
		                OR n.code ILIKE '%' || $1 || '%')
		  AND ($2 = '' OR d.code = $2)
		  AND ($3 = '' OR t.code = $3)
		  AND ($4 = '' OR n.type = $4)
		  AND ($5 = '' OR n.status = $5)
		  AND ($6 OR n.archived_at IS NULL)
		ORDER BY d.sort_order, t.sort_order, n.importance DESC, n.updated_at DESC
		LIMIT $7 OFFSET $8`,
		q, domain, topic, typ, status, archived, limit, offset)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	defer rows.Close()

	notes := make([]kbSummary, 0)
	total := 0
	for rows.Next() {
		var n kbSummary
		if err := rows.Scan(
			&n.ID, &n.Code, &n.Type, &n.Title, &n.Summary, &n.Status, &n.Visibility,
			&n.Importance, &n.Version, &n.TopicCode, &n.TopicTitle, &n.DomainCode, &n.DomainTitle,
			&n.UpdatedAt, &n.Archived, &n.InLinks, &total,
		); err != nil {
			kbFail(w, http.StatusInternalServerError, err.Error(), nil)
			return
		}
		notes = append(notes, n)
	}

	jsonOut(w, http.StatusOK, map[string]any{
		"notes": notes, "total": total, "limit": limit, "offset": offset,
	})
}

func (h *KBHandler) create(w http.ResponseWriter, r *http.Request) {
	var in kbNoteInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		kbFail(w, http.StatusBadRequest, "invalid JSON", nil)
		return
	}
	if details := h.validate(r.Context(), &in); len(details) > 0 {
		kbFail(w, http.StatusBadRequest, "validation failed", details)
		return
	}

	tx, err := h.DB.BeginTx(r.Context(), nil)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(r.Context(), `
		INSERT INTO public.kb_notes
			(code, topic_id, type, title, summary, body_md, status, visibility, importance)
		SELECT $1, t.id, $3, $4, $5, $6, $7, $8, $9
		FROM public.kb_topics t WHERE t.code = $2
		RETURNING id`,
		in.Code, in.Topic, in.Type, in.Title, nullIfEmpty(in.Summary), in.BodyMD,
		in.Status, in.Visibility, in.Importance,
	).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			kbFail(w, http.StatusConflict, "note with this code already exists", nil)
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			kbFail(w, http.StatusBadRequest, "topic not found", []string{in.Topic})
			return
		}
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}

	if details := h.replaceChildren(r.Context(), tx, id, &in); len(details) > 0 {
		kbFail(w, http.StatusBadRequest, "validation failed", details)
		return
	}

	if err := tx.Commit(); err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}

	note, err := h.loadNote(r.Context(), in.Code)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	jsonOut(w, http.StatusCreated, map[string]any{"note": note})
}

// ── item ──────────────────────────────────────────────────────────────────

func (h *KBHandler) HandleItem(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		kbFail(w, http.StatusServiceUnavailable, "database is not configured", nil)
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/kb/notes/")
	if rest == "" {
		kbFail(w, http.StatusNotFound, "note code is required", nil)
		return
	}

	if strings.HasSuffix(rest, "/restore") {
		if r.Method != http.MethodPost {
			kbFail(w, http.StatusMethodNotAllowed, "method not allowed", nil)
			return
		}
		h.restore(w, r, strings.TrimSuffix(rest, "/restore"))
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.get(w, r, rest)
	case http.MethodPut:
		h.update(w, r, rest)
	case http.MethodDelete:
		h.archive(w, r, rest)
	default:
		kbFail(w, http.StatusMethodNotAllowed, "method not allowed", nil)
	}
}

func (h *KBHandler) get(w http.ResponseWriter, r *http.Request, code string) {
	note, err := h.loadNote(r.Context(), code)
	if errors.Is(err, sql.ErrNoRows) {
		kbFail(w, http.StatusNotFound, "note not found", nil)
		return
	}
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	jsonOut(w, http.StatusOK, map[string]any{"note": note})
}

func (h *KBHandler) update(w http.ResponseWriter, r *http.Request, code string) {
	var in kbNoteInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		kbFail(w, http.StatusBadRequest, "invalid JSON", nil)
		return
	}
	in.Code = code
	if details := h.validate(r.Context(), &in); len(details) > 0 {
		kbFail(w, http.StatusBadRequest, "validation failed", details)
		return
	}

	tx, err := h.DB.BeginTx(r.Context(), nil)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(r.Context(), `
		UPDATE public.kb_notes SET
			topic_id   = (SELECT id FROM public.kb_topics WHERE code = $2),
			type       = $3,
			title      = $4,
			summary    = $5,
			body_md    = $6,
			status     = $7,
			visibility = $8,
			importance = $9
		WHERE code = $1`,
		code, in.Topic, in.Type, in.Title, nullIfEmpty(in.Summary), in.BodyMD,
		in.Status, in.Visibility, in.Importance,
	)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		kbFail(w, http.StatusNotFound, "note not found", nil)
		return
	}

	var id int64
	if err := tx.QueryRowContext(r.Context(), `SELECT id FROM public.kb_notes WHERE code = $1`, code).Scan(&id); err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	if details := h.replaceChildren(r.Context(), tx, id, &in); len(details) > 0 {
		kbFail(w, http.StatusBadRequest, "validation failed", details)
		return
	}

	if err := tx.Commit(); err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}

	note, err := h.loadNote(r.Context(), code)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	jsonOut(w, http.StatusOK, map[string]any{"note": note})
}

func (h *KBHandler) archive(w http.ResponseWriter, r *http.Request, code string) {
	res, err := h.DB.ExecContext(r.Context(), `
		UPDATE public.kb_notes SET archived_at = now()
		WHERE code = $1 AND archived_at IS NULL`, code)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		kbFail(w, http.StatusNotFound, "note not found or already archived", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *KBHandler) restore(w http.ResponseWriter, r *http.Request, code string) {
	res, err := h.DB.ExecContext(r.Context(), `
		UPDATE public.kb_notes SET archived_at = NULL
		WHERE code = $1 AND archived_at IS NOT NULL`, code)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		kbFail(w, http.StatusNotFound, "note not found or not archived", nil)
		return
	}
	note, err := h.loadNote(r.Context(), code)
	if err != nil {
		kbFail(w, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	jsonOut(w, http.StatusOK, map[string]any{"note": note})
}

// ── input & validation ────────────────────────────────────────────────────

type kbNoteInput struct {
	Code       string          `json:"code"`
	Topic      string          `json:"topic"`
	Type       string          `json:"type"`
	Title      string          `json:"title"`
	Summary    string          `json:"summary"`
	BodyMD     string          `json:"body_md"`
	Status     string          `json:"status"`
	Visibility string          `json:"visibility"`
	Importance int             `json:"importance"`
	Tags       []string        `json:"tags"`
	Related    []kbRelatedIn   `json:"related"`
	Sources    []kbSourceInput `json:"sources"`
}

type kbRelatedIn struct {
	Code     string `json:"code"`
	Relation string `json:"relation"`
}

type kbSourceInput struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Locator string `json:"locator"`
	Quote   string `json:"quote"`
}

func (h *KBHandler) validate(ctx context.Context, in *kbNoteInput) []string {
	var out []string

	in.Code = strings.TrimSpace(in.Code)
	in.Topic = strings.TrimSpace(in.Topic)
	in.Type = strings.TrimSpace(in.Type)
	in.Status = strings.TrimSpace(in.Status)
	in.Visibility = strings.TrimSpace(in.Visibility)
	in.Title = strings.TrimSpace(in.Title)
	in.BodyMD = strings.TrimSpace(in.BodyMD)

	if !kbCodeRe.MatchString(in.Code) {
		out = append(out, "code: нужен формат домен.тема.слаг (3+ сегмента, нижний регистр)")
	}
	if in.Type == "" {
		in.Type = "concept"
	}
	if !kbTypes[in.Type] {
		out = append(out, "type: недопустимое значение")
	}
	if in.Status == "" {
		in.Status = "draft"
	}
	if !kbStatuses[in.Status] {
		out = append(out, "status: недопустимое значение")
	}
	if in.Visibility == "" {
		in.Visibility = "private"
	}
	if !kbVisibilities[in.Visibility] {
		out = append(out, "visibility: недопустимое значение")
	}
	if n := len([]rune(in.Title)); n < 3 || n > 200 {
		out = append(out, "title: от 3 до 200 символов")
	}
	if n := len([]rune(in.BodyMD)); n < 80 {
		out = append(out, "body_md: не короче 80 символов")
	}
	if in.Importance < 0 || in.Importance > 5 {
		out = append(out, "importance: целое 0..5")
	}
	if len([]rune(in.Summary)) > 400 {
		out = append(out, "summary: не длиннее 400 символов")
	}

	for _, tag := range in.Tags {
		if !kbTagRe.MatchString(tag) {
			out = append(out, fmt.Sprintf("tag %q: только латиница, цифры и дефис", tag))
		}
	}
	for _, rel := range in.Related {
		if !kbCodeRe.MatchString(rel.Code) {
			out = append(out, fmt.Sprintf("related %q: не похоже на код", rel.Code))
		}
		if rel.Relation != "" && !kbRelations[rel.Relation] {
			out = append(out, fmt.Sprintf("relation %q: недопустимое значение", rel.Relation))
		}
	}
	for _, src := range in.Sources {
		if src.Kind == "" {
			continue
		}
		if !kbSourceKinds[src.Kind] {
			out = append(out, fmt.Sprintf("source.kind %q: недопустимое значение", src.Kind))
		}
	}

	if in.Topic != "" {
		var exists bool
		err := h.DB.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM public.kb_topics WHERE code = $1)`, in.Topic).Scan(&exists)
		if err != nil {
			out = append(out, "topic: не удалось проверить тему")
		} else if !exists {
			out = append(out, fmt.Sprintf("topic %q: тема не найдена", in.Topic))
		}
	} else {
		out = append(out, "topic: обязательное поле")
	}

	return out
}

func (h *KBHandler) replaceChildren(ctx context.Context, tx *sql.Tx, noteID int64, in *kbNoteInput) []string {
	var details []string

	if _, err := tx.ExecContext(ctx, `DELETE FROM public.kb_note_tags WHERE note_id = $1`, noteID); err != nil {
		details = append(details, "tags: "+err.Error())
		return details
	}
	seenTag := map[string]bool{}
	for _, tag := range in.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || seenTag[tag] {
			continue
		}
		seenTag[tag] = true
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO public.kb_tags (code, title) VALUES ($1, $1) ON CONFLICT (code) DO NOTHING`, tag); err != nil {
			details = append(details, "tags: "+err.Error())
			return details
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.kb_note_tags (note_id, tag_id)
			SELECT $1, id FROM public.kb_tags WHERE code = $2
			ON CONFLICT DO NOTHING`, noteID, tag); err != nil {
			details = append(details, "tags: "+err.Error())
			return details
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM public.kb_links WHERE from_note_id = $1`, noteID); err != nil {
		details = append(details, "links: "+err.Error())
		return details
	}
	for _, rel := range in.Related {
		rel.Code = strings.TrimSpace(rel.Code)
		if rel.Code == "" {
			continue
		}
		relation := rel.Relation
		if relation == "" {
			relation = "related"
		}
		var targetID int64
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM public.kb_notes WHERE code = $1`, rel.Code).Scan(&targetID)
		if errors.Is(err, sql.ErrNoRows) {
			details = append(details, fmt.Sprintf("related %q: заметка не найдена", rel.Code))
			continue
		}
		if err != nil {
			details = append(details, "links: "+err.Error())
			return details
		}
		if targetID == noteID {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.kb_links (from_note_id, to_note_id, relation)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, noteID, targetID, relation); err != nil {
			details = append(details, "links: "+err.Error())
			return details
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM public.kb_sources WHERE note_id = $1`, noteID); err != nil {
		details = append(details, "sources: "+err.Error())
		return details
	}
	for _, src := range in.Sources {
		kind := src.Kind
		if kind == "" {
			kind = "doc"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.kb_sources (note_id, kind, title, url, locator, quote)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			noteID, kind, nullIfEmpty(src.Title), nullIfEmpty(src.URL),
			nullIfEmpty(src.Locator), nullIfEmpty(src.Quote)); err != nil {
			details = append(details, "sources: "+err.Error())
			return details
		}
	}

	return details
}

// ── loading ───────────────────────────────────────────────────────────────

func (h *KBHandler) loadNote(ctx context.Context, code string) (*kbNote, error) {
	var n kbNote
	err := h.DB.QueryRowContext(ctx, `
		SELECT n.id, n.code, n.type, n.title, coalesce(n.summary, ''), n.body_md, n.status,
		       n.visibility, n.importance, n.version, t.code, t.title, d.code, d.title,
		       n.archived_at, n.updated_at
		FROM public.kb_notes n
		JOIN public.kb_topics  t ON t.id = n.topic_id
		JOIN public.kb_domains d ON d.id = t.domain_id
		WHERE n.code = $1`, code).Scan(
		&n.ID, &n.Code, &n.Type, &n.Title, &n.Summary, &n.BodyMD, &n.Status,
		&n.Visibility, &n.Importance, &n.Version, &n.TopicCode, &n.TopicTitle,
		&n.DomainCode, &n.DomainTitle, &n.ArchivedAt, &n.UpdatedAt)
	if err != nil {
		return nil, err
	}

	n.Tags = []string{}
	rows, err := h.DB.QueryContext(ctx, `
		SELECT t.code FROM public.kb_note_tags nt
		JOIN public.kb_tags t ON t.id = nt.tag_id
		WHERE nt.note_id = $1 ORDER BY t.code`, n.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			rows.Close()
			return nil, err
		}
		n.Tags = append(n.Tags, tag)
	}
	rows.Close()

	n.Links = []kbLink{}
	rows, err = h.DB.QueryContext(ctx, `
		SELECT b.code, b.title, l.relation, 'out'
		FROM public.kb_links l JOIN public.kb_notes b ON b.id = l.to_note_id
		WHERE l.from_note_id = $1
		UNION ALL
		SELECT a.code, a.title, l.relation, 'in'
		FROM public.kb_links l JOIN public.kb_notes a ON a.id = l.from_note_id
		WHERE l.to_note_id = $1
		ORDER BY 4, 1`, n.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l kbLink
		if err := rows.Scan(&l.Code, &l.Title, &l.Relation, &l.Dir); err != nil {
			rows.Close()
			return nil, err
		}
		n.Links = append(n.Links, l)
	}
	rows.Close()

	n.Sources = []kbSource{}
	rows, err = h.DB.QueryContext(ctx, `
		SELECT kind, coalesce(title, ''), coalesce(url, ''), coalesce(locator, ''), coalesce(quote, '')
		FROM public.kb_sources WHERE note_id = $1 ORDER BY id`, n.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s kbSource
		if err := rows.Scan(&s.Kind, &s.Title, &s.URL, &s.Locator, &s.Quote); err != nil {
			rows.Close()
			return nil, err
		}
		n.Sources = append(n.Sources, s)
	}
	rows.Close()

	n.Revisions = []kbRev{}
	rows, err = h.DB.QueryContext(ctx, `
		SELECT version, title, status, changed_at
		FROM public.kb_revisions WHERE note_id = $1
		ORDER BY version DESC LIMIT 10`, n.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r kbRev
		if err := rows.Scan(&r.Version, &r.Title, &r.Status, &r.ChangedAt); err != nil {
			rows.Close()
			return nil, err
		}
		n.Revisions = append(n.Revisions, r)
	}
	rows.Close()

	return &n, nil
}

// ── helpers ───────────────────────────────────────────────────────────────

func kbFail(w http.ResponseWriter, status int, msg string, details []string) {
	body := map[string]any{"error": msg}
	if len(details) > 0 {
		body["details"] = details
	}
	jsonOut(w, status, body)
}

func nullIfEmpty(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return s
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return pqErr.Code == "23505"
	}
	return false
}
