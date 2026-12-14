package analysis

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func ev(kind string, v any) Event { b, _ := json.Marshal(v); return Event{Type: kind, Payload: b} }
func ptr[T any](v T) *T           { return &v }

func TestAnalyzePhotoChoice(t *testing.T) {
	events := []Event{
		ev("photo_choice_first_interaction", map[string]any{"client_attempt_id": "a1", "task_id": "task-1", "first_response_time_ms": int64(1250)}),
		ev("photo_choice_answer_changed", map[string]any{"client_attempt_id": "a1"}),
		ev("photo_choice_response_submitted", map[string]any{"client_attempt_id": "a1", "attempt_duration_ms": int64(4200), "submission_delay_after_first_interaction_ms": int64(2950), "answer_changes": 1, "selection_sequence": []string{"x", "y"}, "focus_change_count": 2, "selected_option_id": "y"}),
		ev("hint_used", map[string]any{"clientAttemptId": "a1"}),
	}
	got := AnalyzePhotoChoice(events)
	if got.ClientAttemptID != "a1" || got.TaskID != "task-1" || got.AnswerChanges != 1 || got.SelectionCount != 2 || got.HintUsageCount != 1 || !got.HasSubmission {
		t.Fatalf("unexpected metrics: %+v", got)
	}
	if got.FirstResponseTimeMS == nil || *got.FirstResponseTimeMS != 1250 || got.DecisionTimeMS == nil || *got.DecisionTimeMS != 2950 || got.AttemptDurationMS == nil || *got.AttemptDurationMS != 4200 {
		t.Fatalf("timings missing: %+v", got)
	}
	if !reflect.DeepEqual(got.SelectionSequence, []string{"x", "y"}) {
		t.Fatalf("sequence: %#v", got.SelectionSequence)
	}
}

func TestAnalyzeDoesNotInventMissingTimings(t *testing.T) {
	got := AnalyzePhotoChoice([]Event{ev("photo_choice_response_submitted", map[string]any{"client_attempt_id": "a2", "attempt_duration_ms": nil})})
	if got.FirstResponseTimeMS != nil || got.DecisionTimeMS != nil || got.AttemptDurationMS != nil {
		t.Fatalf("invented timing: %+v", got)
	}
}

func TestGroupEventsByClientAttempt(t *testing.T) {
	events := []Event{ev("x", map[string]any{"client_attempt_id": "b"}), ev("x", map[string]any{"client_attempt_id": "a"}), ev("x", map[string]any{"client_attempt_id": "b"})}
	groups := GroupPhotoChoiceEvents(events)
	if len(groups["b"]) != 2 || !reflect.DeepEqual(SortedAttemptIDs(groups), []string{"a", "b"}) {
		t.Fatalf("bad grouping: %#v", groups)
	}
}

func TestAnalyzePhotoChoiceHandlesRealTelemetryEventNamesAndCamelCaseIDs(t *testing.T) {
	events := []Event{
		ev("photo_choice_first_interaction", map[string]any{"clientAttemptId": "attempt-42", "task_id": "psc-real", "first_response_time_ms": 900}),
		ev("component.photo_choice_response_submitted", map[string]any{"client_attempt_id": "attempt-42", "task_id": "psc-real", "selected_option_id": "option-b", "attempt_duration_ms": 2400, "answer_changes": 1}),
	}
	got := AnalyzePhotoChoice(events)
	if !got.HasSubmission || got.ClientAttemptID != "attempt-42" || got.SelectedOptionID != "option-b" {
		t.Fatalf("submission not correlated: %+v", got)
	}
	if got.SelectionCount != 1 {
		t.Fatalf("final selected option should count as one selection: %+v", got)
	}
}

func TestAnalyzePhotoChoiceIncludesReportMetricsAndRuntimeHintEvents(t *testing.T) {
	attemptNumber, retryCount := 2, 1
	events := []Event{
		ev("photo_choice_first_interaction", map[string]any{"client_attempt_id": "real-attempt", "task_id": "psc-feedback-004", "first_response_time_ms": 3450}),
		ev("photo_choice_behavior_applied", map[string]any{"client_attempt_id": "real-attempt", "task_id": "psc-feedback-004", "behavior_version": "v3", "effective_behavior": map[string]any{"max_attempts": 2, "show_photo": true}}),
		ev("photo_choice_response_submitted", map[string]any{
			"client_attempt_id": "real-attempt", "task_id": "psc-feedback-004", "selected_option_id": "b",
			"selection_sequence": []string{"b"}, "attempt_duration_ms": int64(4823), "total_duration_ms": int64(48755),
			"submission_delay_after_first_interaction_ms": int64(1372), "answer_changes": nil,
			"focus_change_count": nil, "attempt_number": attemptNumber, "retry_count": retryCount,
			"submitted_at": "2026-11-05T17:56:23.056Z", "behavior_version": "v3",
		}),
		ev("learning_hint_requested", map[string]any{"clientAttemptId": "real-attempt", "elementId": "task"}),
	}
	got := AnalyzePhotoChoice(events)
	if !got.HasSubmission || got.SelectedOptionID != "b" || got.SelectionCount != 1 {
		t.Fatalf("submission not aggregated: %+v", got)
	}
	if got.AttemptNumber == nil || *got.AttemptNumber != 2 || got.RetryCount == nil || *got.RetryCount != 1 {
		t.Fatalf("attempt ordinal metrics missing: %+v", got)
	}
	if got.TotalDurationMS == nil || *got.TotalDurationMS != 48755 || got.SubmittedAt == "" {
		t.Fatalf("task timing metrics missing: %+v", got)
	}
	if got.HintUsageCount != 1 {
		t.Fatalf("runtime hint event was not counted: %+v", got)
	}
	if got.AnswerChangesSeen || got.FocusChangesSeen || got.SelectionSequenceSeen == false {
		t.Fatalf("disabled metrics must remain distinguishable from measured zero: %+v", got)
	}
	if got.BehaviorVersion == nil || *got.BehaviorVersion != "v3" || got.EffectiveBehavior["max_attempts"] == nil {
		t.Fatalf("effective behavior snapshot missing: %+v", got)
	}
}

