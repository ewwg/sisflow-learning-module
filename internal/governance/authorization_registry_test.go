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

// TestGovernanceParityOperationCatalog prevents the parity acceptance matrix
// from silently drifting away from the server's registered Governance commands.
// Read operations are authorized by the AI/application adapter and are audited
// separately, so only command-registry operations belong in this assertion.
func TestGovernanceParityOperationCatalog(t *testing.T) {
	operations := []string{
		"workflow.start",
		"workflow.advance",
		"process.policy.reauthorize",
		"analysis.decide",
		"directive.issue",
		"assignment.create",
		"assignment.acknowledge",
		"assignment.start",
		"assignment.report_blocked",
		"assignment.request_clarification",
		"assignment.resolve_blocker",
		"assignment.resolve_clarification",
		"assignment.submit_result",
		"assignment.review_result",
		"assignment.retry_execution",
		"assignment.retry_review",
	}
	commands := DefaultCommands()
	for _, operation := range operations {
		t.Run(operation, func(t *testing.T) {
			if _, ok := commands.Lookup(operation); !ok {
				t.Fatalf("parity operation %q is not registered in the Governance command catalog", operation)
			}
		})
	}
}

func TestDefaultCommandsIncludesDedicatedDeadlineEscalation(t *testing.T) {
	if _, ok := DefaultCommands().Lookup("governance.request.deadline_escalate"); !ok {
		t.Fatal("dedicated deadline escalation operation is missing from Governance command registry")
	}
}
