package ai

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestDataAccessCatalogMarksImplementedAndDeferredSources(t *testing.T) {
	catalog := DataSources()
	found := map[string]DataSource{}
	for _, source := range catalog {
		found[source.ID] = source
	}
	for _, id := range []string{"answers", "interactions", "telemetry", "sessions", "learning_history", "concept_states", "mechanic_states", "review_states", "knowledge_base", "conversation_history", "skill_profiles", "canonical_curriculum", "notifications"} {
		if found[id].Availability != "available" {
			t.Errorf("source %q availability = %q", id, found[id].Availability)
		}
	}
	if found["journal"].Availability != "todo" {
		t.Fatal("journal must remain TODO")
	}
}

func TestDataAccessReadAnswersReturnsRecordedEvidence(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	observed := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	row := map[string]any{"record_id": "42", "session_id": "session-1", "event_type": "learning_answer_submitted", "observed_at": observed, "value": map[string]any{"answer": "free text"}}
	raw, _ := json.Marshal(row)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT jsonb_build_object('record_id',te.id::text")).
		WithArgs("local-user", "", "", "", sqlmock.AnyArg(), sqlmock.AnyArg(), 10, 0).
		WillReturnRows(sqlmock.NewRows([]string{"jsonb_build_object"}).AddRow(raw))
	result, err := (&DataAccess{DB: db}).Read(context.Background(), "local-user", DataReadRequest{SourceID: "answers", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 {
		t.Fatalf("records=%d, want 1", len(result.Records))
	}
	if result.Records[0].ConfidenceKind != DataConfidenceRecorded || result.Records[0].SessionID != "session-1" {
		t.Fatalf("bad provenance: %+v", result.Records[0])
	}
	var value map[string]any
	if err := json.Unmarshal(result.Records[0].Value, &value); err != nil {
		t.Fatal(err)
	}
	if value["answer"] != "free text" {
		t.Fatalf("answer not preserved: %s", result.Records[0].Value)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDataAccessConversationHistoryUsesVectorSearchAndCarriesProvenance(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	observed := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	row := map[string]any{
		"record_id": "77", "observed_at": observed,
		"value": map[string]any{"active_role": "trainer", "message_role": "assistant", "content": "Мы уже разбирали эту ошибку.", "retrieval_mode": "pgvector", "score": 0.83, "context_messages": []any{map[string]any{"message_role": "user", "content": "Я снова ошибся."}}},
	}
	raw, _ := json.Marshal(row)
	vector := make([]float64, 1536)
	vector[0] = 1
	mock.ExpectQuery(regexp.QuoteMeta("WITH q AS (")).
		WithArgs("local-user", "повторная ошибка силуэт", sqlmock.AnyArg(), "openai/text-embedding-3-small", sqlmock.AnyArg(), sqlmock.AnyArg(), 3, 0, "", int64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"jsonb_build_object"}).AddRow(raw))
	result, err := (&DataAccess{DB: db}).Read(context.Background(), "local-user", DataReadRequest{
		SourceID: "conversation_history", Query: "повторная ошибка силуэт", QueryEmbedding: vector,
		EmbeddingModel: "openai/text-embedding-3-small", Limit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || result.Records[0].RecordID != "77" {
		t.Fatalf("unexpected conversation history result: %+v", result.Records)
	}
	var value map[string]any
	if err := json.Unmarshal(result.Records[0].Value, &value); err != nil {
		t.Fatal(err)
	}
	mode, _ := value["retrieval_mode"].(string)
	if value["active_role"] != "trainer" || !strings.Contains(mode, "pgvector") || len(value["context_messages"].([]any)) != 1 {
		t.Fatalf("missing role/retrieval provenance: %s", result.Records[0].Value)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDataAccessConversationHistoryFallsBackToRussianFullTextWithoutEmbeddings(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	row := map[string]any{"record_id": "91", "value": map[string]any{"content": "Раньше мы обсуждали эту тему.", "retrieval_mode": "full_text_russian_or"}}
	raw, _ := json.Marshal(row)
	mock.ExpectQuery(regexp.QuoteMeta("WITH q AS (")).
		WithArgs("local-user", "обсуждали тему", "", "", nil, nil, 3, 0, "", int64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"jsonb_build_object"}).AddRow(raw))
	result, err := (&DataAccess{DB: db}).Read(context.Background(), "local-user", DataReadRequest{
		SourceID: "conversation_history", Query: "обсуждали тему", Limit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || result.Records[0].RecordID != "91" {
		t.Fatalf("unexpected full-text fallback result: %+v", result.Records)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDataAccessEnforcesSingleUserAndDeferredSources(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reader := &DataAccess{DB: db}
	if _, err := reader.Read(context.Background(), "someone-else", DataReadRequest{SourceID: "sessions"}); err == nil {
		t.Fatal("expected single-user scope rejection")
	}
	if _, err := reader.Read(context.Background(), "local-user", DataReadRequest{SourceID: "journal"}); !errors.Is(err, ErrDataSourceUnavailable) {
		t.Fatalf("journal error=%v", err)
	}
	if _, err := reader.Read(context.Background(), "local-user", DataReadRequest{SourceID: "not-a-source"}); !errors.Is(err, ErrUnknownDataSource) {
		t.Fatalf("unknown source error=%v", err)
	}
	if _, err := reader.Read(context.Background(), "local-user", DataReadRequest{SourceID: "answers", Limit: 201}); err == nil {
		t.Fatal("expected limit rejection")
	}
}

func TestDataAccessConversationHistoryCombinesVectorAndFullTextCandidatesAndReturnsNearbyMessages(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	vector := make([]float64, 1536)
	vector[0] = 1
	mock.ExpectQuery(`(?s)WITH q AS \(.*vector_matches.*text_matches.*UNION ALL.*SUM\(1\.0/\(60\.0\+match_position\)\).*context_messages.*LATERAL`).
		WithArgs("local-user", "повторная ошибка", sqlmock.AnyArg(), "openai/text-embedding-3-small", nil, nil, 3, 0, "", int64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"jsonb_build_object"}))
	_, err = (&DataAccess{DB: db}).Read(context.Background(), "local-user", DataReadRequest{
		SourceID: "conversation_history", Query: "повторная ошибка", QueryEmbedding: vector,
		EmbeddingModel: "openai/text-embedding-3-small", Limit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