// Regression fixture mirrors the seven submitted component events in
// library/400000.txt, including retries with fresh client_attempt_id values.
func TestReport400000AllSevenSubmissionsAreRecognized(t *testing.T) {
	ids := []string{
		"539e2be1-a5de-461c-95a2-2b527f0f5a6d",
		"a7741a79-316d-4922-af6e-369ff7967306",
		"d8adf3d8-f85e-4d69-ab95-3375b29c2088",
		"ee4779c9-8f5d-4364-9a52-8da5ce66c7d1",
		"51ce5b39-a881-41dc-8549-916b8b3c1734",
		"5bcea391-b115-4500-9706-12346dfe6382",
		"f2aef298-906d-47bb-868a-5e34c2baed91",
	}
	events := make([]Event, 0, len(ids)*2)
	for i, id := range ids {
		events = append(events,
			ev("photo_choice_behavior_applied", map[string]any{
				"client_attempt_id": id, "task_id": "psc-fixture", "behavior_version": "bhv-report",
				"effective_behavior": map[string]any{"layout": "grid", "columns": 2},
			}),
			ev("photo_choice_response_submitted", map[string]any{
				"client_attempt_id": id, "task_id": "psc-fixture", "selected_option_id": []string{"pencil", "a-line", "img-a", "img-b", "pencil", "c", "d"}[i],
				"selection_sequence": []string{[]string{"pencil", "a-line", "img-a", "img-b", "pencil", "c", "d"}[i]},
				"attempt_number":     1 + i%2, "attempt_duration_ms": 2276,
			}),
		)
	}
	groups := GroupPhotoChoiceEvents(events)
	if len(groups) != 7 {
		t.Fatalf("expected seven client attempt groups, got %d", len(groups))
	}
	recognized := 0
	for id, group := range groups {
		got := AnalyzePhotoChoice(group)
		if !got.HasSubmission || got.SelectedOptionID == "" || got.SelectionCount != 1 {
			t.Errorf("submission for %s not recognized: %+v", id, got)
			continue
		}
		recognized++
	}
	if recognized != 7 {
		t.Fatalf("expected seven recognized submissions, got %d", recognized)
	}
}

func TestReport6RealComponentTelemetryRecognizesAllSubmissions(t *testing.T) {
	data, err := os.ReadFile("testdata/photo_choice_6_component_telemetry.json")
	if err != nil {
		t.Fatal(err)
	}
	var rawEvents []struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &rawEvents); err != nil {
		t.Fatalf("decode report fixture: %v", err)
	}
	events := make([]Event, 0, len(rawEvents))
	for _, event := range rawEvents {
		events = append(events, Event{Type: event.Type, Payload: append(json.RawMessage(nil), event.Payload...)})
	}

	groups := GroupPhotoChoiceEvents(events)
	if len(groups) != 9 {
		t.Fatalf("expected 9 client attempt groups from report 6.txt, got %d", len(groups))
	}

	recognized := 0
	for id, group := range groups {
		got := AnalyzePhotoChoice(group)
		if !got.HasSubmission {
			continue
		}
		recognized++
		if got.ClientAttemptID != id || got.SelectedOptionID == "" || got.SelectionCount == 0 {
			t.Errorf("incomplete submission aggregate for %s: %+v", id, got)
		}
		if got.AttemptDurationMS == nil || got.DecisionTimeMS == nil || got.TotalDurationMS == nil {
			t.Errorf("fractional timing values were not decoded for %s: %+v", id, got)
		}
	}
	if recognized != 9 {
		t.Fatalf("expected all 9 raw submissions to be recognized, got %d", recognized)
	}

	// Fractional browser timings are rounded to the report's integer-ms contract.
	basicRetry := AnalyzePhotoChoice(groups["7668db58-f09c-4324-a075-7d4de97bb282"])
	if basicRetry.AttemptDurationMS == nil || *basicRetry.AttemptDurationMS != 1780 || basicRetry.TotalDurationMS == nil || *basicRetry.TotalDurationMS != 9220 {
		t.Errorf("fractional timing values were not rounded consistently: %+v", basicRetry)
	}

	// The feedback task records two selections in one attempt; do not collapse
	// the sequence to only its final option.
	feedback := AnalyzePhotoChoice(groups["d01243db-605b-4ce0-a520-b7873dee4525"])
	if feedback.SelectionCount != 2 || !reflect.DeepEqual(feedback.SelectionSequence, []string{"b", "c"}) {
		t.Errorf("feedback selection sequence was not preserved: %+v", feedback)
	}

	// The hint event uses the runtime's camelCase clientAttemptId field.
	hinted := AnalyzePhotoChoice(groups["07a1b3cc-1761-46aa-8833-189fe281ba66"])
	if hinted.HintUsageCount != 1 {
		t.Errorf("hint event was not correlated to the attempt: %+v", hinted)
	}
}
