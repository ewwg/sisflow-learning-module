package ai

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/policy"
)

func TestMemoryCandidatesContainNoContentAndAreUserScoped(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updated := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)WITH q AS .*SELECT m\.id::text,m\.updated_at.*m\.user_id=\$1.*m\.status='active'`).
		WithArgs("local-user", "силуэты", 5).
		WillReturnRows(sqlmock.NewRows([]string{"id", "updated_at"}).AddRow("memory-1", updated))

	candidates, mode, err := (&MemoryStore{DB: db}).SearchCandidates(context.Background(), "local-user", "силуэты", nil, "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "full_text_russian_or" || len(candidates) != 1 || candidates[0].ID != "memory-1" || !candidates[0].UpdatedAt.Equal(updated) {
		t.Fatalf("unexpected metadata-only candidates: mode=%q candidates=%+v", mode, candidates)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadAuthorizedMemoryRequiresUnchangedActiveCandidate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updated := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id::text,memory_type,content,importance,confidence,created_at::text")).
		WithArgs("memory-1", "local-user", updated).
		WillReturnRows(sqlmock.NewRows([]string{"id", "memory_type", "content", "importance", "confidence", "created_at"}).
			AddRow("memory-1", "fact", "Текст памяти", 3, 0.9, "2026-12-23 10:00:00+00"))

	memory, err := (&MemoryStore{DB: db}).LoadAuthorizedCandidate(context.Background(), "local-user", MemoryCandidate{ID: "memory-1", UpdatedAt: updated})
	if err != nil {
		t.Fatal(err)
	}
	if memory.Content != "Текст памяти" {
		t.Fatalf("unexpected loaded memory: %+v", memory)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryResourceResolverScopesUserAndReportsExpiry(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(`(?s)SELECT status, \(expires_at IS NULL OR expires_at > now\(\)\).*user_id=\$1 AND id=\$2::uuid`).
		WithArgs("local-user", "memory-1").
		WillReturnRows(sqlmock.NewRows([]string{"status", "not_expired"}).AddRow("active", true))

	resource, err := (aiMemoryResourceResolver{db: db}).ResolveAuthorizationResource(context.Background(), policy.AuthorizationPrincipal{}, policy.AuthorizationSubject{}, "local-user:memory-1")
	if err != nil {
		t.Fatal(err)
	}
	if resource.Type != "ai_memory" || resource.ID != "memory-1" || resource.Attributes["resource.status"] != "active" || resource.Attributes["resource.not_expired"] != true {
		t.Fatalf("unexpected resource: %+v", resource)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryRuleSetResolverPinsOnlyPublishedMemoryPolicy(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(`(?s)SELECT rs\.rule_set_id, rs\.version.*WHERE rs\.policy_id=\$1 AND rs\.rule_set_id=\$2.*rs\.decision_type_id=\$3 AND rs\.scope=\$4`).
		WithArgs("sisflow-ai-memory-access", "sisflow-ai-memory-access.default", "ai_memory.read", "ai_memory.read").
		WillReturnRows(sqlmock.NewRows([]string{"rule_set_id", "version"}).AddRow("sisflow-ai-memory-access.default", 1))

	pin, err := (aiMemoryRuleSetResolver{db: db}).ResolveAuthorizationRuleSet(context.Background(), policy.AuthorizationRuleSetContext{DecisionTypeID: "ai_memory.read", Scope: "ai_memory.read"})
	if err != nil {
		t.Fatal(err)
	}
	if pin.RuleSetID != aiMemoryRuleSetID || pin.Version != 1 {
		t.Fatalf("unexpected pin: %+v", pin)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadAuthorizedMemoryReturnsNoRowsWhenCandidateChanged(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updated := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id::text,memory_type,content,importance,confidence,created_at::text")).
		WithArgs("memory-1", "local-user", updated).WillReturnError(sql.ErrNoRows)
	_, err = (&MemoryStore{DB: db}).LoadAuthorizedCandidate(context.Background(), "local-user", MemoryCandidate{ID: "memory-1", UpdatedAt: updated})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected stale candidate to be suppressed, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
