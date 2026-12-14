package ai

import (
	"encoding/json"
	"testing"
	"time"
)

func TestBuildProactivityCandidateRequiresRepeatedIncorrectAnswers(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	records := []ContextEvidence{}
	for i := 0; i < 5; i++ {
		payload := `{"correct":false}`
		if i == 4 {
			payload = `{"correct":true}`
		}
		at := now.Add(time.Duration(i) * time.Minute)
		records = append(records, ContextEvidence{
			RecordID: string(rune('1' + i)), SessionID: "session-1",
			EventType: "learning_answer_evaluated", ObservedAt: &at,
			Value: json.RawMessage(payload), ConfidenceKind: "recorded",
		})
	}
	candidate := buildProactivityCandidate("session-1", records)
	if candidate == nil {
		t.Fatal("expected a candidate for 4/5 incorrect answers")
	}
	if candidate.TriggerCode != "repeated_learning_errors" || candidate.Role != RoleTrainer {
		t.Fatalf("unexpected candidate: %+v", candidate)
	}
	if candidate.Evidence["session_id"] != "session-1" {
		t.Fatalf("session provenance missing: %+v", candidate.Evidence)
	}
}

func TestBuildProactivityCandidateDoesNotInferFromMissingCorrectness(t *testing.T) {
	records := []ContextEvidence{
		{EventType: "learning_answer_evaluated", Value: json.RawMessage(`{"result":"wrong"}`)},
		{EventType: "learning_answer_evaluated", Value: json.RawMessage(`{"result":"wrong"}`)},
		{EventType: "learning_answer_evaluated", Value: json.RawMessage(`{"result":"wrong"}`)},
	}
	if candidate := buildProactivityCandidate("session-2", records); candidate != nil {
		t.Fatalf("missing boolean correctness must not trigger: %+v", candidate)
	}
}

func TestBuildProactivityCandidateDoesNotTriggerBelowIncorrectRate(t *testing.T) {
	records := []ContextEvidence{}
	for i := 0; i < 5; i++ {
		correct := i != 0
		value, _ := json.Marshal(map[string]bool{"correct": correct})
		records = append(records, ContextEvidence{EventType: "learning_answer_evaluated", Value: value})
	}
	if candidate := buildProactivityCandidate("session-3", records); candidate != nil {
		t.Fatalf("weak evidence must not trigger: %+v", candidate)
	}
}
