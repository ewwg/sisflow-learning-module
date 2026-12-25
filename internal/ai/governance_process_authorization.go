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
	return a.AuthorizeOperation(ctx, actor, process, operation, "workflow."+process.GraphID, "")
}

// AuthorizeOperation evaluates one existing-process Governance operation using
// the process-pinned Policy Graph -> immutable Registry Rule Set pin. It is
// initially used in Shadow Mode; legacy Governance/IAC enforcement remains
// authoritative until parity acceptance.
func (a *governanceProcessReadAuthorizer) AuthorizeOperation(ctx context.Context, actor string, process governance.Process, operation, resource, targetID string) (policy.AuthorizationDecision, error) {
	decision, _, err := a.authorizeOperationResult(ctx, actor, process, operation, resource, targetID, "")
	return decision, err
}

func (a *governanceProcessReadAuthorizer) authorizeOperationResult(ctx context.Context, actor string, process governance.Process, operation, resource, targetID, requestID string) (policy.AuthorizationDecision, policy.AuthorizationServiceResult, error) {
	if a == nil || a.service == nil {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, errors.New("Governance AuthorizationService is unavailable")
	}
	actor = strings.TrimSpace(actor)
	if actor == "" || strings.TrimSpace(process.ID) == "" {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, errors.New("trusted Governance actor and process identity are required")
	}
	if strings.TrimSpace(operation) == "" || strings.TrimSpace(resource) == "" {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, errors.New("Governance operation and resource are required")
	}
	if strings.TrimSpace(requestID) == "" {
		requestID = fmt.Sprintf("governance:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
	}
	resourceRef, err := json.Marshal(governanceProcessResourceRef{
		ProcessID: process.ID, Resource: resource, TargetID: targetID,
	})
	if err != nil {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, fmt.Errorf("encode trusted Governance resource reference: %w", err)
	}
	result, err := a.service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: "governance_participant", ID: actor, Caller: "governance.runtime", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: "governance.action", Operation: operation, Scope: "governance",
		SubjectRef: actor + "|" + process.ID, ResourceRef: string(resourceRef),
	})
	if err != nil {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, fmt.Errorf("Governance AuthorizationService failed closed: %w", err)
	}
	return result.Decision, result, nil
}

func (a *governanceProcessReadAuthorizer) AuthorizeGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
	decision, result, err := a.authorizeOperationResult(ctx, request.ActorID, request.Process, request.Operation, request.Resource, request.TargetID, request.RequestID)
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, err
	}
	return governance.GovernanceRegistryAuthorizationDecision{
		RequestID: result.RequestID, Outcome: decision.Outcome, PolicyID: result.PolicyID, PolicyVersion: result.PolicyVersion,
		RuleSetID: decision.RuleSetID, RuleSetVersion: decision.RuleSetVersion,
		AuditID: result.AuditID, MatchedRuleIDs: decision.MatchedRuleIDs,
		MissingContext: decision.MissingContext, Rationale: decision.Rationale,
	}, nil
}

func governanceRegistryEnforcementError(decision governance.GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if registryErr != nil {
		return fmt.Errorf("Governance Registry authorization failed closed: %w", registryErr)
	}
	switch decision.Outcome {
	case governance.GovernanceAuthorizationAllowed:
		return nil
	case governance.GovernanceAuthorizationNotAllowed:
		return fmt.Errorf("Governance Registry denied operation: %s", decision.Rationale)
	case governance.GovernanceAuthorizationIndeterminate:
		return fmt.Errorf("Governance Registry decision is indeterminate: %s", decision.Rationale)
	default:
		return fmt.Errorf("Governance Registry returned invalid enforcement outcome %q", decision.Outcome)
	}
}

