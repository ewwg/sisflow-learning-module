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

// governanceLocalUserRoleAttributes returns a complete role-fact snapshot for
// the trusted local principal. local-user is not an Organization participant:
// all Organization roles are therefore explicitly false, while its separate
// owner-superuser authority is explicitly true.
func governanceLocalUserRoleAttributes(org governance.OrganizationGraph) map[string]any {
	attributes := map[string]any{"subject.role.any": true}
	for _, role := range org.Roles {
		attributes["subject.role."+role.ID] = false
	}
	attributes["subject.role.owner-superuser"] = true
	return attributes
}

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
	if err := registerGovernanceTargetBindingFactProvider(service); err != nil {
		return nil, fmt.Errorf("register Governance target-binding fact provider: %w", err)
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
	return a.authorizeOperationResultWithPolicyPin(ctx, actor, process, operation, resource, targetID, requestID, "", 0)
}

func (a *governanceProcessReadAuthorizer) authorizeOperationResultWithPolicyPin(ctx context.Context, actor string, process governance.Process, operation, resource, targetID, requestID, policyGraphID string, policyVersion int, authorizationAttributes ...map[string]any) (policy.AuthorizationDecision, policy.AuthorizationServiceResult, error) {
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
	if (strings.TrimSpace(policyGraphID) == "") != (policyVersion == 0) || policyVersion < 0 {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, errors.New("target Governance Policy Graph pin is incomplete")
	}
	if strings.TrimSpace(requestID) == "" {
		requestID = fmt.Sprintf("governance:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
	}
	var actionAttributes map[string]any
	if len(authorizationAttributes) > 0 {
		actionAttributes = authorizationAttributes[0]
	}
	resourceRef, err := json.Marshal(governanceProcessResourceRef{
		ProcessID: process.ID, Resource: resource, TargetID: targetID,
		PolicyGraphID: policyGraphID, PolicyVersion: policyVersion, Attributes: actionAttributes,
	})
	if err != nil {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, fmt.Errorf("encode trusted Governance resource reference: %w", err)
	}
	result, err := a.service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: governanceAuthorizationPrincipalKind(actor), ID: actor, Caller: "governance.runtime", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: "governance.action", Operation: operation, Scope: "governance",
		SubjectRef: actor + "|" + process.ID, ResourceRef: string(resourceRef),
	})
	if err != nil {
		return policy.AuthorizationDecision{}, policy.AuthorizationServiceResult{}, fmt.Errorf("Governance AuthorizationService failed closed: %w", err)
	}
	return result.Decision, result, nil
}

const governanceDeadlineWorkerPrincipal = "governance-deadline-worker"

func governanceAuthorizationPrincipalKind(actorID string) string {
	switch strings.TrimSpace(actorID) {
	case "local-user":
		return "governance_local_user"
	case governanceDeadlineWorkerPrincipal:
		return "governance_system"
	default:
		return "governance_participant"
	}
}

