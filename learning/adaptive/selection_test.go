package adaptive

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/rotation"
	"github.com/sisflow/learning-module/learning/srs"
)

type memoryRepository struct {
	concept    json.RawMessage
	reviews    map[string]json.RawMessage
	history    []learningstore.HistoryRecord
	appended   []learningstore.HistoryRecord
	conceptErr error
}

func (m *memoryRepository) GetConceptState(context.Context, string, string) (json.RawMessage, error) {
	if m.conceptErr != nil {
		return nil, m.conceptErr
	}
	return m.concept, nil
}
func (m *memoryRepository) GetReviewState(_ context.Context, _, _, evidenceID string) (json.RawMessage, error) {
	value, ok := m.reviews[evidenceID]
	if !ok {
		return nil, learningstore.ErrNotFound
	}
	return value, nil
}
func (m *memoryRepository) ListHistory(_ context.Context, _ string, after int64, limit int) ([]learningstore.HistoryRecord, error) {
	out := make([]learningstore.HistoryRecord, 0)
	all := append(append([]learningstore.HistoryRecord{}, m.history...), m.appended...)
	for _, item := range all {
		if item.Sequence > after {
			out = append(out, item)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}
func (m *memoryRepository) AppendHistory(_ context.Context, _ string, event learningstore.HistoryEvent) (learningstore.HistoryRecord, error) {
	for _, item := range append(m.history, m.appended...) {
		if item.EventID == event.EventID {
			return item, nil
		}
	}
	record := learningstore.HistoryRecord{HistoryEvent: event, Sequence: int64(len(m.history) + len(m.appended) + 1)}
	m.appended = append(m.appended, record)
	return record, nil
}

func fixture() (rotation.ContentBundle, mastery.ConceptState) {
	evidence := func(id string) mastery.EvidenceDefinition {
		return mastery.EvidenceDefinition{ID: id, Title: id, Description: id, Sufficiency: mastery.SufficiencyPolicy{Window: 4, MinSuccesses: 3}}
	}
	concept := mastery.Concept{ID: "c1", Title: "Concept", Definition: mastery.ConceptDefinition{Version: "1", Description: "fixture", Evidence: []mastery.EvidenceDefinition{evidence("e1"), evidence("e2")}, SuitableMechanics: []string{"m1"}}}
	bundle := rotation.ContentBundle{Concepts: []mastery.Concept{concept}, Capabilities: []rotation.MechanicCapability{{MechanicID: "m1", EvidenceID: "e1", MaxLevel: 5}, {MechanicID: "m1", EvidenceID: "e2", MaxLevel: 5}}, Variants: []rotation.Variant{{ID: "v1", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Version: "1", Status: "published"}, {ID: "v2", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e2", TargetLevel: 1, Version: "1", Status: "published"}}}
	state := mastery.ConceptState{ConceptID: "c1", EvidenceStates: []mastery.EvidenceState{{ConceptID: "c1", EvidenceID: "e1", Status: "unverified", Level: 0}, {ConceptID: "c1", EvidenceID: "e2", Status: "unverified", Level: 0}}}
	return bundle, state
}
func repoWithState(t *testing.T) (*memoryRepository, rotation.ContentBundle) {
	t.Helper()
	bundle, state := fixture()
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	return &memoryRepository{concept: raw, reviews: map[string]json.RawMessage{}}, bundle
}
func request(repo *memoryRepository, bundle rotation.ContentBundle) SelectNextEvidenceRequest {
	return SelectNextEvidenceRequest{Repository: repo, SessionID: "activity-session", Bundle: bundle, ConceptID: "c1", ProgressionMode: mastery.ProgressionReinforce, Now: "2026-11-20T10:00:00.000Z", EventID: "selection-1"}
}

func TestAdaptiveSelectionUsesPersistedEvidencePerformanceHistory(t *testing.T) {
	repo, bundle := repoWithState(t)
	repo.history = []learningstore.HistoryRecord{
		{HistoryEvent: learningstore.HistoryEvent{
			EventID: "performance-e1", EventType: "evidence_performance_recorded",
			OccurredAt: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC), ConceptID: "c1", EvidenceID: "e1",
			Payload: json.RawMessage(`{"attempt_id":"attempt-1","variant_id":"v1","performance":{"attemptsOnScreen":1,"consecutiveWrong":0,"hintsUsed":0,"skipsUsed":0}}`),
		}, Sequence: 1},
		{HistoryEvent: learningstore.HistoryEvent{
			EventID: "performance-e2", EventType: "evidence_performance_recorded",
			OccurredAt: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC), ConceptID: "c1", EvidenceID: "e2",
			Payload: json.RawMessage(`{"attempt_id":"attempt-2","variant_id":"v2","performance":{"attemptsOnScreen":3,"consecutiveWrong":2,"hintsUsed":1,"skipsUsed":0}}`),
		}, Sequence: 2},
	}

	result, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err != nil {
		t.Fatal(err)
	}
	if result.Selection.Status != "selected" || result.Selection.Candidate == nil || result.Selection.Candidate.EvidenceID != "e2" {
		t.Fatalf("Adaptive did not use persisted performance to prioritize the higher-friction Evidence: %#v", result.Selection)
	}
}

func TestSelectNextEvidenceLoadsStateAndAppendsAuditHistory(t *testing.T) {
	repo, bundle := repoWithState(t)
	bundle.Variants = bundle.Variants[:1]
	result, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err != nil {
		t.Fatal(err)
	}
	if result.Selection.Status != "selected" || result.HistoryRecord == nil {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.HistoryRecord.EventType != "evidence_selected" || result.HistoryRecord.EvidenceID != result.Selection.Candidate.EvidenceID {
		t.Fatalf("wrong history event: %#v", result.HistoryRecord)
	}
	if len(repo.appended) != 1 {
		t.Fatalf("expected one audit event, got %d", len(repo.appended))
	}
}
func TestSelectionTieDoesNotAppendHistory(t *testing.T) {
	repo, bundle := repoWithState(t)
	result, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err != nil {
		t.Fatal(err)
	}
	if result.Selection.Status != "selection_required" || result.HistoryRecord != nil || len(repo.appended) != 0 {
		t.Fatalf("tie must not be persisted as a choice: %#v", result)
	}
}
func TestMissingSRSRowsAreTreatedAsDue(t *testing.T) {
	repo, bundle := repoWithState(t)
	bundle.Variants = bundle.Variants[:1]
	result, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err != nil {
		t.Fatal(err)
	}
	if result.Selection.Status != "selected" || !result.Selection.Candidate.IsDue {
		t.Fatalf("missing SRS state should be due: %#v", result.Selection)
	}
}
func TestMismatchedConceptStateIsRejected(t *testing.T) {
	repo, bundle := repoWithState(t)
	var state mastery.ConceptState
	if err := json.Unmarshal(repo.concept, &state); err != nil {
		t.Fatal(err)
	}
	state.ConceptID = "other"
	repo.concept, _ = json.Marshal(state)
	if _, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle)); err == nil {
		t.Fatal("expected mismatched ConceptState error")
	}
}
func TestSelectionHistoryPayloadIncludesDecision(t *testing.T) {
	repo, bundle := repoWithState(t)
	bundle.Variants = bundle.Variants[:1]
	// The single eligible Evidence is selected, and the persisted event carries the chosen target.
	result, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err != nil {
		t.Fatal(err)
	}
	if result.HistoryRecord == nil {
		t.Fatal("expected persisted selection")
	}
	var payload map[string]any
	if err := json.Unmarshal(result.HistoryRecord.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["requested_mode"] != string(mastery.ProgressionReinforce) || payload["target_level"] != float64(1) || payload["bootstrap"] != true {
		t.Fatalf("unexpected selection payload: %#v", payload)
	}
}
func TestReviewStateMustMatchRequestedEvidence(t *testing.T) {
	repo, bundle := repoWithState(t)
	wrong, _ := json.Marshal(srs.EvidenceReviewState{ConceptID: "c1", EvidenceID: "other", State: srs.ReviewNew, UpdatedAt: "2026-11-20T10:00:00Z"})
	repo.reviews["e1"] = wrong
	_, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err == nil || !strings.Contains(err.Error(), "persisted SRS state does not match") {
		t.Fatalf("expected mismatched review state error, got %v", err)
	}
}
func TestHistoryPagesAreReadUntilExhausted(t *testing.T) {
	repo, bundle := repoWithState(t)
	bundle.Variants = bundle.Variants[:1]
	for i := 0; i < 501; i++ {
		repo.history = append(repo.history, learningstore.HistoryRecord{HistoryEvent: learningstore.HistoryEvent{EventID: fmt.Sprintf("h-%d", i), EventType: "other", OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, Sequence: int64(i + 1)})
	}
	result, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err != nil {
		t.Fatal(err)
	}
	if result.HistoryRecord == nil {
		t.Fatal("expected selection event after reading paged history")
	}
}

func TestReusedHistoryEventIDWithDifferentSelectionIsRejected(t *testing.T) {
	repo, bundle := repoWithState(t)
	bundle.Variants = bundle.Variants[:1]
	repo.history = []learningstore.HistoryRecord{{HistoryEvent: learningstore.HistoryEvent{
		EventID: "selection-1", EventType: "evidence_selected", OccurredAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC),
		ConceptID: "c1", EvidenceID: "different-evidence", Payload: json.RawMessage(`{"requested_mode":"REINFORCE","target_level":1,"bootstrap":true}`),
	}, Sequence: 1}}
	_, err := SelectNextEvidenceForTraining(context.Background(), request(repo, bundle))
	if err == nil || !strings.Contains(err.Error(), "different selection") {
		t.Fatalf("expected reused event ID error, got %v", err)
	}
}

func TestSelectionRetryReturnsExistingEventWithoutAppendingDuplicate(t *testing.T) {
	repo, bundle := repoWithState(t)
	bundle.Variants = bundle.Variants[:1]
	req := request(repo, bundle)
	first, err := SelectNextEvidenceForTraining(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SelectNextEvidenceForTraining(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if first.HistoryRecord == nil || second.HistoryRecord == nil || first.HistoryRecord.EventID != second.HistoryRecord.EventID {
		t.Fatalf("retry did not return original selection: first=%#v second=%#v", first, second)
	}
	if len(repo.appended) != 1 {
		t.Fatalf("retry appended duplicate history: %#v", repo.appended)
	}
}
