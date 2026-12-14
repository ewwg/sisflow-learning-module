package httpapi

import "testing"

func TestValidateTelemetryPayloadRequiresIdentity(t *testing.T) {
	if got := validateTelemetryPayload("exercise_rendered", map[string]any{}); got == "" {
		t.Fatal("expected missing identity to be rejected")
	}
}

func TestValidateTelemetryPayloadAcceptsFrontendIdentity(t *testing.T) {
	payload := map[string]any{"event_id": "evt-1"}
	if got := validateTelemetryPayload("exercise_rendered", payload); got != "" {
		t.Fatalf("unexpected validation error: %s", got)
	}
}

func TestValidateTelemetryPayloadChecksCriticalEventFields(t *testing.T) {
	if got := validateTelemetryPayload("photo_choice_response_submitted", map[string]any{"event_id": "evt-1"}); got == "" {
		t.Fatal("expected missing photo choice fields to be rejected")
	}
	payload := map[string]any{
		"event_id":           "evt-1",
		"client_attempt_id":  "attempt-1",
		"selected_option_id": "option-a",
	}
	if got := validateTelemetryPayload("photo_choice_response_submitted", payload); got != "" {
		t.Fatalf("unexpected validation error: %s", got)
	}
}

func TestValidateTelemetryPayloadChecksLearningEvaluation(t *testing.T) {
	payload := map[string]any{
		"runtime_event_id": "runtime-1",
		"course_id":        "course-1",
		"unit_id":          "unit-1",
		"correct":          true,
	}
	if got := validateTelemetryPayload("learning_answer_evaluated", payload); got != "" {
		t.Fatalf("unexpected validation error: %s", got)
	}
}