func (a *governanceProcessReadAuthorizer) authorizeWorkflowStart(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
	if a == nil || a.service == nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("Governance AuthorizationService is unavailable")
	}
	p := request.Process
	if p.GraphType != governance.GraphWorkflow || strings.TrimSpace(p.GraphID) == "" || p.GraphVersion < 1 ||
		strings.TrimSpace(p.OrganizationGraphID) == "" || p.OrganizationVersion < 1 ||
		strings.TrimSpace(p.PolicyGraphID) == "" || p.PolicyVersion < 1 {
		return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("workflow.start requires complete server-resolved Workflow, Organization and Policy pins")
	}
	actor := strings.TrimSpace(request.ActorID)
	if actor == "" {
		return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("trusted Governance starter identity is required")
	}
	requestID := strings.TrimSpace(request.RequestID)
	if requestID == "" {
		requestID = fmt.Sprintf("governance:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
	}
	ref := governancePreStartRef{
		WorkflowID: p.GraphID, WorkflowVersion: p.GraphVersion,
		OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion,
		PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion,
		Resource: request.Resource, Attributes: request.Attributes,
	}
	refRaw, err := json.Marshal(ref)
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("encode trusted workflow.start references: %w", err)
	}
	service := *a.service
	service.SubjectResolver = governancePreStartSubjectResolver{db: a.service.DB}
	service.ResourceResolver = governancePreStartResourceResolver{db: a.service.DB}
	result, err := service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: governanceAuthorizationPrincipalKind(actor), ID: actor, Caller: "governance.runtime", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: "governance.action", Operation: "workflow.start", Scope: "governance",
		SubjectRef: string(refRaw), ResourceRef: string(refRaw),
	})
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("Governance workflow.start AuthorizationService failed closed: %w", err)
	}
	d := result.Decision
	return governance.GovernanceRegistryAuthorizationDecision{
		RequestID: result.RequestID, Outcome: d.Outcome, PolicyID: result.PolicyID, PolicyVersion: result.PolicyVersion,
		RuleSetID: d.RuleSetID, RuleSetVersion: d.RuleSetVersion, AuditID: result.AuditID,
		MatchedRuleIDs: d.MatchedRuleIDs, MissingContext: d.MissingContext, Rationale: d.Rationale,
	}, nil
}

func (a *governanceProcessReadAuthorizer) AuthorizeGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
	if request.Operation == "workflow.start" && strings.TrimSpace(request.Process.ID) == "" {
		return a.authorizeWorkflowStart(ctx, request)
	}
	if strings.TrimSpace(request.Process.ID) == "" && (strings.HasPrefix(request.Operation, "governance.") || request.Operation == "assignment.read") {
		return a.authorizeProcesslessGovernanceOperation(ctx, request)
	}
	policyGraphID := ""
	policyVersion := 0
	if request.Operation == "process.policy.reauthorize" {
		policyGraphID, _ = request.Attributes["to_policy_graph_id"].(string)
		if value, ok := request.Attributes["to_policy_version"].(int); ok {
			policyVersion = value
		}
		if strings.TrimSpace(policyGraphID) == "" || policyVersion < 1 {
			return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("target Governance Policy Graph pin is required for reauthorization")
		}
	}
	decision, result, err := a.authorizeOperationResultWithPolicyPin(ctx, request.ActorID, request.Process, request.Operation, request.Resource, request.TargetID, request.RequestID, policyGraphID, policyVersion, request.Attributes)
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

func addGovernanceActionAttributes(destination map[string]any, source map[string]any) {
	// Only this server-derived dispatch marker is currently admitted as an
	// action fact. Other request attributes must be promoted through an
	// explicit trusted fact provider or a separately reviewed allowlist.
	if value, ok := source["dispatch_internal"].(bool); ok {
		destination["resource.action.dispatch_internal"] = value
	}
}

type governanceProcessResourceRef struct {
	ProcessID     string         `json:"process_id"`
	Resource      string         `json:"resource"`
	TargetID      string         `json:"target_id,omitempty"`
	PolicyGraphID string         `json:"policy_graph_id,omitempty"`
	PolicyVersion int            `json:"policy_version,omitempty"`
	Attributes    map[string]any `json:"attributes,omitempty"`
}

type governancePreStartRef struct {
	WorkflowID          string         `json:"workflow_id"`
	WorkflowVersion     int            `json:"workflow_version"`
	OrganizationGraphID string         `json:"organization_graph_id"`
	OrganizationVersion int            `json:"organization_version"`
	PolicyGraphID       string         `json:"policy_graph_id"`
	PolicyVersion       int            `json:"policy_version"`
	Resource            string         `json:"resource"`
	Attributes          map[string]any `json:"attributes,omitempty"`
}

type governancePreStartSubjectResolver struct{ db *sql.DB }

