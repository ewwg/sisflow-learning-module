package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/sisflow/learning-module/internal/learningstore"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

type memoryEvidenceHistory struct {
	events map[string]learningstore.HistoryEvent
	calls  int
}

func (m *memoryEvidenceHistory) AppendHistory(_ context.Context, _ string, event learningstore.HistoryEvent) (learningstore.HistoryRecord, error) {
	m.calls++
	if m.events == nil {
		m.events = make(map[string]learningstore.HistoryEvent)
	}
	if existing, ok := m.events[event.EventID]; ok {
		return learningstore.HistoryRecord{HistoryEvent: existing, Sequence: 1}, nil
	}
	m.events[event.EventID] = event
	return learningstore.HistoryRecord{HistoryEvent: event, Sequence: int64(len(m.events))}, nil
}

func TestPersistEvidenceObservationCandidate(t *testing.T) {
	createdAt := time.Date(2026, 11, 18, 17, 0, 0, 123456789, time.UTC)
	events := []learningruntime.Event{{
		Type: "evidence_observation_candidate",
		Payload: map[string]any{
			"valid": true, "evaluation_mode": "backend",
			"observation": map[string]any{
				"id": "observation:attempt-1", "concept_id": "concept-a", "evidence_id": "evidence-a",
				"variant_id": "variant-a", "attempt_id": "attempt-1", "target_level": 2,
				"observed_level": 2, "success": true, "created_at": createdAt.Format(time.RFC3339Nano),
			},
		},
	}}
	repo := &memoryEvidenceHistory{}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", events); err != nil {
		t.Fatal(err)
	}
	if len(repo.events) != 2 {
		t.Fatalf("expected EvidenceObservation and SRS History events, got %d", len(repo.events))
	}
	saved := repo.events["observation:attempt-1"]
	if saved.EventType != "evidence_observation_recorded" || saved.ConceptID != "concept-a" || saved.EvidenceID != "evidence-a" {
		t.Fatalf("unexpected History event: %#v", saved)
	}
	var payload struct {
		Observation map[string]any `json:"observation"`
	}
	if err := json.Unmarshal(saved.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Observation["attempt_id"] != "attempt-1" || payload.Observation["observed_level"] != float64(2) {
		t.Fatalf("unexpected observation payload: %#v", payload.Observation)
	}
	createdAtValue, ok := payload.Observation["created_at"].(string)
	if !ok {
		t.Fatalf("observation created_at has unexpected type: %#v", payload.Observation["created_at"])
	}
	parsedCreatedAt, err := time.Parse(time.RFC3339Nano, createdAtValue)
	if err != nil {
		t.Fatalf("parse normalized observation created_at: %v", err)
	}
	wantCreatedAt := createdAt.UTC().Truncate(time.Microsecond)
	if !parsedCreatedAt.Equal(wantCreatedAt) || !saved.OccurredAt.Equal(wantCreatedAt) {
		t.Fatalf("observation and History timestamps must share PostgreSQL microsecond precision: payload=%s occurred_at=%s want=%s", parsedCreatedAt, saved.OccurredAt, wantCreatedAt)
	}
	srsEvent := repo.events["srs-review:attempt-1"]
	if srsEvent.EventType != "srs_review_recorded" || srsEvent.ConceptID != "concept-a" || srsEvent.EvidenceID != "evidence-a" || !srsEvent.OccurredAt.Equal(wantCreatedAt) {
		t.Fatalf("unexpected SRS History event: %#v", srsEvent)
	}
	var srsPayload struct {
		Grade int `json:"grade"`
	}
	if err := json.Unmarshal(srsEvent.Payload, &srsPayload); err != nil || srsPayload.Grade != 3 {
		t.Fatalf("successful observation should create Good review grade: payload=%s grade=%d err=%v", srsEvent.Payload, srsPayload.Grade, err)
	}
}

