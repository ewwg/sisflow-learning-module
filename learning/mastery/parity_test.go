package mastery

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

type parityFixture struct {
	Policy struct {
		Window       int `json:"window"`
		MinSuccesses int `json:"min_successes"`
	} `json:"policy"`
	Rolling []struct {
		Name        string `json:"name"`
		Levels      []int  `json:"levels"`
		TargetLevel int    `json:"target_level"`
		Sufficient  bool   `json:"sufficient"`
		ResultLevel int    `json:"result_level"`
	} `json:"rolling_cases"`
	Stability []struct {
		Name     string   `json:"name"`
		Variants []string `json:"variants"`
		Levels   []int    `json:"levels"`
		Level    int      `json:"level"`
		Window   int      `json:"window"`
		Stable   bool     `json:"stable"`
	} `json:"stability_cases"`
	ConceptLevel []struct {
		Name   string `json:"name"`
		States map[string]struct {
			Level  int    `json:"level"`
			Status string `json:"status"`
		} `json:"states"`
		Required []string `json:"required"`
		Level    int      `json:"level"`
	} `json:"concept_level_cases"`
	Coverage []struct {
		Attempts int    `json:"attempts"`
		Minimum  int    `json:"minimum"`
		Status   string `json:"status"`
	} `json:"coverage_cases"`
	Progression []struct {
		Current int    `json:"current"`
		Mode    string `json:"mode"`
		Stable  bool   `json:"stable"`
		Target  int    `json:"target"`
		Allowed bool   `json:"allowed"`
		Reason  string `json:"reason"`
	} `json:"progression_cases"`
	Lifecycle struct {
		ConceptID       string `json:"concept_id"`
		EvidenceID      string `json:"evidence_id"`
		StabilityWindow int    `json:"stability_window"`
		Observations    []struct {
			ID            string `json:"id"`
			VariantID     string `json:"variant_id"`
			Success       bool   `json:"success"`
			ObservedLevel int    `json:"observed_level"`
			Minute        int    `json:"minute"`
		} `json:"observations"`
		AfterVerification struct {
			Status             string `json:"status"`
			Level              int    `json:"level"`
			ActiveObservations int    `json:"active_observations"`
		} `json:"after_verification"`
		AfterFailures struct {
			Status             string `json:"status"`
			Level              int    `json:"level"`
			ActiveObservations int    `json:"active_observations"`
		} `json:"after_failures"`
		AfterReopen struct {
			Status                string `json:"status"`
			Level                 int    `json:"level"`
			ActiveObservations    int    `json:"active_observations"`
			ArchivedObservations  int    `json:"archived_observations"`
			StabilityObservations int    `json:"stability_observations"`
		} `json:"after_reopen"`
	} `json:"lifecycle"`
	Closure []struct {
		Name              string   `json:"name"`
		EvidenceStatus    string   `json:"evidence_status"`
		EvidenceLevel     int      `json:"evidence_level"`
		StabilityLevels   []int    `json:"stability_levels"`
		MechanicAttempts  int      `json:"mechanic_attempts"`
		TransferSatisfied bool     `json:"transfer_satisfied"`
		Closed            bool     `json:"closed"`
		Blockers          []string `json:"blockers"`
	} `json:"closure_cases"`
}

