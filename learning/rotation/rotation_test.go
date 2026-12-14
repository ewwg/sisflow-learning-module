package rotation

import (
	"testing"

	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/srs"
)

const now = "2026-11-18T10:00:00.000Z"

func evidence(id string) mastery.EvidenceDefinition {
	return mastery.EvidenceDefinition{ID: id, Title: id, Description: id, Sufficiency: mastery.SufficiencyPolicy{Window: 4, MinSuccesses: 3}}
}
func concept(ids ...string) mastery.Concept {
	c := mastery.Concept{ID: "c1", Title: "Concept 1", Definition: mastery.ConceptDefinition{Version: "1.0.0", Description: "fixture", SuitableMechanics: []string{"m1"}}}
	for _, id := range ids {
		c.Definition.Evidence = append(c.Definition.Evidence, evidence(id))
	}
	return c
}
func variant(id, evidenceID string, level int) Variant {
	return Variant{ID: id, ConceptID: "c1", MechanicID: "m1", TargetEvidence: evidenceID, TargetLevel: level, Difficulty: 1, Version: "1.0.0", Status: "published"}
}
func bundle(ids ...string) ContentBundle {
	b := ContentBundle{Concepts: []mastery.Concept{concept(ids...)}}
	for _, id := range ids {
		b.Capabilities = append(b.Capabilities, MechanicCapability{MechanicID: "m1", EvidenceID: id, MaxLevel: 5, EvaluationMode: "backend"})
		b.Variants = append(b.Variants, variant("v-"+id, id, 1))
	}
	return b
}
func state(ids ...string) mastery.ConceptState {
	s := mastery.ConceptState{ConceptID: "c1", ClosureStatus: "open"}
	for _, id := range ids {
		s.EvidenceStates = append(s.EvidenceStates, mastery.EvidenceState{ConceptID: "c1", EvidenceID: id, Status: "unverified", Level: 0, Observations: []mastery.EvidenceObservation{}, ArchivedObservations: []mastery.EvidenceObservation{}, StabilityObservations: []mastery.EvidenceObservation{}})
	}
	return s
}
func req() RotationRequest {
	return RotationRequest{Bundle: bundle("e1"), ConceptState: state("e1"), ProgressionMode: mastery.ProgressionReinforce, Now: now}
}
func review(id, due string) srs.EvidenceReviewState {
	return srs.EvidenceReviewState{ConceptID: "c1", EvidenceID: id, State: srs.ReviewActive, Stability: 3, Difficulty: 5, DueAt: &due, UpdatedAt: "2026-11-01T10:00:00.000Z"}
}

func TestReinforceBootstrapsLevelZeroToLevelOne(t *testing.T) {
	got, err := SelectEvidenceForTraining(req())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "selected" || got.Candidate == nil || !got.Candidate.Bootstrap || got.Candidate.TargetLevel != 1 || got.Candidate.TrainerPlan.Progression.Mode != mastery.ProgressionAdvance {
		t.Fatalf("unexpected result: %#v", got)
	}
}
func TestDueEvidenceOutranksNotDue(t *testing.T) {
	r := req()
	r.Bundle = bundle("e1", "e2")
	r.ConceptState = state("e1", "e2")
	r.ReviewStates = []srs.EvidenceReviewState{review("e1", "2026-11-19T10:00:00Z"), review("e2", "2026-11-18T09:00:00Z")}
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "selected" || got.Candidate.EvidenceID != "e2" {
		t.Fatalf("unexpected selection: %#v", got)
	}
}
func TestUnverifiedWinsTieAndOldestSelectionWinsNext(t *testing.T) {
	r := req()
	r.Bundle = bundle("e1", "e2")
	r.Bundle.Variants = []Variant{variant("v1", "e1", 1), variant("v2", "e2", 1)}
	r.ConceptState = state("e1", "e2")
	r.ProgressionMode = mastery.ProgressionReinforce
	r.ConceptState.EvidenceStates[1].Status = "verified"
	r.ConceptState.EvidenceStates[1].Level = 1
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Candidate.EvidenceID != "e1" {
		t.Fatalf("unverified should win: %#v", got)
	}
	r.ConceptState.EvidenceStates[0].Status = "verified"
	r.ConceptState.EvidenceStates[0].Level = 1
	r.ProgressionMode = mastery.ProgressionAdvance
	r.Bundle.Variants = []Variant{variant("v1", "e1", 2), variant("v2", "e2", 2)}
	r.History = []EvidenceSelectionRecord{{EvidenceID: "e1", SelectedAt: "2026-11-17T10:00:00Z"}, {EvidenceID: "e2", SelectedAt: "2026-11-10T10:00:00Z"}}
	got, err = SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Candidate.EvidenceID != "e2" {
		t.Fatalf("least recently selected should win: %#v", got)
	}
}
func TestTiedCandidatesRequireExplicitChoice(t *testing.T) {
	r := req()
	r.Bundle = bundle("e1", "e2")
	r.ConceptState = state("e1", "e2")
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "selection_required" || len(got.Candidates) != 2 {
		t.Fatalf("unexpected tie result: %#v", got)
	}
}
func TestChallengeRequiresStability(t *testing.T) {
	r := req()
	r.ProgressionMode = mastery.ProgressionChallenge
	r.ConceptState.EvidenceStates[0].Status = "verified"
	r.ConceptState.EvidenceStates[0].Level = 1
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "no_eligible_evidence" || len(got.Rejections) != 1 || got.Rejections[0].Code != "CHALLENGE_REQUIRES_STABILITY" {
		t.Fatalf("unexpected challenge result: %#v", got)
	}
}
func TestChallengeAdvancesTwoLevelsAfterIndependentStabilityWindow(t *testing.T) {
	r := req()
	r.ProgressionMode = mastery.ProgressionChallenge
	r.ConceptState.EvidenceStates[0].Status = "verified"
	r.ConceptState.EvidenceStates[0].Level = 1
	for i, variantID := range []string{"v1", "v2", "v3"} {
		r.ConceptState.EvidenceStates[0].StabilityObservations = append(r.ConceptState.EvidenceStates[0].StabilityObservations, mastery.EvidenceObservation{VariantID: variantID, ObservedLevel: 1, CreatedAt: []string{"2026-11-15T10:00:00Z", "2026-11-16T10:00:00Z", "2026-11-17T10:00:00Z"}[i]})
	}
	r.Bundle.Variants = []Variant{variant("v3-target", "e1", 3)}
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "selected" || got.Candidate.TargetLevel != 3 {
		t.Fatalf("unexpected challenge result: %#v", got)
	}
}
func TestMultipleVariantsRemainTrainerChoice(t *testing.T) {
	r := req()
	r.Bundle.Variants = []Variant{variant("v1", "e1", 1), variant("v2", "e1", 1)}
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "selected" || got.Candidate.TrainerPlan.Status != "selection_required" || len(got.Candidate.EligibleVariantIDs) != 2 {
		t.Fatalf("unexpected trainer plan: %#v", got)
	}
}
func TestRejectsMissingVariantsAndArchivedEvidence(t *testing.T) {
	r := req()
	r.Bundle.Variants = nil
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "no_eligible_evidence" || got.Rejections[0].Code != "NO_ELIGIBLE_VARIANT" {
		t.Fatalf("unexpected no-variant result: %#v", got)
	}
	r = req()
	r.ConceptState.EvidenceStates[0].Status = "archived"
	got, err = SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Rejections[0].Code != "EVIDENCE_ARCHIVED" {
		t.Fatalf("unexpected archived result: %#v", got)
	}
}
func TestRejectsInvalidHistoryAndDuplicateSRSState(t *testing.T) {
	r := req()
	r.History = []EvidenceSelectionRecord{{EvidenceID: "e1", SelectedAt: "2026-11-19T10:00:00Z"}}
	if _, err := SelectEvidenceForTraining(r); err == nil {
		t.Fatal("expected future history error")
	}
	r = req()
	r.ReviewStates = []srs.EvidenceReviewState{review("e1", now), review("e1", now)}
	if _, err := SelectEvidenceForTraining(r); err == nil {
		t.Fatal("expected duplicate review error")
	}
}