func (r governancePreStartSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, ref string) (policy.AuthorizationSubject, error) {
	if r.db == nil || (principal.Kind != "governance_participant" && principal.Kind != "governance_local_user") {
		return policy.AuthorizationSubject{}, errors.New("invalid Governance workflow starter resolver context")
	}
	var pin governancePreStartRef
	if err := json.Unmarshal([]byte(ref), &pin); err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("decode trusted workflow.start subject reference: %w", err)
	}
	if pin.WorkflowID == "" || pin.WorkflowVersion < 1 || pin.OrganizationGraphID == "" || pin.OrganizationVersion < 1 || pin.PolicyGraphID == "" || pin.PolicyVersion < 1 {
		return policy.AuthorizationSubject{}, errors.New("workflow.start subject reference has incomplete graph pins")
	}
	store := governance.NewGraphStore(r.db)
	orgDoc, orgStatus, err := store.Get(ctx, governance.GraphOrganization, pin.OrganizationGraphID, pin.OrganizationVersion)
	if err != nil || orgStatus != "published" {
		if err != nil {
			return policy.AuthorizationSubject{}, fmt.Errorf("load published workflow.start Organization Graph: %w", err)
		}
		return policy.AuthorizationSubject{}, errors.New("workflow.start Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return policy.AuthorizationSubject{}, err
	}
	if principal.Kind == "governance_local_user" {
		if principal.ID != "local-user" {
			return policy.AuthorizationSubject{}, errors.New("invalid trusted local Governance principal")
		}
		attributes := governanceLocalUserRoleAttributes(org)
		attributes["subject.governance.organization_graph.id"] = pin.OrganizationGraphID
		attributes["subject.governance.organization_graph.version"] = pin.OrganizationVersion
		attributes["subject.governance.policy_graph.id"] = pin.PolicyGraphID
		attributes["subject.governance.policy_graph.version"] = pin.PolicyVersion
		return policy.AuthorizationSubject{Kind: "service", ID: principal.ID, Attributes: attributes}, nil
	}
	resolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, "workflow."+pin.WorkflowID)
	if err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("resolve workflow starter from Organization Graph: %w", err)
	}
	participantKind := ""
	for _, participant := range org.Participants {
		if participant.ID == principal.ID {
			participantKind = participant.Kind
			break
		}
	}
	if participantKind == "" {
		return policy.AuthorizationSubject{}, errors.New("workflow starter has no participant kind")
	}
	attributes := map[string]any{
		"subject.role.any":                              true,
		"subject.governance.organization_graph.id":      pin.OrganizationGraphID,
		"subject.governance.organization_graph.version": pin.OrganizationVersion,
		"subject.governance.policy_graph.id":            pin.PolicyGraphID,
		"subject.governance.policy_graph.version":       pin.PolicyVersion,
	}
	for _, role := range org.Roles {
		attributes["subject.role."+role.ID] = false
	}
	for _, roleID := range resolved.Roles {
		attributes["subject.role."+roleID] = true
	}
	// owner-superuser is a trusted local-user privilege, not a participant role.
	// Publish an explicit false fact so Registry rules can distinguish a normal
	// participant from an unknown subject.
	attributes["subject.role.owner-superuser"] = false
	return policy.AuthorizationSubject{Kind: participantKind, ID: principal.ID, Attributes: attributes}, nil
}

type governancePreStartResourceResolver struct{ db *sql.DB }

