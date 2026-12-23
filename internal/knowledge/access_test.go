package knowledge

import (
	"context"
	"errors"
	// "regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAccessPolicyValidate(t *testing.T) {
	tests := []struct {
		name    string
		policy  AccessPolicy
		wantErr bool
	}{
		{name: "internal", policy: AccessPolicy{Audience: AudienceInternal}},
		{name: "public", policy: AccessPolicy{Audience: AudiencePublic}},
		{name: "internal with explicitly granted private", policy: AccessPolicy{Audience: AudienceInternal, IncludePrivate: true}},
		{name: "unsupported audience", policy: AccessPolicy{Audience: "editor"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.policy.validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("validate() error = %v, want ErrInvalidRequest", err)
			}
		})
	}
}

func TestNormalizeSearchRequest(t *testing.T) {
	tests := []struct {
		name       string
		req        SearchRequest
		wantQuery  string
		wantLimit  int
		wantOffset int
		wantErr    bool
	}{
		{name: "defaults and trims query", req: SearchRequest{Query: "  тема  "}, wantQuery: "тема", wantLimit: 50},
		{name: "keeps explicit pagination", req: SearchRequest{Query: "x", Limit: 25, Offset: 40}, wantQuery: "x", wantLimit: 25, wantOffset: 40},
		{name: "zero limit uses default", req: SearchRequest{Query: "x", Limit: 0}, wantQuery: "x", wantLimit: 50},
		{name: "negative limit uses default", req: SearchRequest{Query: "x", Limit: -1}, wantQuery: "x", wantLimit: 50},
		{name: "empty query", req: SearchRequest{Query: "  "}, wantErr: true},
		{name: "limit too high", req: SearchRequest{Query: "x", Limit: 101}, wantErr: true},
		{name: "negative offset", req: SearchRequest{Query: "x", Offset: -1}, wantErr: true},
		{name: "offset too high", req: SearchRequest{Query: "x", Offset: 1000001}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, limit, offset, err := normalizeSearchRequest(tt.req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("normalizeSearchRequest() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("error = %v, want ErrInvalidRequest", err)
				}
				return
			}
			if q != tt.wantQuery || limit != tt.wantLimit || offset != tt.wantOffset {
				t.Fatalf("got (%q, %d, %d), want (%q, %d, %d)", q, limit, offset, tt.wantQuery, tt.wantLimit, tt.wantOffset)
			}
		})
	}
}

func TestSearchCandidatesReturnsOnlyAuthorizationMetadata(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updatedAt := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT kind,code,status,visibility,version,version_id,updated_at.*FROM public\.kb_notes n.*WHERE n\.archived_at IS NULL.*UNION ALL.*FROM public\.kb_documents d.*WHERE d\.archived_at IS NULL`).
		WithArgs("поиск", 10, 5).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "code", "status", "visibility", "version", "version_id", "updated_at"}).
			AddRow("note", "draft-private", "draft", "private", 2, int64(0), updatedAt).
			AddRow("document", "reviewed-public", "reviewed", "public", 4, int64(44), updatedAt))

	candidates, err := (&Store{DB: db}).SearchCandidates(context.Background(), "поиск", 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 2 {
		t.Fatalf("candidates=%d, want 2", len(candidates))
	}
	if candidates[0].Status != "draft" || candidates[0].Visibility != "private" || candidates[0].Code != "draft-private" {
		t.Fatalf("draft/private candidate was filtered or corrupted: %+v", candidates[0])
	}
	if candidates[1].Kind != "document" || candidates[1].VersionID != 44 {
		t.Fatalf("document immutable version was not captured: %+v", candidates[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadCandidateContentRequiresUnchangedAuthorizedCandidate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updatedAt := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	candidate := SearchCandidate{Kind: "note", Code: "note-1", Status: "reviewed", Visibility: "internal", Version: 3, UpdatedAt: updatedAt}
	mock.ExpectQuery(`(?s)SELECT 'note',n\.code,n\.title.*WHERE n\.code=\$1.*n\.status=\$2.*n\.version=\$4 AND n\.updated_at=\$5`).
		WithArgs("note-1", "reviewed", "internal", 3, updatedAt).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "code", "title", "summary", "body_md", "body_truncated", "status", "visibility", "version", "updated_at", "topic_code", "domain_code"}).
			AddRow("note", "note-1", "Title", "Summary", "authorized body", false, "reviewed", "internal", 3, updatedAt, "topic", "domain"))

	hit, err := (&Store{DB: db}).LoadCandidateContent(context.Background(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	if hit.Body != "authorized body" || string(hit.Relations) != "[]" {
		t.Fatalf("unexpected authorized content or relation data: %+v", hit)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadCandidateContentRejectsChangedCandidate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updatedAt := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	candidate := SearchCandidate{Kind: "note", Code: "note-1", Status: "reviewed", Visibility: "internal", Version: 3, UpdatedAt: updatedAt}
	mock.ExpectQuery(`(?s)SELECT 'note',n\.code,n\.title.*WHERE n\.code=\$1`).
		WithArgs("note-1", "reviewed", "internal", 3, updatedAt).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "code", "title", "summary", "body_md", "body_truncated", "status", "visibility", "version", "updated_at", "topic_code", "domain_code"}))

	_, err = (&Store{DB: db}).LoadCandidateContent(context.Background(), candidate)
	if !errors.Is(err, ErrCandidateChanged) {
		t.Fatalf("error=%v, want ErrCandidateChanged", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDocumentCandidateContentPinsImmutableVersion(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updatedAt := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	candidate := SearchCandidate{Kind: "document", Code: "document-1", Status: "canonical", Visibility: "public", Version: 7, VersionID: 700, UpdatedAt: updatedAt}
	mock.ExpectQuery(`(?s)SELECT 'document',d\.code,d\.title.*WHERE d\.code=\$1.*v\.version_no=\$4.*v\.id=\$5 AND d\.updated_at=\$6`).
		WithArgs("document-1", "canonical", "public", 7, int64(700), updatedAt).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "code", "title", "summary", "body_md", "body_truncated", "status", "visibility", "version", "updated_at", "topic_code", "domain_code"}).
			AddRow("document", "document-1", "Title", "Summary", "authorized document body", false, "canonical", "public", 7, updatedAt, "", ""))

	hit, err := (&Store{DB: db}).LoadCandidateContent(context.Background(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	if hit.Kind != "document" || hit.Version != 7 || hit.Body != "authorized document body" || string(hit.Relations) != "[]" {
		t.Fatalf("unexpected authorized document content: %+v", hit)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