type governanceProcessResourceRef struct {
	ProcessID string `json:"process_id"`
	Resource  string `json:"resource"`
	TargetID  string `json:"target_id,omitempty"`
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
	attributes["subject.governance.organization_graph.id"] = process.OrganizationGraphID
	attributes["subject.governance.organization_graph.version"] = process.OrganizationVersion
	attributes["subject.governance.policy_graph.id"] = process.PolicyGraphID
	attributes["subject.governance.policy_graph.version"] = process.PolicyVersion
	for _, role := range org.Roles {
		attributes["subject.role."+role.ID] = false
	}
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
	var resolvedRef governanceProcessResourceRef
	if err := json.Unmarshal([]byte(ref), &resolvedRef); err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("decode trusted Governance resource reference: %w", err)
	}
	processID := strings.TrimSpace(resolvedRef.ProcessID)
	resourceName := strings.TrimSpace(resolvedRef.Resource)
	if processID == "" || resourceName == "" {
		return policy.AuthorizationResource{}, errors.New("Governance process id and resource name are required")
	}
	if err := validateGovernanceProcessSubjectBinding(subject, processID); err != nil {
		return policy.AuthorizationResource{}, err
	}
	process, err := governance.NewGraphStore(r.db).GetProcess(ctx, processID)
	if err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("resolve Governance process resource: %w", err)
	}
	if process.GraphType != governance.GraphWorkflow || process.PolicyGraphID == "" || process.PolicyVersion < 1 || process.OrganizationGraphID == "" || process.OrganizationVersion < 1 {
		return policy.AuthorizationResource{}, errors.New("Governance process has incomplete pinned authority context")
	}
	if subject.Attributes["subject.governance.organization_graph.id"] != process.OrganizationGraphID ||
		subject.Attributes["subject.governance.organization_graph.version"] != process.OrganizationVersion ||
		subject.Attributes["subject.governance.policy_graph.id"] != process.PolicyGraphID ||
		subject.Attributes["subject.governance.policy_graph.version"] != process.PolicyVersion {
		return policy.AuthorizationResource{}, errors.New("Governance process authority pins changed between subject and resource resolution")
	}
	store := governance.NewGraphStore(r.db)
	_, policyStatus, err := store.Get(ctx, governance.GraphPolicy, process.PolicyGraphID, process.PolicyVersion)
	if err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("load process-pinned Governance Policy Graph: %w", err)
	}
	if policyStatus != "published" {
		return policy.AuthorizationResource{}, errors.New("process-pinned Governance Policy Graph is not published")
	}
	orgDoc, orgStatus, err := store.Get(ctx, governance.GraphOrganization, process.OrganizationGraphID, process.OrganizationVersion)
	if err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("load process-pinned Organization Graph for target: %w", err)
	}
	if orgStatus != "published" {
		return policy.AuthorizationResource{}, errors.New("process-pinned Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("decode process-pinned Organization Graph for target: %w", err)
	}
	attributes := map[string]any{
		"resource.matches.*":                  true,
		"resource.process.graph_id":           process.GraphID,
		"resource.policy_graph.id":            process.PolicyGraphID,
		"resource.policy_graph.version":       process.PolicyVersion,
		"resource.organization_graph.id":      process.OrganizationGraphID,
		"resource.organization_graph.version": process.OrganizationVersion,
	}
	if strings.HasPrefix(resourceName, "assignment.") {
		assignmentID := strings.TrimPrefix(resourceName, "assignment.")
		// Assignment creation is authorized against the wildcard collection
		// resource before the assignment row exists. Only resolve created_by
		// when the request names one concrete persisted assignment.
		if assignmentID != "" && assignmentID != "*" {
			var createdBy string
			if err := r.db.QueryRowContext(ctx, `SELECT created_by FROM public.governance_assignments WHERE id=$1::uuid AND process_id=$2::uuid`, assignmentID, processID).Scan(&createdBy); err != nil {
				return policy.AuthorizationResource{}, fmt.Errorf("resolve assignment creator from persisted Governance record: %w", err)
			}
			attributes["resource.created_by"] = createdBy
		}
	}
	for _, pattern := range []string{"workflow.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {
		attributes["resource.matches."+pattern] = governanceResourceMatches(pattern, resourceName)
	}
	if targetID := strings.TrimSpace(resolvedRef.TargetID); targetID != "" {
		var target *governance.Participant
		for i := range org.Participants {
			if org.Participants[i].ID == targetID {
				target = &org.Participants[i]
				break
			}
		}
		if target == nil || target.Status != "active" {
			return policy.AuthorizationResource{}, fmt.Errorf("Governance target participant %q is not active", targetID)
		}
		attributes["resource.target.kind"] = target.Kind
		for _, role := range org.Roles {
			attributes["resource.target.role."+role.ID] = false
		}
		for _, roleID := range governanceActiveParticipantRoles(org, targetID, "workflow."+process.GraphID) {
			attributes["resource.target.role."+roleID] = true
		}
	}
	return policy.AuthorizationResource{Type: "workflow", ID: process.ID, Attributes: attributes}, nil
}

func governanceResourceMatches(pattern, resource string) bool {
	if pattern == "*" {
		return true
	}
	if pattern == resource {
		return true
	}
	if strings.HasSuffix(pattern, ".*") {
		return strings.HasPrefix(resource, strings.TrimSuffix(pattern, "*"))
	}
	return false
}

func governanceActiveParticipantRoles(org governance.OrganizationGraph, participantID, resource string) []string {
	roles := make([]string, 0)
	for _, assignment := range org.RoleAssignments {
		if assignment.ParticipantID != participantID || assignment.Status != "active" {
			continue
		}
		if assignment.Scope != "" && !governanceResourceMatches(assignment.Scope, resource) {
			continue
		}
		roles = append(roles, assignment.RoleID)
	}
	return roles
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
		  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
		 AND d.status IN ('published','retired')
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