func (r governancePreStartResourceResolver) ResolveAuthorizationResource(ctx context.Context, _ policy.AuthorizationPrincipal, subject policy.AuthorizationSubject, ref string) (policy.AuthorizationResource, error) {
	if r.db == nil {
		return policy.AuthorizationResource{}, errors.New("Governance workflow.start resource database is unavailable")
	}
	var pin governancePreStartRef
	if err := json.Unmarshal([]byte(ref), &pin); err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("decode trusted workflow.start resource reference: %w", err)
	}
	if pin.WorkflowID == "" || pin.WorkflowVersion < 1 || pin.Resource != "workflow."+pin.WorkflowID || pin.OrganizationGraphID == "" || pin.PolicyGraphID == "" || pin.OrganizationVersion < 1 || pin.PolicyVersion < 1 {
		return policy.AuthorizationResource{}, errors.New("workflow.start resource reference has incomplete or inconsistent pins")
	}
	if subject.Attributes["subject.governance.organization_graph.id"] != pin.OrganizationGraphID || subject.Attributes["subject.governance.organization_graph.version"] != pin.OrganizationVersion ||
		subject.Attributes["subject.governance.policy_graph.id"] != pin.PolicyGraphID || subject.Attributes["subject.governance.policy_graph.version"] != pin.PolicyVersion {
		return policy.AuthorizationResource{}, errors.New("workflow.start subject/resource graph pins do not match")
	}
	store := governance.NewGraphStore(r.db)
	for _, graph := range []struct {
		kind    governance.GraphType
		id      string
		version int
	}{
		{governance.GraphWorkflow, pin.WorkflowID, pin.WorkflowVersion},
		{governance.GraphOrganization, pin.OrganizationGraphID, pin.OrganizationVersion},
		{governance.GraphPolicy, pin.PolicyGraphID, pin.PolicyVersion},
	} {
		if _, status, err := store.Get(ctx, graph.kind, graph.id, graph.version); err != nil || status != "published" {
			if err != nil {
				return policy.AuthorizationResource{}, fmt.Errorf("load workflow.start graph %s@%d: %w", graph.id, graph.version, err)
			}
			return policy.AuthorizationResource{}, fmt.Errorf("workflow.start graph %s@%d is not published", graph.id, graph.version)
		}
	}
	attributes := map[string]any{
		"resource.matches.*":                  true,
		"resource.process.graph_id":           pin.WorkflowID,
		"resource.policy_graph.id":            pin.PolicyGraphID,
		"resource.policy_graph.version":       pin.PolicyVersion,
		"resource.organization_graph.id":      pin.OrganizationGraphID,
		"resource.organization_graph.version": pin.OrganizationVersion,
	}
	addGovernanceActionAttributes(attributes, pin.Attributes)
	for _, pattern := range []string{"workflow.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {
		attributes["resource.matches."+pattern] = governanceResourceMatches(pattern, pin.Resource)
	}
	return policy.AuthorizationResource{Type: "workflow", ID: pin.WorkflowID, Attributes: attributes}, nil
}

type governanceInteractionRef struct {
	OrganizationGraphID string         `json:"organization_graph_id"`
	OrganizationVersion int            `json:"organization_version"`
	PolicyGraphID       string         `json:"policy_graph_id"`
	PolicyVersion       int            `json:"policy_version"`
	Resource            string         `json:"resource"`
	TargetID            string         `json:"target_id"`
	Attributes          map[string]any `json:"attributes,omitempty"`
}

func (a *governanceProcessReadAuthorizer) authorizeProcesslessGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
	if a == nil || a.service == nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("Governance AuthorizationService is unavailable")
	}
	p := request.Process
	expectedResource := "interaction.*"
	if request.Operation == "assignment.read" {
		expectedResource = "assignment.*"
	}
	if strings.TrimSpace(request.ActorID) == "" || strings.TrimSpace(request.TargetID) == "" ||
		strings.TrimSpace(p.OrganizationGraphID) == "" || p.OrganizationVersion < 1 ||
		strings.TrimSpace(p.PolicyGraphID) == "" || p.PolicyVersion < 1 || request.Resource != expectedResource {
		return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("processless Governance operation requires trusted actor, target and complete published graph pins")
	}
	requestID := strings.TrimSpace(request.RequestID)
	if requestID == "" {
		requestID = fmt.Sprintf("governance:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
	}
	ref := governanceInteractionRef{
		OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion,
		PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion,
		Resource: request.Resource, TargetID: request.TargetID, Attributes: request.Attributes,
	}
	refRaw, err := json.Marshal(ref)
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("encode trusted Governance interaction references: %w", err)
	}
	service := *a.service
	service.SubjectResolver = governanceInteractionSubjectResolver{db: a.service.DB}
	service.ResourceResolver = governanceInteractionResourceResolver{db: a.service.DB}
	result, err := service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: governanceAuthorizationPrincipalKind(request.ActorID), ID: request.ActorID, Caller: "governance.runtime", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: "governance.action", Operation: request.Operation, Scope: "governance",
		SubjectRef: string(refRaw), ResourceRef: string(refRaw),
	})
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("Governance interaction AuthorizationService failed closed: %w", err)
	}
	d := result.Decision
	return governance.GovernanceRegistryAuthorizationDecision{
		RequestID: result.RequestID, Outcome: d.Outcome, PolicyID: result.PolicyID, PolicyVersion: result.PolicyVersion,
		RuleSetID: d.RuleSetID, RuleSetVersion: d.RuleSetVersion, AuditID: result.AuditID,
		MatchedRuleIDs: d.MatchedRuleIDs, MissingContext: d.MissingContext, Rationale: d.Rationale,
	}, nil
}

