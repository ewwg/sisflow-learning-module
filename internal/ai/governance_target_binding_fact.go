package ai

import (
	"context"
	"fmt"

	"github.com/sisflow/learning-module/internal/policy"
)

// governanceTargetBindingFactProvider promotes the target binding computed by
// the server-side Governance resource resolver into the typed Fact Registry.
// It never reads request attributes or model/user supplied claims.
type governanceTargetBindingFactProvider struct{}

func (governanceTargetBindingFactProvider) Name() string {
	return "governance-target-binding-resolver"
}

func (governanceTargetBindingFactProvider) FactKeys() []string {
	return []string{"resource.target.is_subject"}
}

func (governanceTargetBindingFactProvider) LoadAuthorizationFacts(_ context.Context, request policy.AuthorizationFactContext) (map[string]any, string, error) {
	switch request.Operation {
	case "assignment.read", "assignment.schedule.create", "governance.interactions.read":
		// Missing resolver output is explicitly false. The relevant Registry
		// rule therefore cannot match unless a server resolver supplied true.
		sameSubject, ok := request.Resource.Attributes["resource.target.is_subject"].(bool)
		if !ok {
			sameSubject = false
		}
		source := fmt.Sprintf("governance-target-binding:%s:%s:%s", request.Operation, request.Subject.ID, request.Resource.ID)
		return map[string]any{"resource.target.is_subject": sameSubject}, source, nil
	default:
		// Do not manufacture a fact for operations whose resource has no target.
		return map[string]any{}, "", nil
	}
}

func registerGovernanceTargetBindingFactProvider(service *policy.AuthorizationService) error {
	if service == nil {
		return fmt.Errorf("authorization service is required")
	}
	for _, existing := range service.FactProviders {
		if existing != nil && existing.Name() == (governanceTargetBindingFactProvider{}).Name() {
			return fmt.Errorf("Governance target-binding fact provider is already registered")
		}
	}
	service.FactProviders = append(service.FactProviders, governanceTargetBindingFactProvider{})
	return nil
}