func loadParityFixture(t *testing.T) parityFixture {
	t.Helper()
	data, err := os.ReadFile("../../packages/mastery/testdata/parity.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture parityFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func TestSharedTypeScriptGoParityFixtures(t *testing.T) {
	f := loadParityFixture(t)
	policy := SufficiencyPolicy{Window: f.Policy.Window, MinSuccesses: f.Policy.MinSuccesses}
	for _, tc := range f.Rolling {
		t.Run("rolling/"+tc.Name, func(t *testing.T) {
			items := make([]EvidenceObservation, len(tc.Levels))
			for i, level := range tc.Levels {
				items[i] = EvidenceObservation{ObservedLevel: level, CreatedAt: fmtParityTime(i)}
			}
			gotSufficient, err := isEvidenceSufficient(items, policy, tc.TargetLevel)
			if err != nil {
				t.Fatal(err)
			}
			gotLevel, err := calculateEvidenceLevel(items, policy)
			if err != nil {
				t.Fatal(err)
			}
			if gotSufficient != tc.Sufficient || gotLevel != tc.ResultLevel {
				t.Fatalf("got sufficient=%v level=%d; want %v %d", gotSufficient, gotLevel, tc.Sufficient, tc.ResultLevel)
			}
		})
	}
	for _, tc := range f.Stability {
		t.Run("stability/"+tc.Name, func(t *testing.T) {
			items := make([]EvidenceObservation, len(tc.Levels))
			for i, level := range tc.Levels {
				items[i] = EvidenceObservation{VariantID: tc.Variants[i], ObservedLevel: level, CreatedAt: fmtParityTime(i)}
			}
			got, err := isEvidenceStable(items, tc.Level, tc.Window)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.Stable {
				t.Fatalf("got %v want %v", got, tc.Stable)
			}
		})
	}
	for _, tc := range f.ConceptLevel {
		t.Run("concept-level/"+tc.Name, func(t *testing.T) {
			concept := Concept{Definition: ConceptDefinition{RequiredEvidence: make([]RequiredEvidence, len(tc.Required))}}
			states := make([]EvidenceState, 0, len(tc.States))
			for id, state := range tc.States {
				states = append(states, EvidenceState{EvidenceID: id, Level: state.Level, Status: state.Status})
			}
			for i, id := range tc.Required {
				concept.Definition.RequiredEvidence[i] = RequiredEvidence{EvidenceID: id}
			}
			if got := recalculateConceptLevel(concept, states); got != tc.Level {
				t.Fatalf("got %d want %d", got, tc.Level)
			}
		})
	}
	for i, tc := range f.Coverage {
		t.Run(fmt.Sprintf("coverage/%d", i), func(t *testing.T) {
			got, err := CalculateCoverageStatus(tc.Attempts, tc.Minimum)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.Status {
				t.Fatalf("got %s want %s", got, tc.Status)
			}
		})
	}
	for i, tc := range f.Progression {
		t.Run(fmt.Sprintf("progression/%d", i), func(t *testing.T) {
			got, err := CalculateProgressionTarget(tc.Current, ProgressionMode(tc.Mode), tc.Stable)
			if err != nil {
				t.Fatal(err)
			}
			if got.TargetLevel != tc.Target || got.Allowed != tc.Allowed || got.Reason != tc.Reason {
				t.Fatalf("got %+v", got)
			}
		})
	}
	concept := testConcept()
	concept.Definition.Evidence = []EvidenceDefinition{testEvidence("recognition", 3, 2)}
	concept.Definition.RequiredEvidence = []RequiredEvidence{{EvidenceID: "recognition", RequiredLevel: 2, RequiredStabilityChecks: 2}}
	concept.Definition.SuitableMechanics = []string{"visual-flash"}
	concept.Definition.RequiredMechanics = []string{"visual-flash"}
	concept.Definition.MechanicCoverage = []MechanicCoverageRequirement{{MechanicID: "visual-flash", MinValidAttempts: 3}}
	concept.Definition.TransferRequired = true
	for _, tc := range f.Closure {
		t.Run("closure/"+tc.Name, func(t *testing.T) {
			stability := make([]EvidenceObservation, len(tc.StabilityLevels))
			for i, level := range tc.StabilityLevels {
				stability[i] = EvidenceObservation{VariantID: fmt.Sprintf("v%d", i), ObservedLevel: level, CreatedAt: fmtParityTime(i)}
			}
			state := ConceptState{ConceptID: concept.ID, EvidenceStates: []EvidenceState{{EvidenceID: "recognition", Status: tc.EvidenceStatus, Level: tc.EvidenceLevel, StabilityObservations: stability}}}
			got, err := EvaluateConceptClosure(concept, state, map[string]int{"visual-flash": tc.MechanicAttempts}, tc.TransferSatisfied)
			if err != nil {
				t.Fatal(err)
			}
			if got.Closed != tc.Closed || !reflect.DeepEqual(got.Blockers, tc.Blockers) {
				t.Fatalf("got %+v; want closed=%v blockers=%v", got, tc.Closed, tc.Blockers)
			}
		})
	}

	t.Run("lifecycle/sticky-verification-and-reopen", func(t *testing.T) {
		concept := testConcept()
		concept.ID = f.Lifecycle.ConceptID
		concept.Definition.Evidence = []EvidenceDefinition{testEvidence(f.Lifecycle.EvidenceID, f.Policy.Window, f.Policy.MinSuccesses)}
		concept.Definition.RequiredEvidence = []RequiredEvidence{{EvidenceID: f.Lifecycle.EvidenceID, RequiredLevel: 1}}
		state, err := CreateInitialConceptState(concept, fmtParityTime(0))
		if err != nil {
			t.Fatal(err)
		}
		for i, item := range f.Lifecycle.Observations {
			observation := EvidenceObservation{ID: item.ID, ConceptID: concept.ID, EvidenceID: f.Lifecycle.EvidenceID, VariantID: item.VariantID, AttemptID: "attempt-" + item.ID, TargetLevel: 1, ObservedLevel: item.ObservedLevel, Success: item.Success, CreatedAt: fmtParityTime(item.Minute)}
			state, err = ApplyConceptEvidenceObservation(concept, state, observation, f.Lifecycle.StabilityWindow)
			if err != nil {
				t.Fatal(err)
			}
			if i == 2 {
				e := state.EvidenceStates[0]
				want := f.Lifecycle.AfterVerification
				if e.Status != want.Status || e.Level != want.Level || len(e.Observations) != want.ActiveObservations {
					t.Fatalf("after verification: %+v", e)
				}
			}
		}
		e := state.EvidenceStates[0]
		want := f.Lifecycle.AfterFailures
		if e.Status != want.Status || e.Level != want.Level || len(e.Observations) != want.ActiveObservations {
			t.Fatalf("after failures: %+v", e)
		}
		state, err = ReopenConceptEvidence(concept, state, f.Lifecycle.EvidenceID, fmtParityTime(10))
		if err != nil {
			t.Fatal(err)
		}
		e = state.EvidenceStates[0]
		reopened := f.Lifecycle.AfterReopen
		if e.Status != reopened.Status || e.Level != reopened.Level || len(e.Observations) != reopened.ActiveObservations || len(e.ArchivedObservations) != reopened.ArchivedObservations || len(e.StabilityObservations) != reopened.StabilityObservations {
			t.Fatalf("after reopen: %+v", e)
		}
	})
}

func fmtParityTime(minute int) string { return fmt.Sprintf("2026-01-01T00:%02d:00Z", minute) }