type governanceInteractionSubjectResolver struct{ db *sql.DB }

func (r governanceInteractionSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, raw string) (policy.AuthorizationSubject, error) {
	if r.db == nil || (principal.Kind != "governance_participant" && principal.Kind != "governance_local_user" && principal.Kind != "governance_system") {
		return policy.AuthorizationSubject{}, errors.New("invalid Governance interaction subject resolver context")
	}
	var ref governanceInteractionRef
	if err := json.Unmarshal([]byte(raw), &ref); err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("decode Governance interaction subject reference: %w", err)
	}
	if ref.OrganizationGraphID == "" || ref.OrganizationVersion < 1 || ref.PolicyGraphID == "" || ref.PolicyVersion < 1 || (ref.Resource != "interaction.*" && ref.Resource != "assignment.*") || ref.TargetID == "" {
		return policy.AuthorizationSubject{}, errors.New("Governance interaction subject reference has incomplete pins")
	}
	store := governance.NewGraphStore(r.db)
	doc, status, err := store.Get(ctx, governance.GraphOrganization, ref.OrganizationGraphID, ref.OrganizationVersion)
	if err != nil || status != "published" {
		if err != nil {
			return policy.AuthorizationSubject{}, fmt.Errorf("load interaction Organization Graph: %w", err)
		}
		return policy.AuthorizationSubject{}, errors.New("interaction Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(doc.Definition, &org); err != nil {
		return policy.AuthorizationSubject{}, err
	}
	if principal.Kind == "governance_local_user" {
		if principal.ID != "local-user" {
			return policy.AuthorizationSubject{}, errors.New("invalid trusted local Governance principal")
		}
		attributes := governanceLocalUserRoleAttributes(org)
		attributes["subject.governance.organization_graph.id"] = ref.OrganizationGraphID
		attributes["subject.governance.organization_graph.version"] = ref.OrganizationVersion
		attributes["subject.governance.policy_graph.id"] = ref.PolicyGraphID
		attributes["subject.governance.policy_graph.version"] = ref.PolicyVersion
		return policy.AuthorizationSubject{Kind: "service", ID: principal.ID, Attributes: attributes}, nil
	}
	if principal.Kind == "governance_system" {
		if principal.ID != governanceDeadlineWorkerPrincipal {
			return policy.AuthorizationSubject{}, errors.New("unrecognized trusted Governance system principal")
		}
		attributes := map[string]any{"subject.role.any": true, "subject.role.owner-superuser": false, "subject.role.governance-deadline-worker": true}
		for _, role := range org.Roles {
			attributes["subject.role."+role.ID] = false
		}
		attributes["subject.governance.organization_graph.id"] = ref.OrganizationGraphID
		attributes["subject.governance.organization_graph.version"] = ref.OrganizationVersion
		attributes["subject.governance.policy_graph.id"] = ref.PolicyGraphID
		attributes["subject.governance.policy_graph.version"] = ref.PolicyVersion
		return policy.AuthorizationSubject{Kind: "service", ID: principal.ID, Attributes: attributes}, nil
	}
	resolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, ref.Resource)
	if err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("resolve interaction actor from Organization Graph: %w", err)
	}
	kind := ""
	for _, participant := range org.Participants {
		if participant.ID == principal.ID {
			kind = participant.Kind
			break
		}
	}
	if kind == "" {
		return policy.AuthorizationSubject{}, errors.New("interaction actor has no participant kind")
	}
	attrs := map[string]any{
		"subject.role.any":                              true,
		"subject.governance.organization_graph.id":      ref.OrganizationGraphID,
		"subject.governance.organization_graph.version": ref.OrganizationVersion,
		"subject.governance.policy_graph.id":            ref.PolicyGraphID,
		"subject.governance.policy_graph.version":       ref.PolicyVersion,
	}
	for _, role := range org.Roles {
		attrs["subject.role."+role.ID] = false
	}
	for _, roleID := range resolved.Roles {
		attrs["subject.role."+roleID] = true
	}
	// owner-superuser is reserved for the trusted local-user principal.
	// An explicit false prevents an unresolved allow rule for ordinary actors.
	attrs["subject.role.owner-superuser"] = false
	return policy.AuthorizationSubject{Kind: kind, ID: principal.ID, Attributes: attrs}, nil
}

