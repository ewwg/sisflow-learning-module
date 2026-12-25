package governance

import (
	"fmt"
	"testing"
)

func TestGovernanceParityStatus(t *testing.T) {
	tests := []struct {
		name, legacy, registry string
		err                    bool
		want                   string
	}{
		{"allowed match", GovernanceAuthorizationAllowed, GovernanceAuthorizationAllowed, false, GovernanceParityMatch},
		{"deny match", GovernanceAuthorizationNotAllowed, GovernanceAuthorizationNotAllowed, false, GovernanceParityMatch},
		{"indeterminate match", GovernanceAuthorizationIndeterminate, GovernanceAuthorizationIndeterminate, false, GovernanceParityMatch},
		{"legacy allow registry deny", GovernanceAuthorizationAllowed, GovernanceAuthorizationNotAllowed, false, GovernanceParityMismatch},
		{"legacy deny registry allow", GovernanceAuthorizationNotAllowed, GovernanceAuthorizationAllowed, false, GovernanceParityMismatch},
		{"registry indeterminate vs allow", GovernanceAuthorizationAllowed, GovernanceAuthorizationIndeterminate, false, GovernanceParityMismatch},
		{"registry error", GovernanceAuthorizationAllowed, "", true, GovernanceParityEvaluationError},
		{"not comparable", GovernanceAuthorizationNotComparable, "", false, GovernanceParityNotComparable},
		{"invalid registry outcome", GovernanceAuthorizationAllowed, "", false, GovernanceParityEvaluationError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var err error
			if tt.err {
				err = fmt.Errorf("registry failed")
			}
			if got := governanceParityStatus(tt.legacy, tt.registry, err); got != tt.want {
				t.Fatalf("status=%q want %q", got, tt.want)
			}
		})
	}
}

func TestGovernanceLegacyOutcomeAfterIAC(t *testing.T) {
	tests := []struct {
		name                  string
		decision              IACAccessDecision
		err                   error
		wantOutcome, wantGate string
	}{
		{name: "allowed", decision: IACAccessDecision{Allowed: true, Effect: "allow"}, wantOutcome: GovernanceAuthorizationAllowed, wantGate: "policy_engine_and_iac"},
		{name: "denied", decision: IACAccessDecision{Allowed: false, Effect: "deny", Reason: "explicit deny"}, err: fmt.Errorf("IAC denied"), wantOutcome: GovernanceAuthorizationNotAllowed, wantGate: "policy_engine_and_iac"},
		{name: "evaluation error", err: fmt.Errorf("database unavailable"), wantOutcome: GovernanceAuthorizationIndeterminate, wantGate: "iac_evaluation_error"},
		{name: "not configured", decision: IACAccessDecision{Allowed: true, Effect: "not_configured", Reason: "not wired"}, wantOutcome: GovernanceAuthorizationIndeterminate, wantGate: "iac_not_configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotOutcome, gotGate, _ := governanceLegacyOutcomeAfterIAC(tt.decision, tt.err)
			if gotOutcome != tt.wantOutcome || gotGate != tt.wantGate {
				t.Fatalf("got (%q,%q), want (%q,%q)", gotOutcome, gotGate, tt.wantOutcome, tt.wantGate)
			}
		})
	}
}
