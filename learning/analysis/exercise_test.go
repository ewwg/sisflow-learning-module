package analysis

import (
	"encoding/json"
	"testing"
)

func exerciseEvent(t string, p map[string]any) Event {
	b, _ := json.Marshal(p)
	return Event{Type: t, Payload: b}
}

func TestExerciseTelemetryMetricsAggregatesObservedValuesOnly(t *testing.T) {
	got := ExerciseTelemetryMetrics([]Event{
		exerciseEvent("exercise_first_interaction", map[string]any{"client_attempt_id": "a1", "first_response_time_ms": 120.4}),
		exerciseEvent("exercise_response_submitted", map[string]any{"client_attempt_id": "a1", "attempt_duration_ms": 900, "total_duration_ms": 1200, "interaction_count": 3, "answer_changes": 1, "focus_change_count": 2}),
		exerciseEvent("exercise_rendered", map[string]any{"client_attempt_id": "a2"}),
		exerciseEvent("exercise_response_submitted", map[string]any{"client_attempt_id": "a3", "attempt_duration_ms": nil}),
		exerciseEvent("exercise_interaction", map[string]any{"interaction_count": 99}),
		exerciseEvent("learning_hint_used", map[string]any{"client_attempt_id": "a1"}),
	})
	if got["attempts_observed"] != 3 || got["submissions_observed"] != 2 || got["open_attempts"] != 1 {
		t.Fatalf("attempt counts: %#v", got)
	}
	if got["first_response_time_ms"] != float64(120.4) || got["first_response_time_observed"] != 1 {
		t.Fatalf("first response: %#v", got)
	}
	if got["attempt_duration_ms"] != float64(900) || got["attempt_duration_observed"] != 1 {
		t.Fatalf("duration must ignore missing values: %#v", got)
	}
	if got["unattributed_events"] != 1 || got["hint_events"] != 1 {
		t.Fatalf("coverage counters: %#v", got)
	}
}

func TestExerciseTelemetryMetricsDoesNotInventZeroForMissingMetric(t *testing.T) {
	got := ExerciseTelemetryMetrics([]Event{exerciseEvent("exercise_response_submitted", map[string]any{"client_attempt_id": "a"})})
	if got["attempt_duration_ms"] != nil || got["attempt_duration_observed"] != 0 {
		t.Fatalf("missing metric was fabricated: %#v", got)
	}
}
