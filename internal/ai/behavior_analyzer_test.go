package ai

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestBehaviorAnalyzerComputesGroundedAnswerMetrics(t *testing.T) {
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	records := []ContextEvidence{
		{EventType: "learning_answer_submitted", Value: json.RawMessage(`{"answer":"A"}`)},
		{EventType: "learning_answer_evaluated", ObservedAt: &t1, Value: json.RawMessage(`{"correct":false,"attempt_number":1,"first_response_time_ms":1200}`)},
		{EventType: "learning_answer_evaluated", ObservedAt: &t2, Value: json.RawMessage(`{"correct":true,"attempt_number":2,"first_response_time_ms":800}`)},
		{EventType: "exercise_answer_changed", Value: json.RawMessage(`{"answer_changes":3,"previous_value":"A","next_value":"B"}`)},
	}
	got := NewBehaviorAnalyzer().Analyze([]DataReadResult{{SourceID: "answers", Records: records}})
	if got.AnswersSubmitted != 1 || got.AnswersEvaluated != 2 || got.Correct != 1 || got.Incorrect != 1 || got.AnswerChanges != 3 || got.MaxRetryDepthObserved != 1 {
		t.Fatalf("unexpected metrics: %+v", got)
	}
	if got.Accuracy == nil || *got.Accuracy != 50 {
		t.Fatalf("unexpected accuracy: %+v", got.Accuracy)
	}
	if got.MeanResponseMS == nil || *got.MeanResponseMS != 1000 {
		t.Fatalf("unexpected response mean: %+v", got.MeanResponseMS)
	}
	if got.FirstToLast != "incorrect_to_correct" {
		t.Fatalf("unexpected trend: %s", got.FirstToLast)
	}
}

func TestBehaviorAnalyzerDoesNotInventCorrectnessWhenFieldMissing(t *testing.T) {
	got := NewBehaviorAnalyzer().Analyze([]DataReadResult{{Records: []ContextEvidence{{EventType: "learning_answer_evaluated", Value: json.RawMessage(`{"result":"wrong"}`)}}}})
	if got.AnswersEvaluated != 0 || got.Accuracy != nil || len(got.Limitations) == 0 {
		t.Fatalf("missing correctness must remain unknown: %+v", got)
	}
}

func TestBehaviorAnalyzerTreatsAnswerChangesAsInterfaceEventsNotPsychology(t *testing.T) {
	got := NewBehaviorAnalyzer().Analyze([]DataReadResult{{Records: []ContextEvidence{{EventType: "exercise_answer_changed", Value: json.RawMessage(`{"answer_changes":2}`)}}}})
	if got.AnswerChanges != 2 {
		t.Fatalf("unexpected changes: %+v", got)
	}
	instruction := got.SystemInstruction()
	if !strings.Contains(instruction, "не психологический профиль") || !strings.Contains(instruction, "Не выводи диагнозы") {
		t.Fatalf("missing interpretation boundaries: %s", instruction)
	}
}

func TestBehaviorAnalyzerNoEvidence(t *testing.T) {
	got := NewBehaviorAnalyzer().Analyze(nil)
	if got.EvidenceRecords != 0 || len(got.Limitations) == 0 {
		t.Fatalf("unexpected empty analysis: %+v", got)
	}
}
