package mastery

import (
	"encoding/json"
	"reflect"
	"testing"
)

func testConcept() Concept {
	return Concept{ID: "concept-a", Title: "Concept A", Definition: ConceptDefinition{
		Version: "1", Description: "test",
		Evidence: []EvidenceDefinition{
			testEvidence("evidence-a", 3, 2),
			testEvidence("evidence-b", 2, 1),
		},
		RequiredEvidence:  []RequiredEvidence{{EvidenceID: "evidence-a", RequiredLevel: 1}, {EvidenceID: "evidence-b", RequiredLevel: 1}},
		SuitableMechanics: []string{"single_choice"},
	}}
}

func testEvidence(id string, window, minSuccesses int) EvidenceDefinition {
	levels := make([]EvidenceLevelDefinition, 0, MaxLevel)
	for level := 1; level <= MaxLevel; level++ {
		levels = append(levels, EvidenceLevelDefinition{Level: level, Title: "Level", Description: "Level description"})
	}
	return EvidenceDefinition{ID: id, Title: "Evidence", Description: "Evidence description", Levels: levels,
		Sufficiency: SufficiencyPolicy{Window: window, MinSuccesses: minSuccesses}}
}

func obs(id, evidence, variant, at string, level int, success bool) EvidenceObservation {
	return EvidenceObservation{ID: id, ConceptID: "concept-a", EvidenceID: evidence, VariantID: variant,
		AttemptID: "attempt-" + id, TargetLevel: 1, ObservedLevel: level, Success: success, CreatedAt: at}
}

func TestInitialConceptStateCreatesUnverifiedEvidence(t *testing.T) {
	state, err := CreateInitialConceptState(testConcept(), "2026-11-19T10:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if state.Level != 0 || state.ClosureStatus != "open" || len(state.EvidenceStates) != 2 {
		t.Fatalf("unexpected initial state: %+v", state)
	}
	for _, evidence := range state.EvidenceStates {
		if evidence.Status != "unverified" || evidence.Level != 0 || len(evidence.Observations) != 0 || evidence.Observations == nil || evidence.StabilityObservations == nil || evidence.ArchivedObservations == nil {
			t.Fatalf("unexpected initial Evidence state: %+v", evidence)
		}
	}
}

func TestFailedObservationOccupiesRollingWindow(t *testing.T) {
	policy := SufficiencyPolicy{Window: 3, MinSuccesses: 2}
	items := []EvidenceObservation{
		{ObservedLevel: 1, CreatedAt: "2026-01-01T00:00:00Z"},
		{ObservedLevel: 1, CreatedAt: "2026-01-02T00:00:00Z"},
		{ObservedLevel: 0, CreatedAt: "2026-01-03T00:00:00Z"},
	}
	ok, err := isEvidenceSufficient(items, policy, 1)
	if err != nil || !ok {
		t.Fatalf("expected 2/3 sufficient, got %v, %v", ok, err)
	}
	items = append(items, EvidenceObservation{ObservedLevel: 0, CreatedAt: "2026-01-04T00:00:00Z"})
	ok, err = isEvidenceSufficient(items, policy, 1)
	if err != nil || ok {
		t.Fatalf("failure should evict oldest success, got %v, %v", ok, err)
	}
}

func TestEvidenceLevelIsCumulative(t *testing.T) {
	policy := SufficiencyPolicy{Window: 3, MinSuccesses: 2}
	items := []EvidenceObservation{
		{ObservedLevel: 2, CreatedAt: "2026-01-01T00:00:00Z"},
		{ObservedLevel: 1, CreatedAt: "2026-01-02T00:00:00Z"},
		{ObservedLevel: 1, CreatedAt: "2026-01-03T00:00:00Z"},
	}
	level, err := calculateEvidenceLevel(items, policy)
	if err != nil || level != 1 {
		t.Fatalf("expected cumulative level 1, got %d, %v", level, err)
	}
	items[2].ObservedLevel = 2
	level, err = calculateEvidenceLevel(items, policy)
	if err != nil || level != 2 {
		t.Fatalf("expected level 2, got %d, %v", level, err)
	}
}

