package ai

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestConversationHistoryKeepsConversationIDUUIDTypedForNearbyMessages(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	vector := make([]float64, 1536)
	vector[0] = 1
	mock.ExpectQuery(`(?s)WITH q AS \(.*SELECT c\.id AS conversation_id.*SELECT c\.id AS conversation_id.*WHERE m2\.conversation_id=m\.conversation_id.*UNION ALL.*WHERE m2\.conversation_id=m\.conversation_id.*`).
		WithArgs("local-user", "Как меня зовут?", sqlmock.AnyArg(), "openai/text-embedding-3-small", nil, nil, 3, 0, "", int64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"jsonb_build_object"}))

	_, err = (&DataAccess{DB: db}).Read(context.Background(), "local-user", DataReadRequest{
		SourceID: "conversation_history", Query: "Как меня зовут?", QueryEmbedding: vector,
		EmbeddingModel: "openai/text-embedding-3-small", Limit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLearningHistoryReadsSessionIDFromPayloadNotMissingColumn(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	observed := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	row := map[string]any{
		"record_id":   "learning-event-1",
		"event_type":  "concept_evidence_recorded",
		"session_id":  "activity-session-1",
		"observed_at": observed,
		"value": map[string]any{
			"sequence":   7,
			"session_id": "activity-session-1",
			"payload":    map[string]any{"session_id": "activity-session-1"},
		},
	}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	queryPattern := `(?s)SELECT jsonb_build_object\('record_id',event_id,'event_type',event_type,'session_id',COALESCE\(payload->>'session_id',payload->>'sessionId',''\).*FROM public\.learning_history_events`
	mock.ExpectQuery(queryPattern).
		WithArgs("local-user", "", nil, nil, 50, 0).
		WillReturnRows(sqlmock.NewRows([]string{"jsonb_build_object"}).AddRow(raw))

	result, err := (&DataAccess{DB: db}).Read(context.Background(), "local-user", DataReadRequest{SourceID: "learning_history"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || result.Records[0].SessionID != "activity-session-1" {
		t.Fatalf("session id not decoded from payload: %+v", result.Records)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
