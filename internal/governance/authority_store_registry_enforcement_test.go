package governance

import "testing"

func TestGovernanceRegistryEnforcementErrorFailsClosed(t *testing.T) {
	tests := []struct {
		name     string
		decision GovernanceRegistryAuthorizationDecision
		wantErr  bool
	}{
		{name: "allowed", decision: GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationAllowed}},
		{name: "denied", decision: GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationNotAllowed, Rationale: "rule denied"}, wantErr: true},
		{name: "indeterminate", decision: GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationIndeterminate, Rationale: "missing fact"}, wantErr: true},
		{name: "invalid outcome", decision: GovernanceRegistryAuthorizationDecision{Outcome: "unknown"}, wantErr: true},
		{name: "empty outcome", decision: GovernanceRegistryAuthorizationDecision{}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := governanceRegistryEnforcementError(tc.decision, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestGovernanceRegistryEnforcementEvaluationErrorFailsClosed(t *testing.T) {
	if err := governanceRegistryEnforcementError(GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationAllowed}, errTestRegistryUnavailable{}); err == nil {
		t.Fatal("Registry evaluation error unexpectedly allowed operation")
	}
}

type errTestRegistryUnavailable struct{}

func (errTestRegistryUnavailable) Error() string { return "Registry unavailable" }
