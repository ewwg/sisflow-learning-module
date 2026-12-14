package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestTelemetryBatchKeepsGoodEventsWhenOneInsertFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock database: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectPrepare(regexp.QuoteMeta("INSERT INTO public.telemetry_events (session_id, task_id, event_type, payload)"))
	mock.ExpectPrepare(regexp.QuoteMeta("INSERT INTO public.telemetry_integrity_events"))

	// First event fails at INSERT, but its savepoint rollback must leave the
	// transaction usable for the second event.
	mock.ExpectExec(regexp.QuoteMeta("SAVEPOINT telemetry_event_sp")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT EXISTS (SELECT 1 FROM public.sessions WHERE id = $1)")).WithArgs("session-1").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.telemetry_events (session_id, task_id, event_type, payload)")).WithArgs("session-1", sqlmock.AnyArg(), "exercise_rendered", sqlmock.AnyArg()).WillReturnError(sqlmock.ErrCancelled)
	mock.ExpectExec(regexp.QuoteMeta("ROLLBACK TO SAVEPOINT telemetry_event_sp")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("RELEASE SAVEPOINT telemetry_event_sp")).WillReturnResult(sqlmock.NewResult(0, 0))

	mock.ExpectExec(regexp.QuoteMeta("SAVEPOINT telemetry_event_sp")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT EXISTS (SELECT 1 FROM public.sessions WHERE id = $1)")).WithArgs("session-1").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.telemetry_events (session_id, task_id, event_type, payload)")).WithArgs("session-1", sqlmock.AnyArg(), "exercise_rendered", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("RELEASE SAVEPOINT telemetry_event_sp")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	batch := telemetryBatch{Events: []telemetryEvent{
		{SessionID: "session-1", EventType: "exercise_rendered", Payload: json.RawMessage(`{"event_id":"event-1"}`)},
		{SessionID: "session-1", EventType: "exercise_rendered", Payload: json.RawMessage(`{"event_id":"event-2"}`)},
	}}
	body, err := json.Marshal(batch)
	if err != nil {
		t.Fatalf("marshal batch: %v", err)
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/v1/telemetry/batch", bytes.NewReader(body))
	(&TelemetryHandler{DB: db}).Handle(recorder, request)

	if recorder.Code != 200 {
		t.Fatalf("unexpected HTTP status %d: %s", recorder.Code, recorder.Body.String())
	}
	var response telemetryBatchResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Inserted != 1 || response.Failed != 1 || len(response.Results) != 2 {
		t.Fatalf("unexpected batch result: %+v", response)
	}
	if response.Results[0].Status != "failed" || response.Results[1].Status != "accepted" {
		t.Fatalf("unexpected per-event statuses: %+v", response.Results)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}
