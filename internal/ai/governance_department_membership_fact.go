package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/internal/policy"
)

// governanceDepartmentMembershipFactProvider promotes department membership
// resolved from the process-pinned Organization Graph into typed Registry facts.
// Neither the caller nor model output can supply these values.
type governanceDepartmentMembershipFactProvider struct{}

func (governanceDepartmentMembershipFactProvider) Name() string {
	return "governance-department-membership-resolver"
}

func (governanceDepartmentMembershipFactProvider) FactKeys() []string {
	keys := make([]string, 0, 8)
	for _, department := range []string{"methodology", "regime_control", "profile_block", "administrative_apparatus"} {
		keys = append(keys, "subject.department."+department)
		keys = append(keys, "resource.target.department."+department)
	}
	return keys
}

func (governanceDepartmentMembershipFactProvider) LoadAuthorizationFacts(_ context.Context, request policy.AuthorizationFactContext) (map[string]any, string, error) {
	// Department membership is relevant only to the new department-scoped
	// directive and assignment operations. Do not make unrelated Governance
	// operations depend on this optional Stage 8 fact contract.
	switch request.Operation {
	case "directive.issue", "assignment.create":
	default:
		return map[string]any{}, "", nil
	}
	organizationID, okID := request.Subject.Attributes["subject.governance.organization_graph.id"].(string)
	organizationVersion, okVersion := request.Subject.Attributes["subject.governance.organization_graph.version"].(int)
	// Historical processes remain evaluated against their historical graph and
	// policy pins. The department contract is introduced with Organization v8.
	if okVersion && organizationVersion > 0 && organizationVersion < 8 {
		return map[string]any{}, "", nil
	}
	if !okID || strings.TrimSpace(organizationID) == "" || !okVersion || organizationVersion < 8 {
		return nil, "", fmt.Errorf("department membership facts require process-pinned Organization Graph v8 or later")
	}
	facts := make(map[string]any, 8)
	departments := []string{"methodology", "regime_control", "profile_block", "administrative_apparatus"}
	for _, department := range departments {
		key := "subject.department." + department
		value, ok := request.Subject.Attributes[key]
		if !ok {
			return nil, "", fmt.Errorf("server resolver did not provide department membership fact %q", key)
		}
		if _, ok := value.(bool); !ok {
			return nil, "", fmt.Errorf("department membership fact %q is not boolean", key)
		}
		// The subject resolver already supplies this trusted server-resolved
		// attribute. Do not return it again as a trusted fact: the policy
		// evaluator intentionally rejects duplicate fact keys.
	}
	if request.Operation == "assignment.create" {
		if strings.TrimSpace(request.Resource.TargetID) == "" {
			return nil, "", fmt.Errorf("department-scoped assignment requires a server-resolved target participant")
		}
		for _, department := range departments {
			key := "resource.target.department." + department
			value, ok := request.Resource.Attributes[key]
			if !ok {
				return nil, "", fmt.Errorf("server resolver did not provide department membership fact %q", key)
			}
			if _, ok := value.(bool); !ok {
				return nil, "", fmt.Errorf("department membership fact %q is not boolean", key)
			}
			// The resource resolver already supplies this trusted server-resolved
			// attribute. Do not return it again as a trusted fact.
		}
	}
	return facts, fmt.Sprintf("organization-graph:%s@%d:subject:%s:target:%s", organizationID, organizationVersion, request.Subject.ID, request.Resource.TargetID), nil
}

func registerGovernanceDepartmentMembershipFactProvider(service *policy.AuthorizationService) error {
	if service == nil {
		return fmt.Errorf("authorization service is required")
	}
	if service.DB == nil {
		return fmt.Errorf("authorization database is required to verify department fact registration")
	}
	provider := governanceDepartmentMembershipFactProvider{}
	for _, existing := range service.FactProviders {
		if existing != nil && existing.Name() == provider.Name() {
			return fmt.Errorf("Governance department-membership fact provider is already registered")
		}
	}
	// The resolver is optional until the Stage 8 fact definitions are installed.
	// This keeps existing v7 and older Governance authorization paths intact
	// before the new graph/Registry migration is applied. Without these facts,
	// v8 department rules still fail closed because they cannot match.
	rows, err := service.DB.Query(`
		SELECT fact_key
		FROM public.policy_registry_fact_definitions
		WHERE fact_key IN (
			'subject.department.methodology','subject.department.regime_control',
			'subject.department.profile_block','subject.department.administrative_apparatus',
			'resource.target.department.methodology','resource.target.department.regime_control',
			'resource.target.department.profile_block','resource.target.department.administrative_apparatus'
		) AND value_type='boolean' AND owner=$1 AND normative_status='approved' AND status='active'
	`, provider.Name())
	if err != nil {
		return fmt.Errorf("check active Governance department fact definitions: %w", err)
	}
	registered := 0
	for rows.Next() {
		registered++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read active Governance department fact definitions: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close active Governance department fact definitions: %w", err)
	}
	if registered == 0 {
		return nil
	}
	if registered != len(provider.FactKeys()) {
		return fmt.Errorf("Governance department Fact Registry is incomplete: registered %d of %d facts", registered, len(provider.FactKeys()))
	}
	service.FactProviders = append(service.FactProviders, provider)
	return nil
}
