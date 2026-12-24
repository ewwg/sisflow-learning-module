package iac

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/internal/policy"
)

// GovernanceProcessAccessFactProvider resolves process-level read eligibility
// from persisted assignment/process records. It never trusts caller-supplied
// attributes for assignment, initiator, or process ownership.
type GovernanceProcessAccessFactProvider struct{ DB *sql.DB }

func (p GovernanceProcessAccessFactProvider) Name() string {
	return "governance-process-access-fact-provider"
}

func (p GovernanceProcessAccessFactProvider) FactKeys() []string {
	return []string{"resource.process.access"}
}

func (p GovernanceProcessAccessFactProvider) LoadAuthorizationFacts(ctx context.Context, request policy.AuthorizationFactContext) (map[string]any, string, error) {
	if p.DB == nil {
		return nil, "", fmt.Errorf("Governance process access fact provider database is unavailable")
	}
	if request.Operation != "process.read" && request.Operation != "process.events.read" {
		return map[string]any{}, "", nil
	}
	processID := strings.TrimSpace(request.Resource.ID)
	actorID := strings.TrimSpace(request.Subject.ID)
	if processID == "" || actorID == "" || request.Resource.Type != "workflow" {
		return nil, "", fmt.Errorf("process access fact requires a resolved workflow resource and subject")
	}
	var assigned, initiated, localInitiated, processInitiator bool
	err := p.DB.QueryRowContext(ctx, `
		SELECT
		  EXISTS (SELECT 1 FROM public.governance_assignments
		          WHERE process_id=$1::uuid AND assigned_to=$2
		            AND status IN ('assigned','accepted')),
		  EXISTS (SELECT 1 FROM public.governance_assignments
		          WHERE process_id=$1::uuid AND created_by=$2),
		  EXISTS (SELECT 1 FROM public.governance_assignments
		          WHERE process_id=$1::uuid AND created_by='local-user'),
		  EXISTS (SELECT 1 FROM public.governance_process_instances
		          WHERE id=$1::uuid AND created_by=$2)
	`, processID, actorID).Scan(&assigned, &initiated, &localInitiated, &processInitiator)
	if err != nil {
		return nil, "", fmt.Errorf("resolve Governance process access fact: %w", err)
	}
	owner := request.Subject.Attributes["subject.role.owner"] == true
	allowed := assigned || initiated || (owner && localInitiated) || (owner && processInitiator)
	return map[string]any{"resource.process.access": allowed}, "governance-process:" + processID, nil
}

// RegisterGovernanceProcessAccessFactProvider attaches the authoritative
// provider to a generic AuthorizationService. Callers must also use server-side
// subject/resource/ruleset resolvers; this helper does not create those.
func RegisterGovernanceProcessAccessFactProvider(service *policy.AuthorizationService, db *sql.DB) error {
	if service == nil || db == nil {
		return fmt.Errorf("authorization service and database are required")
	}
	for _, provider := range service.FactProviders {
		if provider != nil && provider.Name() == (GovernanceProcessAccessFactProvider{}).Name() {
			return fmt.Errorf("Governance process access fact provider is already registered")
		}
	}
	service.FactProviders = append(service.FactProviders, GovernanceProcessAccessFactProvider{DB: db})
	return nil
}
