package learningprojection

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/srs"
)

type memoryProjectionRepository struct {
	records       []learningstore.HistoryRecord
	state         json.RawMessage
	updated       time.Time
	calls         int
	reviewState   json.RawMessage
	reviewUpdated time.Time
	reviewCalls   int
}

func (r *memoryProjectionRepository) ProjectConceptState(
	_ context.Context,
	_ string,
	_ string,
	project func([]learningstore.HistoryRecord) (json.RawMessage, time.Time, error),
) error {
	r.calls++
	state, updatedAt, err := project(r.records)
	if err != nil {
		return err
	}
	r.state = append(json.RawMessage(nil), state...)
	r.updated = updatedAt
	return nil
}

func (r *memoryProjectionRepository) ProjectEvidenceReviewState(
	_ context.Context, _ string, _, _ string,
	project func([]learningstore.HistoryRecord) (json.RawMessage, time.Time, error),
) error {
	r.reviewCalls++
	state, updatedAt, err := project(r.records)
	if err != nil {
		return err
	}
	r.reviewState = append(json.RawMessage(nil), state...)
	r.reviewUpdated = updatedAt
	return nil
}

func projectionConcept() mastery.Concept {
	levels := make([]mastery.EvidenceLevelDefinition, 5)
	for i := range levels {
		levels[i] = mastery.EvidenceLevelDefinition{Level: i + 1, Title: "Level", Description: "Description"}
	}
	return mastery.Concept{ID: "concept-a", Title: "Concept A", Definition: mastery.ConceptDefinition{
		Version: "1", Description: "Definition",
		Evidence:          []mastery.EvidenceDefinition{{ID: "evidence-a", Title: "Evidence A", Description: "Evidence", Levels: levels, Sufficiency: mastery.SufficiencyPolicy{Window: 2, MinSuccesses: 1}}},
		RequiredEvidence:  []mastery.RequiredEvidence{{EvidenceID: "evidence-a", RequiredLevel: 1}},
		SuitableMechanics: []string{"single_choice"},
	}}
}

func TestRebuildConceptStateFromHistoryPersistsDeterministicSnapshot(t *testing.T) {
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	observation := mastery.EvidenceObservation{
		ID: "observation-1", ConceptID: "concept-a", EvidenceID: "evidence-a", VariantID: "variant-a",
		AttemptID: "attempt-1", TargetLevel: 1, ObservedLevel: 1, Success: true,
		CreatedAt: at.Format(time.RFC3339Nano),
	}
	payload, err := json.Marshal(map[string]any{"observation": observation})
	if err != nil {
		t.Fatal(err)
	}
	repo := &memoryProjectionRepository{records: []learningstore.HistoryRecord{{
		HistoryEvent: learningstore.HistoryEvent{EventID: "event-1", EventType: mastery.HistoryEvidenceObservationRecorded,
			OccurredAt: at, ConceptID: "concept-a", EvidenceID: "evidence-a", Payload: payload},
		Sequence: 1,
	}}}
	concept := projectionConcept()
	now := at.Add(time.Hour)

	first, err := RebuildConceptStateFromHistory(context.Background(), repo, "activity-1", concept, now, 2)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RebuildConceptStateFromHistory(context.Background(), repo, "activity-1", concept, now, 2)
	if err != nil {
		t.Fatal(err)
	}
	if first.Level != 1 || second.Level != 1 || repo.calls != 2 {
		t.Fatalf("unexpected replay result: first=%+v second=%+v calls=%d", first, second, repo.calls)
	}
	var persisted mastery.ConceptState
	if err := json.Unmarshal(repo.state, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Level != first.Level || repo.updated.IsZero() {
		t.Fatalf("persisted snapshot does not match returned state: %+v", persisted)
	}
}

func TestRebuildConceptStateFromHistoryRejectsObservationForAnotherConcept(t *testing.T) {
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	observation := mastery.EvidenceObservation{
		ID: "observation-1", ConceptID: "concept-a", EvidenceID: "evidence-a", VariantID: "variant-a",
		AttemptID: "attempt-1", TargetLevel: 1, ObservedLevel: 1, Success: true,
		CreatedAt: at.Format(time.RFC3339Nano),
	}
	payload, err := json.Marshal(map[string]any{"observation": observation})
	if err != nil {
		t.Fatal(err)
	}
	repo := &memoryProjectionRepository{records: []learningstore.HistoryRecord{{
		HistoryEvent: learningstore.HistoryEvent{EventID: "event-1", EventType: mastery.HistoryEvidenceObservationRecorded,
			OccurredAt: at, ConceptID: "concept-a", EvidenceID: "evidence-a", Payload: payload},
		Sequence: 1,
	}}}
	concept := projectionConcept()
	concept.ID = "other-concept"
	if _, err := RebuildConceptStateFromHistory(context.Background(), repo, "activity-1", concept, time.Now().UTC(), 2); err == nil {
		t.Fatal("expected observation for another Concept to be rejected")
	}
}

func TestRebuildEvidenceReviewStateFromHistoryPersistsFSRSProjection(t *testing.T) {
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	payload, _ := json.Marshal(map[string]any{"grade": srs.GradeGood})
	repo := &memoryProjectionRepository{records: []learningstore.HistoryRecord{{
		HistoryEvent: learningstore.HistoryEvent{EventID: "review-1", EventType: srs.HistorySRSReviewRecorded,
			OccurredAt: at, ConceptID: "concept-a", EvidenceID: "evidence-a", Payload: payload}, Sequence: 1,
	}}}
	state, err := RebuildEvidenceReviewStateFromHistory(context.Background(), repo, "activity-1", "concept-a", "evidence-a", at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if state.Reps != 1 || state.State != srs.ReviewActive || repo.reviewCalls != 1 || repo.reviewUpdated.IsZero() {
		t.Fatalf("unexpected review projection: state=%+v calls=%d updated=%s", state, repo.reviewCalls, repo.reviewUpdated)
	}
	var persisted srs.EvidenceReviewState
	if err := json.Unmarshal(repo.reviewState, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Reps != state.Reps || persisted.DueAt == nil || state.DueAt == nil || *persisted.DueAt != *state.DueAt {
		t.Fatalf("persisted review state differs: persisted=%+v returned=%+v", persisted, state)
	}
}
