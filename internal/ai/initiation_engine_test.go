package ai

import "testing"

func TestInitiationEngineCreatesConservativeSupportProposal(t *testing.T) {
	role := NewRoleEngine().Resolve("trainer", "")
	accuracy := 40.0
	analysis := &BehaviorAnalysis{EvidenceRecords: 8, AnswersEvaluated: 5, Incorrect: 3, Correct: 2, Accuracy: &accuracy}
	got := NewInitiationEngine().Evaluate(role, analysis)
	if len(got) != 1 || got[0].TriggerCode != "repeated_learning_errors" || got[0].Role != RoleTrainer {
		t.Fatalf("unexpected candidates: %+v", got)
	}
}

func TestInitiationEngineDoesNotTriggerOnInsufficientOrWeakEvidence(t *testing.T) {
	role := NewRoleEngine().Resolve("curator", "")
	accuracy := 50.0
	cases := []*BehaviorAnalysis{
		{AnswersEvaluated: 2, Incorrect: 2, Accuracy: &accuracy},
		{AnswersEvaluated: 5, Incorrect: 2, Accuracy: &accuracy},
		{AnswersEvaluated: 6, Incorrect: 3, Accuracy: &accuracy},
		nil,
	}
	for _, analysis := range cases {
		if got := NewInitiationEngine().Evaluate(role, analysis); len(got) != 0 {
			t.Fatalf("unexpected candidate for %+v: %+v", analysis, got)
		}
	}
}