type governanceInteractionResourceResolver struct{ db *sql.DB }

func (r governanceInteractionResourceResolver) ResolveAuthorizationResource(ctx context.Context, _ policy.AuthorizationPrincipal, subject policy.AuthorizationSubject, raw string) (policy.AuthorizationResource, error) {
	if r.db == nil {
		return policy.AuthorizationResource{}, errors.New("Governance interaction resource database is unavailable")
	}
	var ref governanceInteractionRef
	if err := json.Unmarshal([]byte(raw), &ref); err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("decode Governance interaction resource reference: %w", err)
	}
	if ref.OrganizationGraphID == "" || ref.OrganizationVersion < 1 || ref.PolicyGraphID == "" || ref.PolicyVersion < 1 || (ref.Resource != "interaction.*" && ref.Resource != "assignment.*") || ref.TargetID == "" {
		return policy.AuthorizationResource{}, errors.New("Governance interaction resource reference has incomplete pins")
	}
	if subject.Attributes["subject.governance.organization_graph.id"] != ref.OrganizationGraphID || subject.Attributes["subject.governance.organization_graph.version"] != ref.OrganizationVersion ||
		subject.Attributes["subject.governance.policy_graph.id"] != ref.PolicyGraphID || subject.Attributes["subject.governance.policy_graph.version"] != ref.PolicyVersion {
		return policy.AuthorizationResource{}, errors.New("Governance interaction subject/resource graph pins do not match")
	}
	store := governance.NewGraphStore(r.db)
	orgDoc, orgStatus, err := store.Get(ctx, governance.GraphOrganization, ref.OrganizationGraphID, ref.OrganizationVersion)
	if err != nil || orgStatus != "published" {
		if err != nil {
			return policy.AuthorizationResource{}, fmt.Errorf("load interaction Organization Graph: %w", err)
		}
		return policy.AuthorizationResource{}, errors.New("interaction Organization Graph is not published")
	}
	if _, status, err := store.Get(ctx, governance.GraphPolicy, ref.PolicyGraphID, ref.PolicyVersion); err != nil || status != "published" {
		if err != nil {
			return policy.AuthorizationResource{}, fmt.Errorf("load interaction Policy Graph: %w", err)
		}
		return policy.AuthorizationResource{}, errors.New("interaction Policy Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return policy.AuthorizationResource{}, err
	}
	target, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, ref.TargetID, ref.Resource)
	if err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("resolve interaction target from Organization Graph: %w", err)
	}
	targetKind := ""
	for _, participant := range org.Participants {
		if participant.ID == ref.TargetID {
			targetKind = participant.Kind
			break
		}
	}
	if targetKind == "" {
		return policy.AuthorizationResource{}, errors.New("interaction target has no participant kind")
	}
	attrs := map[string]any{
		"resource.matches.*":                  true,
		"resource.matches.interaction.*":      ref.Resource == "interaction.*",
		"resource.matches.assignment.*":       ref.Resource == "assignment.*",
		"resource.policy_graph.id":            ref.PolicyGraphID,
		"resource.policy_graph.version":       ref.PolicyVersion,
		"resource.organization_graph.id":      ref.OrganizationGraphID,
		"resource.organization_graph.version": ref.OrganizationVersion,
		"resource.target.kind":                targetKind,
	}
	addGovernanceActionAttributes(attrs, ref.Attributes)
	for _, role := range org.Roles {
		attrs["resource.target.role."+role.ID] = false
	}
	for _, roleID := range target.Roles {
		attrs["resource.target.role."+roleID] = true
	}
	for _, pattern := range []string{"workflow.*", "process.*", "interaction.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {
		attrs["resource.matches."+pattern] = governanceResourceMatches(pattern, ref.Resource)
	}
	resourceType := "governance_interaction"
	if ref.Resource == "assignment.*" {
		resourceType = "governance_assignment_collection"
	}
	return policy.AuthorizationResource{Type: resourceType, ID: ref.TargetID, TargetID: ref.TargetID, Attributes: attrs}, nil
}

