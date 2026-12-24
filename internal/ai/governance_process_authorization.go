package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/iac"
	"github.com/sisflow/learning-module/internal/policy"
)

const (
	governanceAccessPolicyID  = "sisflow-governance-access"
	governanceAccessRuleSetID = "sisflow-governance-access.default"
)

type governanceProcessReadAuthorizer struct {
	service *policy.AuthorizationService
}

var governanceProcessAuthorizationSequence atomic.Uint64

func newGovernanceProcessReadAuthorizer(db *sql.DB) (*governanceProcessReadAuthorizer, error) {
	if db == nil {
		return nil, errors.New("Governance process authorization database is unavailable")
	}
	service := &policy.AuthorizationService{
		DB:               db,
		SubjectResolver:  governanceProcessSubjectResolver{db: db},
		ResourceResolver: governanceProcessResourceResolver{db: db},
		RuleSetResolver:  governanceProcessRuleSetResolver{db: db},
	}
	if err := iac.RegisterGovernanceProcessAccessFactProvider(service, db); err != nil {
		return nil, fmt.Errorf("register Governance process access fact provider: %w", err)
	}
	return &governanceProcessReadAuthorizer{service: service}, nil
}

func (a *governanceProcessReadAuthorizer) Authorize(ctx context.Context, actor string, process governance.Process, operation string) (policy.AuthorizationDecision, error) {
	if a == nil || a.service == nil {
		return policy.AuthorizationDecision{}, errors.New("Governance process AuthorizationService is unavailable")
	}
	actor = strings.TrimSpace(actor)
	if actor == "" || strings.TrimSpace(process.ID) == "" {
		return policy.AuthorizationDecision{}, errors.New("trusted Governance actor and process identity are required")
	}
	if operation != "process.read" && operation != "process.events.read" {
		return policy.AuthorizationDecision{}, fmt.Errorf("unsupported Governance process read operation %q", operation)
	}
	requestID := fmt.Sprintf("governance-process-read:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
	result, err := a.service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: "governance_participant", ID: actor, Caller: "governance.process_read", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: "governance.action", Operation: operation, Scope: "governance",
		SubjectRef: actor + "|" + process.ID, ResourceRef: process.ID,
	})
	if err != nil {
		return policy.AuthorizationDecision{}, fmt.Errorf("Governance process authorization failed closed: %w", err)
	}
	return result.Decision, nil
}

type governanceProcessSubjectResolver struct{ db *sql.DB }

func (r governanceProcessSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, ref string) (policy.AuthorizationSubject, error) {
	if r.db == nil || principal.Kind != "governance_participant" {
		return policy.AuthorizationSubject{}, errors.New("invalid Governance participant resolver context")
	}
	parts := strings.SplitN(ref, "|", 2)
	if len(parts) != 2 || parts[0] != principal.ID || strings.TrimSpace(parts[1]) == "" {
		return policy.AuthorizationSubject{}, errors.New("Governance subject reference must bind the authenticated participant to a process")
	}
	store := governance.NewGraphStore(r.db)
	process, err := store.GetProcess(ctx, parts[1])
	if err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("resolve Governance process for subject: %w", err)
	}
	if process.OrganizationGraphID == "" || process.OrganizationVersion < 1 {
		return policy.AuthorizationSubject{}, errors.New("Governance process has no pinned Organization Graph")
	}
	orgDoc, status, err := store.Get(ctx, governance.GraphOrganization, process.OrganizationGraphID, process.OrganizationVersion)
	if err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("load process-pinned Organization Graph: %w", err)
	}
	if status != "published" {
		return policy.AuthorizationSubject{}, errors.New("process-pinned Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("decode process-pinned Organization Graph: %w", err)
	}
	resource := "workflow." + process.GraphID
	resolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, resource)
	if err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("resolve participant from process-pinned Organization Graph: %w", err)
	}
	participantKind := ""
	for _, participant := range org.Participants {
		if participant.ID == principal.ID {
			participantKind = participant.Kind
			break
		}
	}
	if participantKind == "" {
		return policy.AuthorizationSubject{}, errors.New("resolved Governance participant has no kind")
	}
	attributes := map[string]any{"subject.role.any": true}
	attributes["subject.governance.process_id"] = process.ID
	for _, roleID := range resolved.Roles {
		attributes["subject.role."+roleID] = true
	}
	return policy.AuthorizationSubject{Kind: participantKind, ID: principal.ID, Attributes: attributes}, nil
}