func TestStabilityRequiresIndependentVariants(t *testing.T) {
	items := []EvidenceObservation{
		{VariantID: "a", ObservedLevel: 2, CreatedAt: "2026-01-01T00:00:00Z"},
		{VariantID: "a", ObservedLevel: 0, CreatedAt: "2026-01-02T00:00:00Z"},
		{VariantID: "b", ObservedLevel: 2, CreatedAt: "2026-01-03T00:00:00Z"},
		{VariantID: "c", ObservedLevel: 2, CreatedAt: "2026-01-04T00:00:00Z"},
	}
	stable, err := isEvidenceStable(items, 2, 3)
	if err != nil || !stable {
		t.Fatalf("expected independent variants a,b,c to be stable; got %v, %v", stable, err)
	}
	items = append(items, EvidenceObservation{VariantID: "d", ObservedLevel: 0, CreatedAt: "2026-01-05T00:00:00Z"})
	stable, err = isEvidenceStable(items, 2, 3)
	if err != nil || stable {
		t.Fatalf("latest independent window includes failure; got %v, %v", stable, err)
	}
}

func TestApplyObservationVerifiesAndRecalculatesConcept(t *testing.T) {
	concept := testConcept()
	state, err := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	first := obs("a1", "evidence-a", "variant-a1", "2026-01-02T00:00:00Z", 1, true)
	state, err = ApplyConceptEvidenceObservation(concept, state, first, 3)
	if err != nil {
		t.Fatal(err)
	}
	if state.EvidenceStates[0].Status != "unverified" || state.Level != 0 {
		t.Fatalf("one success must not verify Evidence: %+v", state)
	}
	second := obs("a2", "evidence-a", "variant-a2", "2026-01-03T00:00:00Z", 1, true)
	state, err = ApplyConceptEvidenceObservation(concept, state, second, 3)
	if err != nil {
		t.Fatal(err)
	}
	if state.EvidenceStates[0].Status != "verified" || state.EvidenceStates[0].Level != 1 {
		t.Fatalf("Evidence should be verified at level 1: %+v", state.EvidenceStates[0])
	}
	if state.Level != 0 {
		t.Fatalf("Concept must remain level 0 until every required Evidence is verified, got %d", state.Level)
	}
	b := obs("b1", "evidence-b", "variant-b1", "2026-01-04T00:00:00Z", 1, true)
	state, err = ApplyConceptEvidenceObservation(concept, state, b, 3)
	if err != nil {
		t.Fatal(err)
	}
	if state.Level != 1 {
		t.Fatalf("Concept should reach level 1 when all required Evidence are verified, got %d", state.Level)
	}
}

func TestVerifiedStatusDoesNotRevertOnLaterFailure(t *testing.T) {
	concept := testConcept()
	state, _ := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z")
	for i, variant := range []string{"v1", "v2"} {
		state, _ = ApplyConceptEvidenceObservation(concept, state, obs("s"+variant, "evidence-a", variant, []string{"2026-01-02T00:00:00Z", "2026-01-03T00:00:00Z"}[i], 1, true), 3)
	}
	state, err := ApplyConceptEvidenceObservation(concept, state, obs("failure", "evidence-a", "v3", "2026-01-04T00:00:00Z", 0, false), 3)
	if err != nil {
		t.Fatal(err)
	}
	state, err = ApplyConceptEvidenceObservation(concept, state, obs("failure-2", "evidence-a", "v4", "2026-01-05T00:00:00Z", 0, false), 3)
	if err != nil {
		t.Fatal(err)
	}
	if state.EvidenceStates[0].Status != "verified" {
		t.Fatal("verified status must be sticky until explicit reopening")
	}
	if state.EvidenceStates[0].Level != 0 {
		t.Fatalf("rolling mastery level should fall to 0, got %d", state.EvidenceStates[0].Level)
	}
}

