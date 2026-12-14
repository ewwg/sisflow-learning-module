package main

import (
	"context"
	"testing"
	"time"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestPersistEvidencePerformanceReplayIgnoresElapsedTimeButRejectsChangedCounters(t *testing.T) {
	createdAt := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	makeEvent := func(elapsed int64, hints int) learningruntime.Event {
		return learningruntime.Event{Type: "evidence_observation_candidate", Payload: map[string]any{
			"valid": true, "evaluation_mode": "backend", "review_grade": 1,
			"performance": learningruntime.MetricsSnapshot{
				AttemptsOnScreen: 2, ConsecutiveWrong: 1, HintsUsed: hints,
				SkipsUsed: 0, TimeOnScreenMS: elapsed, HasAnswered: true,
			},
			"observation": map[string]any{
				"id": "observation:performance-replay", "concept_id": "c1", "evidence_id": "e1",
				"variant_id": "v1", "attempt_id": "performance-replay", "target_level": 1,
				"observed_level": 0, "success": false, "created_at": createdAt.Format(time.RFC3339Nano),
			},
		}}
	}

	repo := &memoryEvidenceHistory{}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent(1200, 1)}); err != nil {
		t.Fatal(err)
	}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent(9800, 1)}); err != nil {
		t.Fatalf("replay with changed elapsed time should remain idempotent: %v", err)
	}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent(9800, 2)}); err == nil {
		t.Fatal("expected changed stable performance counter to conflict")
	}
	if len(repo.events) != 3 {
		t.Fatalf("expected one observation, one SRS event and one performance event; got %d", len(repo.events))
	}
}