func TestPersistEvidenceObservationCandidateSkipsNonBackendAuthority(t *testing.T) {
	for _, mode := range []string{"client", "hybrid", ""} {
		repo := &memoryEvidenceHistory{}
		err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{{
			Type:    "evidence_observation_candidate",
			Payload: map[string]any{"valid": true, "evaluation_mode": mode, "observation": map[string]any{}},
		}})
		if err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
		if len(repo.events) != 0 {
			t.Fatalf("mode %q must not be persisted", mode)
		}
	}
}

func TestPersistEvidenceObservationCandidateRejectsInconsistentFailure(t *testing.T) {
	repo := &memoryEvidenceHistory{}
	err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{{
		Type: "evidence_observation_candidate",
		Payload: map[string]any{
			"valid": true, "evaluation_mode": "backend",
			"observation": map[string]any{
				"id": "observation:attempt-1", "concept_id": "concept-a", "evidence_id": "evidence-a",
				"variant_id": "variant-a", "attempt_id": "attempt-1", "target_level": 1,
				"observed_level": 1, "success": false, "created_at": time.Now().UTC().Format(time.RFC3339Nano),
			},
		},
	}})
	if err == nil {
		t.Fatal("expected inconsistent failed observation to be rejected")
	}
	if len(repo.events) != 0 {
		t.Fatal("invalid observation must not be persisted")
	}
}

func TestPersistEvidenceObservationCandidateCanBeReplayed(t *testing.T) {
	createdAt := time.Date(2026, 11, 18, 17, 0, 0, 0, time.UTC)
	events := []learningruntime.Event{{
		Type: "evidence_observation_candidate",
		Payload: map[string]any{
			"valid": true, "evaluation_mode": "backend",
			"observation": map[string]any{
				"id": "observation:stable-attempt", "concept_id": "concept-a", "evidence_id": "evidence-a",
				"variant_id": "variant-a", "attempt_id": "stable-attempt", "target_level": 1,
				"observed_level": 0, "success": false, "created_at": createdAt.Format(time.RFC3339Nano),
			},
		},
	}}
	repo := &memoryEvidenceHistory{}
	for i := 0; i < 2; i++ {
		if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", events); err != nil {
			t.Fatal(err)
		}
	}
	if repo.calls != 4 {
		t.Fatalf("expected observation and SRS append to be retried idempotently, calls=%d", repo.calls)
	}
	if len(repo.events) != 2 {
		t.Fatalf("replay must leave exactly one observation and one SRS event, got %d", len(repo.events))
	}
}

func TestPersistEvidenceObservationCandidateRejectsConflictingReplay(t *testing.T) {
	createdAt := time.Date(2026, 11, 18, 17, 0, 0, 0, time.UTC)
	makeEvent := func(attemptID string) learningruntime.Event {
		return learningruntime.Event{
			Type: "evidence_observation_candidate",
			Payload: map[string]any{
				"valid": true, "evaluation_mode": "backend",
				"observation": map[string]any{
					"id": "observation:stable-id", "concept_id": "concept-a", "evidence_id": "evidence-a",
					"variant_id": "variant-a", "attempt_id": attemptID, "target_level": 1,
					"observed_level": 1, "success": true, "created_at": createdAt.Format(time.RFC3339Nano),
				},
			},
		}
	}
	repo := &memoryEvidenceHistory{}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent("attempt-1")}); err != nil {
		t.Fatal(err)
	}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent("attempt-2")}); err == nil {
		t.Fatal("expected replay with the same observation ID and different attempt to fail")
	}
	if len(repo.events) != 2 {
		t.Fatalf("conflicting replay must not append additional History events, got %d", len(repo.events))
	}
}

