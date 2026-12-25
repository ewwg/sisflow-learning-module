package governance

import "context"

// GovernanceRegistryAuthorizationRequest contains only server-resolved values
// assembled by Governance domain code. It is never populated from model output.
type GovernanceRegistryAuthorizationRequest struct {
	ActorID       string
	Process       Process
	Operation     string
	Resource      string
	TargetID      string
	LegacyOutcome string
	LegacyGate    string
	LegacyReason  string
	RequestID     string
	Attributes    map[string]any
}

// GovernanceRegistryAuthorizationDecision is a dependency-neutral projection
// of the universal AuthorizationService decision.
type GovernanceRegistryAuthorizationDecision struct {
	RequestID      string
	Outcome        string
	PolicyID       string
	PolicyVersion  int
	RuleSetID      string
	RuleSetVersion int
	AuditID        int64
	MatchedRuleIDs []string
	MissingContext []string
	Rationale      string
}

// GovernanceRegistryAuthorizer is implemented by the AI/application layer so
// the Governance domain package does not depend on internal/policy.
type GovernanceRegistryAuthorizer interface {
	AuthorizeGovernanceOperation(context.Context, GovernanceRegistryAuthorizationRequest) (GovernanceRegistryAuthorizationDecision, error)
}

const (
	GovernanceAuthorizationAllowed       = "allowed"
	GovernanceAuthorizationNotAllowed    = "not_allowed"
	GovernanceAuthorizationIndeterminate = "indeterminate"
	GovernanceAuthorizationNotComparable = "not_comparable"
)

const (
	GovernanceParityMatch           = "match"
	GovernanceParityMismatch        = "mismatch"
	GovernanceParityEvaluationError = "evaluation_error"
	GovernanceParityNotComparable   = "not_comparable"
)

// governanceLegacyOutcomeAfterIAC projects the complete legacy PolicyEngine +
// IAC chain after PolicyEngine has already allowed the operation. It is an
// observation only and does not decide whether the caller may proceed.
func governanceLegacyOutcomeAfterIAC(decision IACAccessDecision, err error) (outcome, gate, reason string) {
	if err != nil {
		if decision.Effect == "" {
			return GovernanceAuthorizationIndeterminate, "iac_evaluation_error", err.Error()
		}
		return GovernanceAuthorizationNotAllowed, "policy_engine_and_iac", err.Error()
	}
	if decision.Effect == "not_configured" {
		return GovernanceAuthorizationIndeterminate, "iac_not_configured", decision.Reason
	}
	return GovernanceAuthorizationAllowed, "policy_engine_and_iac", decision.Reason
}

func governanceParityStatus(legacyOutcome, registryOutcome string, registryErr error) string {
	if legacyOutcome == GovernanceAuthorizationNotComparable {
		return GovernanceParityNotComparable
	}
	if registryErr != nil {
		return GovernanceParityEvaluationError
	}
	if legacyOutcome == "" || (legacyOutcome != GovernanceAuthorizationAllowed && legacyOutcome != GovernanceAuthorizationNotAllowed && legacyOutcome != GovernanceAuthorizationIndeterminate) {
		return GovernanceParityNotComparable
	}
	if registryOutcome != GovernanceAuthorizationAllowed && registryOutcome != GovernanceAuthorizationNotAllowed && registryOutcome != GovernanceAuthorizationIndeterminate {
		return GovernanceParityEvaluationError
	}
	if legacyOutcome == registryOutcome {
		return GovernanceParityMatch
	}
	return GovernanceParityMismatch
}