func TestTrainerCanResolveExplicitVariantAndRejectIneligibleChoice(t *testing.T) {
	b := bundle("e1")
	b.Variants = []Variant{variant("v1", "e1", 1), variant("v2", "e1", 1)}
	selected := ResolveTrainingPlanForRequest(b, TrainerRequest{ConceptID: "c1", EvidenceID: "e1", CurrentLevel: 0, ProgressionMode: mastery.ProgressionAdvance, VariantID: "v2"})
	if selected.Status != "selected" || selected.Variant == nil || selected.Variant.ID != "v2" {
		t.Fatalf("explicit Variant was not selected: %#v", selected)
	}
	rejected := ResolveTrainingPlanForRequest(b, TrainerRequest{ConceptID: "c1", EvidenceID: "e1", CurrentLevel: 0, ProgressionMode: mastery.ProgressionAdvance, VariantID: "unknown"})
	if rejected.Status != "variant_not_eligible" || rejected.VariantID != "unknown" {
		t.Fatalf("ineligible Variant was not rejected: %#v", rejected)
	}
}

func TestInvalidStabilityWindowIsRejected(t *testing.T) {
	r := req()
	r.StabilityWindowSize = -1
	if _, err := SelectEvidenceForTraining(r); err == nil {
		t.Fatal("expected invalid stability window error")
	}
}

func TestReinforceUsesLatestEvidencePerformanceAfterDueAndStatus(t *testing.T) {
	r := req()
	r.Bundle = bundle("e1", "e2")
	r.ConceptState = state("e1", "e2")
	r.Performance = []EvidencePerformanceRecord{
		{EvidenceID: "e1", OccurredAt: "2026-11-18T09:00:00Z", AttemptsOnScreen: 1},
		{EvidenceID: "e2", OccurredAt: "2026-11-18T09:00:00Z", AttemptsOnScreen: 3, ConsecutiveWrong: 2, HintsUsed: 1},
	}
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "selected" || got.Candidate == nil || got.Candidate.EvidenceID != "e2" {
		t.Fatalf("reinforcement should prioritize the higher-friction Evidence among equal due/status candidates: %#v", got)
	}
}

func TestPerformanceDoesNotOverrideDuePriorityOutsideReinforce(t *testing.T) {
	r := req()
	r.Bundle = bundle("e1", "e2")
	r.ConceptState = state("e1", "e2")
	r.ProgressionMode = mastery.ProgressionAdvance
	r.ReviewStates = []srs.EvidenceReviewState{review("e1", "2026-11-19T10:00:00Z"), review("e2", "2026-11-18T09:00:00Z")}
	r.Performance = []EvidencePerformanceRecord{{EvidenceID: "e1", OccurredAt: "2026-11-18T09:00:00Z", ConsecutiveWrong: 8, HintsUsed: 5}}
	got, err := SelectEvidenceForTraining(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Candidate == nil || got.Candidate.EvidenceID != "e2" {
		t.Fatalf("performance must not override due ordering: %#v", got)
	}
}
