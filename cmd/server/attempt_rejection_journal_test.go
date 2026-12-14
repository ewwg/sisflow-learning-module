package main

import (
	"encoding/json"
	"testing"
	"time"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestRejectedAttemptJournalActionIsNotAReplayableSubmit(t *testing.T) {
	at := time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC)
	events := []learningruntime.Event{{
		TS: at, Type: "attempt_rejected", UnitID: "u-feedback",
		Payload: map[string]any{
			"reason": "max_attempts_reached", "maxAttempts": 2,
			"acceptedAttempts": 2, "attemptId": "server-third",
			"clientAttemptId": "client-third",
		},
	}}
	actions, err := rejectedAttemptJournalActions(events)
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 {
		t.Fatalf("journal actions = %d, want 1", len(actions))
	}
	var got struct {
		Action     string         `json:"action"`
		EventType  string         `json:"eventType"`
		UnitID     string         `json:"unitId"`
		Payload    map[string]any `json:"payload"`
		RecordedAt time.Time      `json:"_recordedAt"`
	}
	if err := json.Unmarshal(actions[0], &got); err != nil {
		t.Fatal(err)
	}
	if got.Action != "runtime_event" || got.Action == "submit" {
		t.Fatalf("rejected action encoded as %q, want runtime_event", got.Action)
	}
	if got.EventType != "attempt_rejected" || got.UnitID != "u-feedback" {
		t.Fatalf("unexpected event identity: %#v", got)
	}
	if got.Payload["reason"] != "max_attempts_reached" || got.RecordedAt != at {
		t.Fatalf("rejection evidence was not preserved: %#v", got)
	}
}