func validateGovernanceProcessSubjectBinding(subject policy.AuthorizationSubject, processID string) error {
	if strings.TrimSpace(subject.ID) == "" {
		return errors.New("Governance subject identity is required")
	}
	boundProcessID, ok := subject.Attributes["subject.governance.process_id"].(string)
	if !ok || strings.TrimSpace(boundProcessID) == "" {
		return errors.New("Governance subject is not bound to a resolved process")
	}
	if strings.TrimSpace(boundProcessID) != strings.TrimSpace(processID) {
		return fmt.Errorf("Governance subject process %q does not match resource process %q", boundProcessID, processID)
	}
	return nil
}

type governanceProcessResourceResolver struct{ db *sql.DB }

func (r governanceProcessResourceResolver) ResolveAuthorizationResource(ctx context.Context, _ policy.AuthorizationPrincipal, subject policy.AuthorizationSubject, ref string) (policy.AuthorizationResource, error) {
	if r.db == nil || strings.TrimSpace(ref) == "" {
		return policy.AuthorizationResource{}, errors.New("Governance process resource reference is required")
	}
	if err := validateGovernanceProcessSubjectBinding(subject, ref); err != nil {
		return policy.AuthorizationResource{}, err
	}
	process, err := governance.NewGraphStore(r.db).GetProcess(ctx, ref)
	if err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("resolve Governance process resource: %w", err)
	}
	if process.GraphType != governance.GraphWorkflow || process.PolicyGraphID == "" || process.PolicyVersion < 1 || process.OrganizationGraphID == "" || process.OrganizationVersion < 1 {
		return policy.AuthorizationResource{}, errors.New("Governance process has incomplete pinned authority context")
	}
	store := governance.NewGraphStore(r.db)
	_, policyStatus, err := store.Get(ctx, governance.GraphPolicy, process.PolicyGraphID, process.PolicyVersion)
	if err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("load process-pinned Governance Policy Graph: %w", err)
	}
	if policyStatus != "published" {
		return policy.AuthorizationResource{}, errors.New("process-pinned Governance Policy Graph is not published")
	}
	return policy.AuthorizationResource{Type: "workflow", ID: process.ID, Attributes: map[string]any{
		"resource.matches.workflow.*":         true,
		"resource.created_by":                 process.CreatedBy,
		"resource.process.graph_id":           process.GraphID,
		"resource.policy_graph.id":            process.PolicyGraphID,
		"resource.policy_graph.version":       process.PolicyVersion,
		"resource.organization_graph.id":      process.OrganizationGraphID,
		"resource.organization_graph.version": process.OrganizationVersion,
	}}, nil
}

type governanceProcessRuleSetResolver struct{ db *sql.DB }

func (r governanceProcessRuleSetResolver) ResolveAuthorizationRuleSet(ctx context.Context, request policy.AuthorizationRuleSetContext) (policy.AuthorizationRuleSetPin, error) {
	if r.db == nil {
		return policy.AuthorizationRuleSetPin{}, errors.New("Governance Policy Registry database is unavailable")
	}
	graphID, _ := request.Resource.Attributes["resource.policy_graph.id"].(string)
	graphVersion, ok := request.Resource.Attributes["resource.policy_graph.version"].(int)
	if graphID == "" || !ok || graphVersion < 1 {
		return policy.AuthorizationRuleSetPin{}, errors.New("process-pinned Governance Policy Graph identity is unavailable")
	}
	var pin policy.AuthorizationRuleSetPin
	err := r.db.QueryRowContext(ctx, `
		SELECT p.rule_set_id, p.rule_set_version
		FROM public.governance_policy_registry_pins p
		JOIN public.policy_registry_rule_sets rs
		  ON rs.rule_set_id=p.rule_set_id AND rs.version=p.rule_set_version
		JOIN public.policy_registry_documents d
		  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version AND d.status='published'
		WHERE p.graph_type='policy'
		  AND p.policy_graph_id=$1 AND p.policy_graph_version=$2
		  AND rs.policy_id=$3 AND rs.decision_type_id=$4 AND rs.scope=$5`,
		graphID, graphVersion, governanceAccessPolicyID, request.DecisionTypeID, request.Scope,
	).Scan(&pin.RuleSetID, &pin.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("no published Governance Rule Set pin for %s@%d, decision %s, scope %s", graphID, graphVersion, request.DecisionTypeID, request.Scope)
	}
	if err != nil {
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("resolve immutable Governance Rule Set pin: %w", err)
	}
	if pin.RuleSetID != governanceAccessRuleSetID {
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("unexpected Governance Rule Set %q", pin.RuleSetID)
	}
	return pin, nil
}
