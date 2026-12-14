package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	photoanalysis "github.com/sisflow/learning-module/learning/analysis"
)

func TestPhotoChoiceAnalysisDetachesReusedSQLBuffer(t *testing.T) {
	// database/sql drivers may reuse the destination byte slice passed to Scan.
	// Simulate that behavior: the second row overwrites the first row's buffer.
	buffer := make([]byte, 0, 256)
	buffer = append(buffer, `{"client_attempt_id":"attempt-1","task_id":"task-1","selected_option_id":"option-a","selection_sequence":["option-a"]}`...)
	first := cloneRawMessage(buffer)
	buffer = buffer[:0]
	buffer = append(buffer, `{"client_attempt_id":"attempt-2","task_id":"task-2"}`...)
	second := cloneRawMessage(buffer)

	events := []photoanalysis.Event{
		{Type: "photo_choice_response_submitted", Payload: first},
		{Type: "photo_choice_rendered", Payload: second},
	}
	groups := photoanalysis.GroupPhotoChoiceEvents(events)
	if len(groups) != 2 {
		t.Fatalf("expected two independent attempt groups, got %d", len(groups))
	}
	got := photoanalysis.AnalyzePhotoChoice(groups["attempt-1"])
	if !got.HasSubmission || got.TaskID != "task-1" || got.SelectedOptionID != "option-a" || got.SelectionCount != 1 {
		t.Fatalf("first SQL row was corrupted by buffer reuse: %+v", got)
	}
	if json.Valid(first) == false {
		t.Fatalf("cloned payload is not valid JSON: %s", first)
	}
}

func TestPhotoChoiceAnalysisEightSubmissionsFrom500000Report(t *testing.T) {
	ids := []string{
		"92031243-9b7a-461e-bf66-ca1492df5b63",
		"50f279f5-5b06-4ba0-b75e-bf13f8c335c7",
		"539b87f7-26e5-46eb-9e28-3be8bbfa3b7d",
		"532adf49-dee0-4949-b367-b09f7bc79a55",
		"5c3b7f56-0468-445b-aa07-962f1d831546",
		"4b28324a-2607-4b1e-95dc-8b9087d688b8",
		"1c10472e-3a19-4497-864d-cb1492df5b63",
		"f813d137-ebce-47c1-b9d2-241b2fde576c",
	}
	// The fixture intentionally reuses one backing buffer, just like the SQL scan loop.
	buffer := make([]byte, 0, 512)
	groups := make(map[string][]photoanalysis.Event)
	for i, id := range ids {
		buffer = buffer[:0]
		payload := map[string]any{
			"client_attempt_id":  id,
			"task_id":            "psc-fixture",
			"selected_option_id": "option-" + string(rune('a'+i)),
			"selection_sequence": []string{"option-" + string(rune('a'+i))},
			"attempt_number":     i%3 + 1,
			"retry_count":        i % 2,
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		buffer = append(buffer, encoded...)
		copied := cloneRawMessage(buffer)
		groups[id] = append(groups[id], photoanalysis.Event{Type: "photo_choice_response_submitted", Payload: copied})
	}
	if len(groups) != 8 {
		t.Fatalf("expected 8 attempt groups, got %d", len(groups))
	}
	for id, events := range groups {
		got := photoanalysis.AnalyzePhotoChoice(events)
		if !got.HasSubmission || got.ClientAttemptID != id || got.SelectedOptionID == "" || got.SelectionCount != 1 {
			t.Errorf("attempt %s not recognized: %+v", id, got)
		}
	}
}

type photoChoiceFixtureConnector struct {
	rows  [][]driver.Value
	query *string
}

func (c photoChoiceFixtureConnector) Connect(context.Context) (driver.Conn, error) {
	return &photoChoiceFixtureConn{rows: c.rows, query: c.query}, nil
}

func (c photoChoiceFixtureConnector) Driver() driver.Driver { return photoChoiceFixtureDriver{} }

type photoChoiceFixtureDriver struct{}

func (photoChoiceFixtureDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("fixture driver requires Connector")
}

type photoChoiceFixtureConn struct {
	rows  [][]driver.Value
	query *string
}

func (c *photoChoiceFixtureConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("Prepare is not supported")
}
func (c *photoChoiceFixtureConn) Close() error { return nil }
func (c *photoChoiceFixtureConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions are not supported")
}
func (c *photoChoiceFixtureConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if c.query != nil {
		*c.query = query
	}
	return &photoChoiceFixtureRows{rows: c.rows}, nil
}

type photoChoiceFixtureRows struct {
	rows [][]driver.Value
	pos  int
}

func (r *photoChoiceFixtureRows) Columns() []string {
	return []string{"event_type", "payload", "created_at"}
}
func (r *photoChoiceFixtureRows) Close() error { return nil }
func (r *photoChoiceFixtureRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.pos])
	r.pos++
	return nil
}