type governanceProcessSubjectResolver struct{ db *sql.DB }

func (r governanceProcessSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, ref string) (policy.AuthorizationSubject, error) {
	if r.db == nil || (principal.Kind != "governance_participant" && principal.Kind != "governance_local_user") {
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
	if principal.Kind == "governance_local_user" {
		if principal.ID != "local-user" {
			return policy.AuthorizationSubject{}, errors.New("invalid trusted local Governance principal")
		}
		attributes := governanceLocalUserRoleAttributes(org)
		attributes["subject.governance.process_id"] = process.ID
		attributes["subject.governance.organization_graph.id"] = process.OrganizationGraphID
		attributes["subject.governance.organization_graph.version"] = process.OrganizationVersion
		attributes["subject.governance.policy_graph.id"] = process.PolicyGraphID
		attributes["subject.governance.policy_graph.version"] = process.PolicyVersion
		return policy.AuthorizationSubject{Kind: "service", ID: principal.ID, Attributes: attributes}, nil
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
	// owner-superuser is reserved for the trusted local-user principal.
	// Keep it explicitly false for every ordinary Governance participant.
	attributes["subject.role.owner-superuser"] = false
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
	// Reauthorization is evaluated against the requested target Policy Graph,
	// while subject identity remains bound to the process's immutable Organization
	// snapshot and its currently pinned source Policy Graph.
	policyGraphID, policyVersion := process.PolicyGraphID, process.PolicyVersion
	if resolvedRef.PolicyGraphID != "" || resolvedRef.PolicyVersion != 0 {
		if strings.TrimSpace(resolvedRef.PolicyGraphID) == "" || resolvedRef.PolicyVersion < 1 {
			return policy.AuthorizationResource{}, errors.New("target Governance Policy Graph pin is incomplete")
		}
		policyGraphID, policyVersion = resolvedRef.PolicyGraphID, resolvedRef.PolicyVersion
	}
	store := governance.NewGraphStore(r.db)
	_, policyStatus, err := store.Get(ctx, governance.GraphPolicy, policyGraphID, policyVersion)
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
		"resource.policy_graph.id":            policyGraphID,
		"resource.policy_graph.version":       policyVersion,
		"resource.organization_graph.id":      process.OrganizationGraphID,
		"resource.organization_graph.version": process.OrganizationVersion,
	}
	addGovernanceActionAttributes(attributes, resolvedRef.Attributes)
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
	for _, pattern := range []string{"workflow.*", "process.*", "interaction.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {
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
	return policy.AuthorizationResource{Type: "workflow", ID: process.ID, TargetID: strings.TrimSpace(resolvedRef.TargetID), Attributes: attributes}, nil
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