func TestReopenArchivesAndClearsWindows(t *testing.T) {
	concept := testConcept()
	state, _ := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z")
	state, _ = ApplyConceptEvidenceObservation(concept, state, obs("one", "evidence-a", "v1", "2026-01-02T00:00:00Z", 1, true), 3)
	before := state.EvidenceStates[0]
	reopened, err := ReopenConceptEvidence(concept, state, "evidence-a", "2026-01-03T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	after := reopened.EvidenceStates[0]
	if after.Status != "unverified" || after.Level != 0 || len(after.Observations) != 0 || len(after.StabilityObservations) != 0 || len(after.ArchivedObservations) != 1 || reopened.ClosureStatus != "reopened" {
		t.Fatalf("unexpected reopened state: %+v", reopened)
	}
	if len(before.Observations) != 1 {
		t.Fatal("input state was mutated")
	}
}

func TestRejectsWrongConceptAndInconsistentOutcome(t *testing.T) {
	concept := testConcept()
	state, _ := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z")
	wrong := obs("x", "evidence-a", "v1", "2026-01-02T00:00:00Z", 1, true)
	wrong.ConceptID = "other"
	if _, err := ApplyConceptEvidenceObservation(concept, state, wrong, 3); err == nil {
		t.Fatal("expected wrong Concept to be rejected")
	}
	bad := obs("y", "evidence-a", "v1", "2026-01-02T00:00:00Z", 1, false)
	if _, err := ApplyConceptEvidenceObservation(concept, state, bad, 3); err == nil {
		t.Fatal("expected failed observation with nonzero level to be rejected")
	}
}

func TestInputStateIsNotMutatedAndJSONShapeIsStable(t *testing.T) {
	concept := testConcept()
	state, _ := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z")
	before, _ := json.Marshal(state)
	_, err := ApplyConceptEvidenceObservation(concept, state, obs("one", "evidence-a", "v1", "2026-01-02T00:00:00Z", 1, true), 3)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(state)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("input state was mutated")
	}
	var decoded map[string]any
	if err := json.Unmarshal(after, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["evidence_states"]; !ok {
		t.Fatal("expected snake_case contract JSON field evidence_states")
	}
}

func TestRejectsDuplicateAndUnknownRequiredEvidence(t *testing.T) {
	concept := testConcept()
	concept.Definition.RequiredEvidence = append(concept.Definition.RequiredEvidence, RequiredEvidence{EvidenceID: "evidence-a", RequiredLevel: 1})
	if _, err := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z"); err == nil {
		t.Fatal("expected duplicate required Evidence to fail")
	}
}

func closureReadyState(concept Concept) ConceptState {
	state, _ := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z")
	for i := range state.EvidenceStates {
		state.EvidenceStates[i].Status = "verified"
		state.EvidenceStates[i].Level = 2
		state.EvidenceStates[i].StabilityObservations = []EvidenceObservation{
			{VariantID: "variant-a", ObservedLevel: 2, CreatedAt: "2026-01-02T00:00:00Z"},
			{VariantID: "variant-b", ObservedLevel: 2, CreatedAt: "2026-01-03T00:00:00Z"},
		}
	}
	return state
}

