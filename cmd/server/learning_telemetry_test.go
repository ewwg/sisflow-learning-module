package main

import "testing"

func TestRuntimeEventTypeMapping(t *testing.T) {
	cases := map[string]string{
		"attempt_started":   "learning_attempt_started",
		"answer_received":   "learning_answer_submitted",
		"answer_submitted":  "learning_answer_evaluated",
		"attempt_completed": "learning_attempt_completed",
		"hint_used":         "learning_hint_requested",
		"route_decided":     "learning_route_decided",
		"screen_completed":  "learning_step_completed",
		"course_completed":  "course_completed",
	}
	for input, want := range cases {
		if got := runtimeEventType(input); got != want {
			t.Errorf("runtimeEventType(%q) = %q, want %q", input, got, want)
		}
	}
}