func TestPersistEvidenceObservationCandidatePreservesPartialFSRSGrade(t *testing.T) {
	createdAt := time.Date(2026, 11, 27, 10, 0, 0, 123456000, time.UTC)
	makeEvent := func(grade int) learningruntime.Event {
		return learningruntime.Event{
			Type: "evidence_observation_candidate",
			Payload: map[string]any{
				"valid": true, "evaluation_mode": "backend", "review_grade": grade,
				"observation": map[string]any{
					"id": "observation:partial-attempt", "concept_id": "concept-a", "evidence_id": "evidence-a",
					"variant_id": "variant-a", "attempt_id": "partial-attempt", "target_level": 2,
					"observed_level": 0, "success": false, "created_at": createdAt.Format(time.RFC3339Nano),
				},
			},
		}
	}

	repo := &memoryEvidenceHistory{}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent(2)}); err != nil {
		t.Fatal(err)
	}
	review := repo.events["srs-review:partial-attempt"]
	var payload struct {
		Grade int `json:"grade"`
	}
	if err := json.Unmarshal(review.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if review.EventType != "srs_review_recorded" || payload.Grade != 2 {
		t.Fatalf("partial credit must persist FSRS Hard (2), got event=%+v grade=%d", review, payload.Grade)
	}

	// Same attempt/observation with a different review grade is a conflicting
	// replay and must not silently overwrite the immutable SRS event.
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent(1)}); err == nil {
		t.Fatal("expected replay with a conflicting FSRS grade to fail")
	}
	if len(repo.events) != 2 {
		t.Fatalf("conflicting SRS replay must not append events, got %d", len(repo.events))
	}
}

func TestPersistEvidenceObservationCandidatePersistsPerformanceSeparately(t *testing.T) {
	createdAt := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	event := learningruntime.Event{Type: "evidence_observation_candidate", Payload: map[string]any{
		"valid": true, "evaluation_mode": "backend", "review_grade": 1,
		"performance": learningruntime.MetricsSnapshot{AttemptsOnScreen: 3, ConsecutiveWrong: 2, HintsUsed: 1, SkipsUsed: 0},
		"observation": map[string]any{"id": "observation:perf-1", "concept_id": "c1", "evidence_id": "e1", "variant_id": "v1", "attempt_id": "perf-1", "target_level": 1, "observed_level": 0, "success": false, "created_at": createdAt.Format(time.RFC3339Nano)},
	}}
	repo := &memoryEvidenceHistory{}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{event}); err != nil {
		t.Fatal(err)
	}
	record, ok := repo.events["evidence-performance:perf-1"]
	if !ok {
		t.Fatal("expected separate evidence_performance_recorded event")
	}
	if record.EventType != "evidence_performance_recorded" || record.ConceptID != "c1" || record.EvidenceID != "e1" {
		t.Fatalf("unexpected performance history: %+v", record)
	}
	var payload struct {
		Performance learningruntime.MetricsSnapshot `json:"performance"`
	}
	if err := json.Unmarshal(record.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Performance.AttemptsOnScreen != 3 || payload.Performance.ConsecutiveWrong != 2 || payload.Performance.HintsUsed != 1 {
		t.Fatalf("metrics snapshot not preserved: %+v", payload.Performance)
	}
}

func TestPersistEvidencePerformanceRejectsConflictingReplay(t *testing.T) {
	createdAt := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	makeEvent := func(hints int) learningruntime.Event {
		return learningruntime.Event{Type: "evidence_observation_candidate", Payload: map[string]any{
			"valid": true, "evaluation_mode": "backend", "review_grade": 1,
			"performance": learningruntime.MetricsSnapshot{AttemptsOnScreen: 2, ConsecutiveWrong: 1, HintsUsed: hints},
			"observation": map[string]any{"id": "observation:conflict", "concept_id": "c1", "evidence_id": "e1", "variant_id": "v1", "attempt_id": "conflict", "target_level": 1, "observed_level": 0, "success": false, "created_at": createdAt.Format(time.RFC3339Nano)},
		}}
	}
	repo := &memoryEvidenceHistory{}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent(1)}); err != nil {
		t.Fatal(err)
	}
	if err := persistEvidenceObservationCandidates(context.Background(), repo, "activity-1", []learningruntime.Event{makeEvent(2)}); err == nil {
		t.Fatal("expected conflicting performance replay to fail")
	}
}
