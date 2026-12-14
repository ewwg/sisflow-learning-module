package governance

import "testing"

func TestGraphSelectionValidate(t *testing.T) {
	valid := GraphSelection{
		Organization: GraphReference{GraphID: "sisflow-organization", Version: 3},
		Policy:       GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 3},
		Workflow:     GraphReference{GraphID: "management-assignment-lifecycle", Version: 3},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid graph selection rejected: %v", err)
	}
	invalid := valid
	invalid.Policy.Version = 0
	if err := invalid.Validate(); err == nil {
		t.Fatal("expected zero policy version to be rejected")
	}
}