func TestEvaluateConceptClosureClosesWhenAllGatesPass(t *testing.T) {
	concept := testConcept()
	concept.Definition.RequiredEvidence[0].RequiredLevel = 2
	concept.Definition.RequiredEvidence[0].RequiredStabilityChecks = 2
	concept.Definition.RequiredMechanics = []string{"single_choice"}
	concept.Definition.MechanicCoverage = []MechanicCoverageRequirement{{MechanicID: "single_choice", MinValidAttempts: 2}}
	concept.Definition.TransferRequired = true
	state := closureReadyState(concept)

	evaluation, err := EvaluateConceptClosure(concept, state, map[string]int{"single_choice": 2}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !evaluation.Closed || len(evaluation.Blockers) != 0 {
		t.Fatalf("expected closed Concept, got %+v", evaluation)
	}
}

func TestEvaluateConceptClosureReportsIndependentBlockers(t *testing.T) {
	tests := []struct {
		name        string
		mutate      func(*Concept, *ConceptState)
		attempts    map[string]int
		transfer    bool
		wantBlocker string
	}{
		{name: "unverified evidence", mutate: func(_ *Concept, s *ConceptState) { s.EvidenceStates[0].Status = "unverified" }, wantBlocker: "EVIDENCE_UNVERIFIED:evidence-a"},
		{name: "low evidence level", mutate: func(_ *Concept, s *ConceptState) { s.EvidenceStates[0].Level = 0 }, wantBlocker: "EVIDENCE_LEVEL_LOW:evidence-a"},
		{name: "insufficient stability", mutate: func(_ *Concept, s *ConceptState) {
			s.EvidenceStates[0].StabilityObservations = s.EvidenceStates[0].StabilityObservations[:1]
		}, wantBlocker: "EVIDENCE_STABILITY_INSUFFICIENT:evidence-a"},
		{name: "mechanic coverage", mutate: func(_ *Concept, _ *ConceptState) {}, attempts: map[string]int{"single_choice": 1}, wantBlocker: "MECHANIC_COVERAGE_INSUFFICIENT:single_choice"},
		{name: "transfer", mutate: func(_ *Concept, _ *ConceptState) {}, attempts: map[string]int{"single_choice": 2}, transfer: false, wantBlocker: "TRANSFER_NOT_SATISFIED"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			concept := testConcept()
			concept.Definition.RequiredEvidence[0].RequiredLevel = 2
			concept.Definition.RequiredEvidence[0].RequiredStabilityChecks = 2
			concept.Definition.RequiredMechanics = []string{"single_choice"}
			concept.Definition.MechanicCoverage = []MechanicCoverageRequirement{{MechanicID: "single_choice", MinValidAttempts: 2}}
			concept.Definition.TransferRequired = true
			state := closureReadyState(concept)
			tt.mutate(&concept, &state)
			evaluation, err := EvaluateConceptClosure(concept, state, tt.attempts, tt.transfer)
			if err != nil {
				t.Fatal(err)
			}
			if evaluation.Closed || !containsBlocker(evaluation.Blockers, tt.wantBlocker) {
				t.Fatalf("expected blocker %q, got %+v", tt.wantBlocker, evaluation)
			}
		})
	}
}

func containsBlocker(blockers []string, wanted string) bool {
	for _, blocker := range blockers {
		if blocker == wanted {
			return true
		}
	}
	return false
}

func TestValidateConceptMatchesContractLevelAndMechanicRules(t *testing.T) {
	concept := testConcept()
	concept.Definition.Evidence[0].Levels = concept.Definition.Evidence[0].Levels[:4]
	if _, err := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z"); err == nil {
		t.Fatal("expected missing level definition to be rejected")
	}

	concept = testConcept()
	concept.Definition.RequiredMechanics = []string{"unsupported"}
	if _, err := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z"); err == nil {
		t.Fatal("expected required mechanic outside suitable_mechanics to be rejected")
	}

	concept = testConcept()
	concept.Definition.MechanicCoverage = []MechanicCoverageRequirement{{MechanicID: "unsupported", MinValidAttempts: 1}}
	if _, err := CreateInitialConceptState(concept, "2026-01-01T00:00:00Z"); err == nil {
		t.Fatal("expected coverage mechanic outside suitable_mechanics to be rejected")
	}
}

func TestCreateInitialMechanicStatesCreatesSuitableMechanics(t *testing.T) {
	concept := testConcept()
	concept.Definition.SuitableMechanics = []string{"single_choice", "free_text"}
	states, err := CreateInitialMechanicStates(concept, "2026-11-20T10:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 2 {
		t.Fatalf("expected 2 mechanic states, got %d", len(states))
	}
	for i, mechanicID := range []string{"single_choice", "free_text"} {
		if states[i].ConceptID != concept.ID || states[i].MechanicID != mechanicID || states[i].Status != CoverageUncovered || states[i].ValidAttempts != 0 {
			t.Fatalf("unexpected initial mechanic state: %+v", states[i])
		}
	}
}

func TestRecordMechanicAttemptTracksOnlyValidAttempts(t *testing.T) {
	initial := ConceptMechanicState{ConceptID: "concept-a", MechanicID: "single_choice", Status: CoverageUncovered, UpdatedAt: "2026-11-20T10:00:00Z"}
	invalid, err := RecordMechanicAttempt(initial, false, 2, "2026-11-20T10:01:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(invalid, initial) {
		t.Fatalf("invalid attempt must be a no-op: got %+v want %+v", invalid, initial)
	}
	developing, err := RecordMechanicAttempt(initial, true, 2, "2026-11-20T10:02:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if developing.ValidAttempts != 1 || developing.Status != CoverageDeveloping {
		t.Fatalf("expected developing state after first valid attempt: %+v", developing)
	}
	covered, err := RecordMechanicAttempt(developing, true, 2, "2026-11-20T10:03:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if covered.ValidAttempts != 2 || covered.Status != CoverageCovered {
		t.Fatalf("expected covered state after second valid attempt: %+v", covered)
	}
}

