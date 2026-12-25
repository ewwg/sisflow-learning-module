package governance

import "context"

// GovernanceRegistryAuthorizationRequest contains only server-resolved values
// assembled by Governance domain code. It is never populated from model output.
type GovernanceRegistryAuthorizationRequest struct {
	ActorID   string
	Process   Process
	Operation string
	Resource  string
	TargetID  string
}

// GovernanceRegistryAuthorizationDecision is a dependency-neutral projection
// of the universal AuthorizationService decision.
type GovernanceRegistryAuthorizationDecision struct {
	Outcome        string
	RuleSetID      string
	RuleSetVersion int
	Rationale      string
}

// GovernanceRegistryAuthorizer is implemented by the AI/application layer so
// the Governance domain package does not depend on internal/policy.
type GovernanceRegistryAuthorizer interface {
	AuthorizeGovernanceOperation(context.Context, GovernanceRegistryAuthorizationRequest) (GovernanceRegistryAuthorizationDecision, error)
}
