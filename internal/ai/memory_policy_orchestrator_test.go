package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

type testMemoryReadAuthorizer struct {
	allowed bool
	err     error
}

func (a testMemoryReadAuthorizer) AuthorizeMemoryRead(context.Context, string, string, string) (bool, error) {
	return a.allowed, a.err
}

func expectOrchestratorMemoryCandidate(mock sqlmock.Sqlmock, updated time.Time) {
	mock.ExpectQuery(`(?s)WITH q AS .*SELECT m\.id::text,m\.updated_at FROM public\.ai_memories.*m\.user_id=\$1.*m\.status='active'`).
		WithArgs("local-user", "проверочная память", 5).
		WillReturnRows(sqlmock.NewRows([]string{"id", "updated_at"}).AddRow("memory-1", updated))
}

func expectOrchestratorMemoryLoad(mock sqlmock.Sqlmock, updated time.Time) {
	mock.ExpectQuery(`(?s)SELECT id::text,memory_type,content,importance,confidence,created_at::text.*WHERE id=\$1::uuid AND user_id=\$2.*updated_at=\$3`).
		WithArgs("memory-1", "local-user", updated).
		WillReturnRows(sqlmock.NewRows([]string{"id", "memory_type", "content", "importance", "confidence", "created_at"}).
			AddRow("memory-1", "fact", "Текст проверочной памяти", 3, 0.9, "2026-12-23 10:00:00+00"))
}

func TestOrchestratorMemoryReadAuditsBeforeReturningContentWithoutConversationID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updated := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	expectOrchestratorMemoryCandidate(mock, updated)
	expectOrchestratorMemoryLoad(mock, updated)
	mock.ExpectExec(`(?s)INSERT INTO public\.ai_retrieval_audit.*VALUES`).
		WithArgs("local-user", "", "проверочная память", sqlmock.AnyArg(), "full_text_russian_or").
		WillReturnResult(sqlmock.NewResult(1, 1))

	o := &Orchestrator{Memories: &MemoryStore{DB: db}, MemoryAuthorizer: testMemoryReadAuthorizer{allowed: true}}
	results := o.searchUserContext(context.Background(), "local-user", RoleCurator,
		searchUserContextArgs{Query: "проверочная память", Sources: []string{"ai_memory"}, Limit: 5}, nil, "", "", 0)
	if len(results) != 1 || len(results[0].Records) != 1 || !strings.Contains(string(results[0].Records[0].Value), "Текст проверочной памяти") {
		t.Fatalf("authorized memory content was not returned after audit: %+v", results)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestOrchestratorMemoryReadDoesNotLoadDeniedCandidate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updated := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	expectOrchestratorMemoryCandidate(mock, updated)

	o := &Orchestrator{Memories: &MemoryStore{DB: db}, MemoryAuthorizer: testMemoryReadAuthorizer{allowed: false}}
	results := o.searchUserContext(context.Background(), "local-user", RoleCurator,
		searchUserContextArgs{Query: "проверочная память", Sources: []string{"ai_memory"}, Limit: 5}, nil, "", "conversation-1", 0)
	if len(results) != 1 || len(results[0].Records) != 0 {
		t.Fatalf("denied memory was exposed: %+v", results)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestOrchestratorMemoryReadFailsClosedOnPolicyEngineError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updated := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	expectOrchestratorMemoryCandidate(mock, updated)

	o := &Orchestrator{Memories: &MemoryStore{DB: db}, MemoryAuthorizer: testMemoryReadAuthorizer{err: errors.New("policy engine unavailable")}}
	results := o.searchUserContext(context.Background(), "local-user", RoleCurator,
		searchUserContextArgs{Query: "проверочная память", Sources: []string{"ai_memory"}, Limit: 5}, nil, "", "conversation-1", 0)
	if len(results) != 1 || len(results[0].Records) != 0 || len(results[0].Warnings) == 0 {
		t.Fatalf("policy failure did not fail closed: %+v", results)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestOrchestratorMemoryReadFailsClosedOnRetrievalAuditError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	updated := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	expectOrchestratorMemoryCandidate(mock, updated)
	expectOrchestratorMemoryLoad(mock, updated)
	mock.ExpectExec(`(?s)INSERT INTO public\.ai_retrieval_audit.*VALUES`).
		WithArgs("local-user", "00000000-0000-4000-8000-000000000001", "проверочная память", sqlmock.AnyArg(), "full_text_russian_or").
		WillReturnError(errors.New("audit unavailable"))

	o := &Orchestrator{Memories: &MemoryStore{DB: db}, MemoryAuthorizer: testMemoryReadAuthorizer{allowed: true}}
	results := o.searchUserContext(context.Background(), "local-user", RoleCurator,
		searchUserContextArgs{Query: "проверочная память", Sources: []string{"ai_memory"}, Limit: 5}, nil, "", "00000000-0000-4000-8000-000000000001", 0)
	if len(results) != 1 || len(results[0].Records) != 0 || len(results[0].Warnings) == 0 {
		t.Fatalf("audit failure exposed memory content: %+v", results)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