func TestLoadPhotoChoiceTelemetryFromReport6Fixture(t *testing.T) {
	fixture, err := os.ReadFile("../../learning/analysis/testdata/photo_choice_6_component_telemetry.json")
	if err != nil {
		t.Fatal(err)
	}
	var source []struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(fixture, &source); err != nil {
		t.Fatalf("decode report 6 fixture: %v", err)
	}
	rows := make([][]driver.Value, 0, len(source)+1)
	for i, event := range source {
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		payload["course_id"] = "photo-single-choice-lab"
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, []driver.Value{event.Type, encoded, time.Unix(int64(i+1), 0)})
	}
	rows = append(rows,
		[]driver.Value{"exercise_response_submitted", []byte(`{"course_id":"photo-single-choice-lab","client_attempt_id":"generic-attempt-1","exercise_type":"text_input","answer_summary":{"type":"string","length":6}}`), time.Unix(int64(len(rows)+1), 0)},
		[]driver.Value{"photo_choice_response_submitted", []byte(`{"course_id":"another-course","client_attempt_id":"foreign-attempt"}`), time.Unix(int64(len(rows)+2), 0)},
		[]driver.Value{"exercise_response_submitted", []byte(`{"client_attempt_id":"unscoped-attempt"}`), time.Unix(int64(len(rows)+3), 0)},
	)

	db := sql.OpenDB(photoChoiceFixtureConnector{rows: rows})
	defer db.Close()
	componentEvents, attempts, err := loadPhotoChoiceTelemetry(context.Background(), db, "fixture-session", "photo-single-choice-lab")
	if err != nil {
		t.Fatalf("load telemetry: %v", err)
	}
	if len(componentEvents) != 33 {
		t.Fatalf("expected 33 raw component events including generic exercise telemetry, got %d", len(componentEvents))
	}
	if componentEvents[len(componentEvents)-1].Type != "exercise_response_submitted" {
		t.Fatalf("generic exercise telemetry missing from report: %+v", componentEvents[len(componentEvents)-1])
	}
	for _, event := range componentEvents {
		if got := event.Payload["course_id"]; got != "photo-single-choice-lab" {
			t.Fatalf("foreign or unscoped event leaked into report: course_id=%v type=%s", got, event.Type)
		}
	}
	if len(attempts) != 9 {
		t.Fatalf("expected 9 attempt groups, got %d", len(attempts))
	}

	recognized := 0
	for _, attempt := range attempts {
		if submitted, _ := attempt["has_submission"].(bool); submitted {
			recognized++
			if attempt["selected_option_id"] == nil || attempt["selection_count"] == nil {
				t.Errorf("recognized attempt is missing selection fields: %+v", attempt)
			}
		}
	}
	if recognized != 9 {
		t.Fatalf("expected all 9 submissions to be recognized by SQL report loader, got %d", recognized)
	}
}

func TestLoadPhotoChoiceTelemetryIncludesAdaptiveTaskLifecycle(t *testing.T) {
	rows := [][]driver.Value{
		{"adaptive_task_requested", []byte(`{"course_id":"course-a","unit_id":"unit-a","concept_id":"concept-a","request_event_id":"selection-1","requested_task_instance_id":"task-1"}`), time.Unix(1, 0)},
		{"adaptive_task_variant_selection_required", []byte(`{"course_id":"course-a","unit_id":"unit-a","eligible_variant_ids":["variant-a","variant-b"]}`), time.Unix(2, 0)},
		{"adaptive_task_created", []byte(`{"course_id":"course-a","unit_id":"unit-a","task_instance_id":"task-1","exercise_id":"exercise-a","variant_id":"variant-a"}`), time.Unix(3, 0)},
		{"adaptive_task_failed", []byte(`{"course_id":"course-a","unit_id":"unit-a","error":"runtime unavailable"}`), time.Unix(4, 0)},
	}
	var query string
	db := sql.OpenDB(photoChoiceFixtureConnector{rows: rows, query: &query})
	defer db.Close()

	events, attempts, err := loadPhotoChoiceTelemetry(context.Background(), db, "activity-session", "course-a")
	if err != nil {
		t.Fatalf("load adaptive task telemetry: %v", err)
	}
	if !strings.Contains(strings.ToLower(query), "like 'adaptive_task_%'") {
		t.Fatalf("report query does not load adaptive task lifecycle events: %s", query)
	}
	if len(events) != 4 {
		t.Fatalf("expected all four adaptive lifecycle events in report telemetry, got %d: %+v", len(events), events)
	}
	want := []string{"adaptive_task_requested", "adaptive_task_variant_selection_required", "adaptive_task_created", "adaptive_task_failed"}
	for i, event := range events {
		if event.Type != want[i] {
			t.Errorf("event[%d] type = %q, want %q", i, event.Type, want[i])
		}
		if event.Payload["course_id"] != "course-a" {
			t.Errorf("event[%d] lost course scope: %+v", i, event.Payload)
		}
	}
	if len(attempts) != 0 {
		t.Fatalf("adaptive lifecycle events must not create PhotoSingleChoice attempts: %+v", attempts)
	}
}
