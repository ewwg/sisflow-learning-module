package ai

import (
	"context"
	"fmt"
	"strings"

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
	case "assignment.create", "assignment.read", "assignment.schedule.create", "governance.interactions.read":
		// Resource.ID can identify a process rather than its target. TargetID
		// is populated separately by the trusted resource resolver.
		targetID := strings.TrimSpace(request.Resource.TargetID)
		subjectID := strings.TrimSpace(request.Subject.ID)
		if targetID == "" || subjectID == "" {
			return nil, "", fmt.Errorf("Governance target binding requires resolved subject and target identities")
		}
		sameSubject := targetID == subjectID
		// The resource resolver may already have supplied this server-computed
		// fact in Resource.Attributes. Validate it against the resolved IDs and
		// do not emit a duplicate fact from this provider.
		if existing, ok := request.Resource.Attributes["resource.target.is_subject"]; ok {
			value, isBool := existing.(bool)
			if !isBool {
				return nil, "", fmt.Errorf("resolved resource.target.is_subject attribute is not boolean")
			}
			if value != sameSubject {
				return nil, "", fmt.Errorf("resolved resource.target.is_subject attribute conflicts with server-resolved subject/target binding")
			}
			return map[string]any{}, "", nil
		}
		source := fmt.Sprintf("governance-target-binding:%s:%s:%s", request.Operation, subjectID, targetID)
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