func TestRecordMechanicAttemptValidatesInput(t *testing.T) {
	state := ConceptMechanicState{ConceptID: "concept-a", MechanicID: "single_choice", Status: CoverageUncovered}
	if _, err := RecordMechanicAttempt(state, true, -1, "2026-11-20T10:00:00Z"); err == nil {
		t.Fatal("expected negative threshold to be rejected")
	}
	if _, err := RecordMechanicAttempt(state, true, 1, "not-a-date"); err == nil {
		t.Fatal("expected invalid timestamp to be rejected")
	}
}

func TestCalculateProgressionTargetMatchesTypeScriptContract(t *testing.T) {
	tests := []struct {
		name   string
		level  int
		mode   ProgressionMode
		stable bool
		want   ProgressionDecision
	}{
		{"reinforce", 2, ProgressionReinforce, false, ProgressionDecision{Mode: ProgressionReinforce, CurrentLevel: 2, TargetLevel: 2, Allowed: true}},
		{"advance", 2, ProgressionAdvance, false, ProgressionDecision{Mode: ProgressionAdvance, CurrentLevel: 2, TargetLevel: 3, Allowed: true}},
		{"challenge blocked", 2, ProgressionChallenge, false, ProgressionDecision{Mode: ProgressionChallenge, CurrentLevel: 2, TargetLevel: 4, Allowed: false, Reason: "CHALLENGE_REQUIRES_STABILITY"}},
		{"challenge stable", 2, ProgressionChallenge, true, ProgressionDecision{Mode: ProgressionChallenge, CurrentLevel: 2, TargetLevel: 4, Allowed: true}},
		{"advance capped", 5, ProgressionAdvance, true, ProgressionDecision{Mode: ProgressionAdvance, CurrentLevel: 5, TargetLevel: 5, Allowed: true}},
		{"challenge capped", 4, ProgressionChallenge, true, ProgressionDecision{Mode: ProgressionChallenge, CurrentLevel: 4, TargetLevel: 5, Allowed: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CalculateProgressionTarget(tt.level, tt.mode, tt.stable)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v want %+v", got, tt.want)
			}
		})
	}
	if _, err := CalculateProgressionTarget(6, ProgressionAdvance, true); err == nil {
		t.Fatal("expected out-of-range level to be rejected")
	}
	if _, err := CalculateProgressionTarget(1, "UNKNOWN", true); err == nil {
		t.Fatal("expected unknown progression mode to be rejected")
	}
}

func TestRebuildConceptStateFromHistoryReplaysInSequenceAndReopen(t *testing.T) {
	concept := testConcept()
	at := func(minute string) string { return "2026-11-19T10:" + minute + ":00Z" }
	makeRecord := func(sequence int64, id, evidence, variant string, success bool, minute string) HistoryRecord {
		level := 0
		if success {
			level = 1
		}
		observation := EvidenceObservation{
			ID: "observation:" + id, ConceptID: concept.ID, EvidenceID: evidence,
			VariantID: variant, AttemptID: "attempt:" + id, TargetLevel: 1,
			ObservedLevel: level, Success: success, CreatedAt: at(minute),
		}
		payload, err := json.Marshal(map[string]any{"observation": observation})
		if err != nil {
			t.Fatal(err)
		}
		return HistoryRecord{Sequence: sequence, EventID: "event:" + id,
			EventType: HistoryEvidenceObservationRecorded, OccurredAt: at(minute),
			ConceptID: concept.ID, EvidenceID: evidence, Payload: payload}
	}

	records := []HistoryRecord{
		makeRecord(1, "a1", "evidence-a", "variant-a1", false, "00"),
		makeRecord(2, "a2", "evidence-a", "variant-a2", true, "01"),
		makeRecord(3, "a3", "evidence-a", "variant-a3", true, "02"),
		makeRecord(4, "b1", "evidence-b", "variant-b1", true, "03"),
		{Sequence: 5, EventID: "event:reopen", EventType: HistoryEvidenceReopened,
			OccurredAt: at("04"), ConceptID: concept.ID, EvidenceID: "evidence-a", Payload: json.RawMessage(`{"reason":"review"}`)},
		makeRecord(6, "a4", "evidence-a", "variant-a4", true, "05"),
	}

	state, err := RebuildConceptStateFromHistory(concept, records, "2026-11-19T11:00:00Z", 2)
	if err != nil {
		t.Fatal(err)
	}
	evidenceA := state.EvidenceStates[0]
	evidenceB := state.EvidenceStates[1]
	if evidenceA.Status != "unverified" || evidenceA.Level != 0 || len(evidenceA.Observations) != 1 || len(evidenceA.ArchivedObservations) != 3 {
		t.Fatalf("unexpected reopened Evidence A state: %+v", evidenceA)
	}
	if evidenceB.Status != "verified" || evidenceB.Level != 1 {
		t.Fatalf("unexpected Evidence B state: %+v", evidenceB)
	}
	if state.Level != 0 || state.ClosureStatus != "reopened" {
		t.Fatalf("unexpected Concept state: %+v", state)
	}
}

func TestRebuildConceptStateFromHistoryIsDeterministicAndIgnoresOtherEvents(t *testing.T) {
	concept := testConcept()
	observation := obs("one", "evidence-a", "variant-a", "2026-11-19T10:00:00Z", 1, true)
	payload, err := json.Marshal(map[string]any{"observation": observation})
	if err != nil {
		t.Fatal(err)
	}
	records := []HistoryRecord{
		{Sequence: 1, EventID: "selection", EventType: "evidence_selected", OccurredAt: "2026-11-19T09:59:00Z", Payload: json.RawMessage(`{}`)},
		{Sequence: 2, EventID: "observation-event", EventType: HistoryEvidenceObservationRecorded,
			OccurredAt: observation.CreatedAt, ConceptID: concept.ID, EvidenceID: observation.EvidenceID, Payload: payload},
	}
	first, err := RebuildConceptStateFromHistory(concept, records, "2026-11-19T11:00:00Z", 2)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RebuildConceptStateFromHistory(concept, records, "2026-11-19T11:00:00Z", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replay is not deterministic:\nfirst=%+v\nsecond=%+v", first, second)
	}
	if got := len(second.EvidenceStates[0].Observations); got != 1 {
		t.Fatalf("replay duplicated observation: got %d active observations", got)
	}
}

func TestRebuildConceptStateFromHistoryRejectsInvalidJournal(t *testing.T) {
	concept := testConcept()
	observation := obs("one", "evidence-a", "variant-a", "2026-11-19T10:00:00Z", 1, true)
	payload, err := json.Marshal(map[string]any{"observation": observation})
	if err != nil {
		t.Fatal(err)
	}
	base := HistoryRecord{Sequence: 1, EventID: "event-1", EventType: HistoryEvidenceObservationRecorded,
		OccurredAt: observation.CreatedAt, ConceptID: concept.ID, EvidenceID: observation.EvidenceID, Payload: payload}
	tests := []struct {
		name    string
		records []HistoryRecord
	}{
		{name: "non-increasing sequence", records: []HistoryRecord{base, {Sequence: 1, EventID: "event-2", EventType: "evidence_selected", OccurredAt: observation.CreatedAt}}},
		{name: "duplicate event id", records: []HistoryRecord{base, {Sequence: 2, EventID: base.EventID, EventType: HistoryEvidenceObservationRecorded, OccurredAt: observation.CreatedAt, ConceptID: concept.ID, EvidenceID: observation.EvidenceID, Payload: payload}}},
		{name: "duplicate observation id", records: []HistoryRecord{base, {Sequence: 2, EventID: "event-2", EventType: HistoryEvidenceObservationRecorded, OccurredAt: observation.CreatedAt, ConceptID: concept.ID, EvidenceID: observation.EvidenceID, Payload: payload}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := RebuildConceptStateFromHistory(concept, tt.records, "2026-11-19T11:00:00Z", 2); err == nil {
				t.Fatal("expected invalid History to be rejected")
			}
		})
	}
}
