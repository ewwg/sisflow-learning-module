#!/usr/bin/env python3
"""Apply the remaining Stage 6.6 Governance Enforcement routes.

Expected checkout: SisFlow repo at df603db... with the previously supplied
Stage 6.6 partial script already applied (enforceRegistryRequest exists).
The script is fail-fast: all source anchors are checked before any file write.
"""
from pathlib import Path

ROOT = Path(__file__).resolve().parent
FILES = {
    "authority": ROOT / "internal/governance/authority_store.go",
    "auth": ROOT / "internal/ai/governance_process_authorization.go",
    "negative_e2e": ROOT / "internal/ai/governance_authorization_negative_postgres_e2e_test.go",
}
for name, path in FILES.items():
    if not path.is_file():
        raise SystemExit(f"Missing required file ({name}): {path}")

src = {name: path.read_text(encoding="utf-8") for name, path in FILES.items()}


def replace_once(text, old, new, label):
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{label}: expected exactly one anchor, found {count}; no files written")
    return text.replace(old, new, 1)

# ---- AI adapter: pre-process workflow.start resolver + target Policy pin ----
auth = src["auth"]
old_dispatch = '''func (a *governanceProcessReadAuthorizer) AuthorizeGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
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
}'''
new_dispatch = '''func (a *governanceProcessReadAuthorizer) AuthorizeGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
	if request.Operation == "workflow.start" && strings.TrimSpace(request.Process.ID) == "" {
		return a.authorizeWorkflowStart(ctx, request)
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
	decision, result, err := a.authorizeOperationResultWithPolicyPin(ctx, request.ActorID, request.Process, request.Operation, request.Resource, request.TargetID, request.RequestID, policyGraphID, policyVersion)
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, err
	}
	return governance.GovernanceRegistryAuthorizationDecision{
		RequestID: result.RequestID, Outcome: decision.Outcome, PolicyID: result.PolicyID, PolicyVersion: result.PolicyVersion,
		RuleSetID: decision.RuleSetID, RuleSetVersion: decision.RuleSetVersion,
		AuditID: result.AuditID, MatchedRuleIDs: decision.MatchedRuleIDs,
		MissingContext: decision.MissingContext, Rationale: decision.Rationale,
	}, nil
}'''
auth = replace_once(auth, old_dispatch, new_dispatch, "Registry adapter dispatch")

old_method = '''func (a *governanceProcessReadAuthorizer) authorizeOperationResult(ctx context.Context, actor string, process governance.Process, operation, resource, targetID, requestID string) (policy.AuthorizationDecision, policy.AuthorizationServiceResult, error) {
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
}'''
new_method = '''func (a *governanceProcessReadAuthorizer) authorizeOperationResult(ctx context.Context, actor string, process governance.Process, operation, resource, targetID, requestID string) (policy.AuthorizationDecision, policy.AuthorizationServiceResult, error) {
	return a.authorizeOperationResultWithPolicyPin(ctx, actor, process, operation, resource, targetID, requestID, "", 0)
}

func (a *governanceProcessReadAuthorizer) authorizeOperationResultWithPolicyPin(ctx context.Context, actor string, process governance.Process, operation, resource, targetID, requestID, policyGraphID string, policyVersion int) (policy.AuthorizationDecision, policy.AuthorizationServiceResult, error) {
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
	resourceRef, err := json.Marshal(governanceProcessResourceRef{
		ProcessID: process.ID, Resource: resource, TargetID: targetID,
		PolicyGraphID: policyGraphID, PolicyVersion: policyVersion,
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
		Resource: request.Resource,
	}
	refRaw, err := json.Marshal(ref)
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("encode trusted workflow.start references: %w", err)
	}
	service := *a.service
	service.SubjectResolver = governancePreStartSubjectResolver{db: a.service.DB}
	service.ResourceResolver = governancePreStartResourceResolver{db: a.service.DB}
	result, err := service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: "governance_participant", ID: actor, Caller: "governance.runtime", RequestID: requestID,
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
}'''
auth = replace_once(auth, old_method, new_method, "existing-process authorization method")

old_ref = '''type governanceProcessResourceRef struct {
	ProcessID string `json:"process_id"`
	Resource  string `json:"resource"`
	TargetID  string `json:"target_id,omitempty"`
}'''
new_ref = '''type governanceProcessResourceRef struct {
	ProcessID     string `json:"process_id"`
	Resource      string `json:"resource"`
	TargetID      string `json:"target_id,omitempty"`
	PolicyGraphID string `json:"policy_graph_id,omitempty"`
	PolicyVersion int    `json:"policy_version,omitempty"`
}

type governancePreStartRef struct {
	WorkflowID          string `json:"workflow_id"`
	WorkflowVersion     int    `json:"workflow_version"`
	OrganizationGraphID string `json:"organization_graph_id"`
	OrganizationVersion int    `json:"organization_version"`
	PolicyGraphID       string `json:"policy_graph_id"`
	PolicyVersion       int    `json:"policy_version"`
	Resource            string `json:"resource"`
}

type governancePreStartSubjectResolver struct{ db *sql.DB }

func (r governancePreStartSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, ref string) (policy.AuthorizationSubject, error) {
	if r.db == nil || principal.Kind != "governance_participant" {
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
		if err != nil { return policy.AuthorizationSubject{}, fmt.Errorf("load published workflow.start Organization Graph: %w", err) }
		return policy.AuthorizationSubject{}, errors.New("workflow.start Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil { return policy.AuthorizationSubject{}, err }
	resolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, "workflow."+pin.WorkflowID)
	if err != nil { return policy.AuthorizationSubject{}, fmt.Errorf("resolve workflow starter from Organization Graph: %w", err) }
	participantKind := ""
	for _, participant := range org.Participants { if participant.ID == principal.ID { participantKind = participant.Kind; break } }
	if participantKind == "" { return policy.AuthorizationSubject{}, errors.New("workflow starter has no participant kind") }
	attributes := map[string]any{
		"subject.role.any": true,
		"subject.governance.organization_graph.id": pin.OrganizationGraphID,
		"subject.governance.organization_graph.version": pin.OrganizationVersion,
		"subject.governance.policy_graph.id": pin.PolicyGraphID,
		"subject.governance.policy_graph.version": pin.PolicyVersion,
	}
	for _, role := range org.Roles { attributes["subject.role."+role.ID] = false }
	for _, roleID := range resolved.Roles { attributes["subject.role."+roleID] = true }
	return policy.AuthorizationSubject{Kind: participantKind, ID: principal.ID, Attributes: attributes}, nil
}

type governancePreStartResourceResolver struct{ db *sql.DB }

func (r governancePreStartResourceResolver) ResolveAuthorizationResource(ctx context.Context, _ policy.AuthorizationPrincipal, subject policy.AuthorizationSubject, ref string) (policy.AuthorizationResource, error) {
	if r.db == nil { return policy.AuthorizationResource{}, errors.New("Governance workflow.start resource database is unavailable") }
	var pin governancePreStartRef
	if err := json.Unmarshal([]byte(ref), &pin); err != nil { return policy.AuthorizationResource{}, fmt.Errorf("decode trusted workflow.start resource reference: %w", err) }
	if pin.WorkflowID == "" || pin.WorkflowVersion < 1 || pin.Resource != "workflow."+pin.WorkflowID || pin.OrganizationGraphID == "" || pin.PolicyGraphID == "" || pin.OrganizationVersion < 1 || pin.PolicyVersion < 1 {
		return policy.AuthorizationResource{}, errors.New("workflow.start resource reference has incomplete or inconsistent pins")
	}
	if subject.Attributes["subject.governance.organization_graph.id"] != pin.OrganizationGraphID || subject.Attributes["subject.governance.organization_graph.version"] != pin.OrganizationVersion ||
		subject.Attributes["subject.governance.policy_graph.id"] != pin.PolicyGraphID || subject.Attributes["subject.governance.policy_graph.version"] != pin.PolicyVersion {
		return policy.AuthorizationResource{}, errors.New("workflow.start subject/resource graph pins do not match")
	}
	store := governance.NewGraphStore(r.db)
	for _, graph := range []struct{ kind governance.GraphType; id string; version int }{
		{governance.GraphWorkflow, pin.WorkflowID, pin.WorkflowVersion},
		{governance.GraphOrganization, pin.OrganizationGraphID, pin.OrganizationVersion},
		{governance.GraphPolicy, pin.PolicyGraphID, pin.PolicyVersion},
	} {
		if _, status, err := store.Get(ctx, graph.kind, graph.id, graph.version); err != nil || status != "published" {
			if err != nil { return policy.AuthorizationResource{}, fmt.Errorf("load workflow.start graph %s@%d: %w", graph.id, graph.version, err) }
			return policy.AuthorizationResource{}, fmt.Errorf("workflow.start graph %s@%d is not published", graph.id, graph.version)
		}
	}
	attributes := map[string]any{
		"resource.matches.*": true,
		"resource.process.graph_id": pin.WorkflowID,
		"resource.policy_graph.id": pin.PolicyGraphID,
		"resource.policy_graph.version": pin.PolicyVersion,
		"resource.organization_graph.id": pin.OrganizationGraphID,
		"resource.organization_graph.version": pin.OrganizationVersion,
	}
	for _, pattern := range []string{"workflow.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {
		attributes["resource.matches."+pattern] = governanceResourceMatches(pattern, pin.Resource)
	}
	return policy.AuthorizationResource{Type: "workflow", ID: pin.WorkflowID, Attributes: attributes}, nil
}'''
auth = replace_once(auth, old_ref, new_ref, "resource reference type")

# Add explicit target-policy override resolution inside existing process resource resolver.
old_policy_check = '''	if subject.Attributes["subject.governance.organization_graph.id"] != process.OrganizationGraphID ||
		subject.Attributes["subject.governance.organization_graph.version"] != process.OrganizationVersion ||
		subject.Attributes["subject.governance.policy_graph.id"] != process.PolicyGraphID ||
		subject.Attributes["subject.governance.policy_graph.version"] != process.PolicyVersion {
		return policy.AuthorizationResource{}, errors.New("Governance process authority pins changed between subject and resource resolution")
	}
	store := governance.NewGraphStore(r.db)
	_, policyStatus, err := store.Get(ctx, governance.GraphPolicy, process.PolicyGraphID, process.PolicyVersion)'''
new_policy_check = '''	if subject.Attributes["subject.governance.organization_graph.id"] != process.OrganizationGraphID ||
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
	_, policyStatus, err := store.Get(ctx, governance.GraphPolicy, policyGraphID, policyVersion)'''
auth = replace_once(auth, old_policy_check, new_policy_check, "target policy graph resolution")
auth = replace_once(auth,
'''attributes := map[string]any{
		"resource.matches.*":                  true,
		"resource.process.graph_id":           process.GraphID,
		"resource.policy_graph.id":            process.PolicyGraphID,
		"resource.policy_graph.version":       process.PolicyVersion,''',
'''attributes := map[string]any{
		"resource.matches.*":                  true,
		"resource.process.graph_id":           process.GraphID,
		"resource.policy_graph.id":            policyGraphID,
		"resource.policy_graph.version":       policyVersion,''',
"resource attributes policy pin")

src["auth"] = auth

# ---- Governance domain: workflow.start and process.policy.reauthorize ----
authority = src["authority"]
start_begin = authority.index("func (s *GraphStore) StartProcessWithAuthority(")
start_end = authority.index("\n// AdvanceProcessWithAuthority", start_begin)
new_start = r'''func (s *GraphStore) StartProcessWithAuthority(ctx context.Context, workflowID string, workflowVersion int, organizationID string, organizationVersion int, policyID string, policyVersion int, participantID string, processContext map[string]any) (Process, error) {
	if s == nil || s.DB == nil {
		return Process{}, fmt.Errorf("governance database is not configured")
	}
	if participantID == "" {
		return Process{}, fmt.Errorf("server-resolved participant identity is required")
	}
	if err := validateProcessContextInput(processContext); err != nil {
		return Process{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil { return Process{}, err }
	defer func() { if tx != nil { _ = tx.Rollback() } }()
	workflowDoc, err := loadGraphTx(ctx, tx, GraphWorkflow, workflowID, workflowVersion, true, s)
	if err != nil { return Process{}, err }
	organizationDoc, err := loadGraphTx(ctx, tx, GraphOrganization, organizationID, organizationVersion, true, s)
	if err != nil { return Process{}, err }
	policyDoc, err := loadGraphTx(ctx, tx, GraphPolicy, policyID, policyVersion, true, s)
	if err != nil { return Process{}, err }
	var workflow WorkflowGraph
	if err = json.Unmarshal(workflowDoc.Definition, &workflow); err != nil { return Process{}, err }
	var organization OrganizationGraph
	if err = json.Unmarshal(organizationDoc.Definition, &organization); err != nil { return Process{}, err }
	var policy PolicyGraph
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil { return Process{}, err }
	resource := "workflow." + workflowID
	principal, err := (AuthorityEngine{}).ResolvePrincipal(organization, participantID, resource)
	if err != nil { return Process{}, fmt.Errorf("resolve process starter: %w", err) }
	// Graph documents and actor are now resolved. Release the validation
	// transaction before IAC/Registry services use the shared DB pool.
	_ = tx.Rollback(); tx = nil
	attrs := map[string]any{"workflow_id": workflowID}
	decision := (PolicyEngine{}).Evaluate(policy, principal, "workflow.start", resource, attrs)
	startRequest := GovernanceRegistryAuthorizationRequest{
		ActorID: participantID,
		Process: Process{GraphType: GraphWorkflow, GraphID: workflowID, GraphVersion: workflowVersion,
			OrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,
			PolicyGraphID: policyID, PolicyVersion: policyVersion},
		Operation: "workflow.start", Resource: resource, Attributes: attrs,
	}
	if !decision.Allowed {
		startRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		startRequest.LegacyGate = "policy_engine"
		startRequest.LegacyReason = decision.Reason
		if tx != nil { _ = tx.Rollback(); tx = nil }
		if enforceErr := s.enforceRegistryRequest(ctx, startRequest); enforceErr != nil { return Process{}, enforceErr }
		return Process{}, fmt.Errorf("workflow start denied: %s", decision.Reason)
	}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{
		SubjectID: participantID, OperationID: "workflow.start", ObjectType: "workflow", ObjectID: workflowID,
		Resource: resource, Attributes: attrs,
		OrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,
		PolicyGraphID: policyID, PolicyVersion: policyVersion,
	})
	startRequest.LegacyOutcome, startRequest.LegacyGate, startRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if iacErr != nil {
		if tx != nil { _ = tx.Rollback(); tx = nil }
		if enforceErr := s.enforceRegistryRequest(ctx, startRequest); enforceErr != nil { return Process{}, enforceErr }
		return Process{}, iacErr
	}
	// Release the graph-validation transaction before AuthorizationService uses
	// the shared DB pool. Re-open and revalidate the exact published pins before INSERT.
	if tx != nil { _ = tx.Rollback(); tx = nil }
	if err = s.enforceRegistryRequest(ctx, startRequest); err != nil { return Process{}, err }
	tx, err = s.DB.BeginTx(ctx, nil)
	if err != nil { return Process{}, err }
	if _, err = loadGraphTx(ctx, tx, GraphWorkflow, workflowID, workflowVersion, true, s); err != nil { return Process{}, fmt.Errorf("revalidate Workflow pin before process creation: %w", err) }
	if _, err = loadGraphTx(ctx, tx, GraphOrganization, organizationID, organizationVersion, true, s); err != nil { return Process{}, fmt.Errorf("revalidate Organization pin before process creation: %w", err) }
	if _, err = loadGraphTx(ctx, tx, GraphPolicy, policyID, policyVersion, true, s); err != nil { return Process{}, fmt.Errorf("revalidate Policy pin before process creation: %w", err) }
	command, ok := s.Commands.Lookup("workflow.start")
	if !ok || command.ExecutionState != "runtime_control" { return Process{}, fmt.Errorf("workflow.start is not enabled") }
	if processContext == nil { processContext = map[string]any{} }
	ctxJSON, err := json.Marshal(processContext)
	if err != nil { return Process{}, err }
	var p Process
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_process_instances(graph_type,graph_id,graph_version,organization_graph_id,organization_version,policy_graph_id,policy_version,current_node,status,context,created_by) VALUES('workflow',$1,$2,$3,$4,$5,$6,$7,'running',$8::jsonb,$9) RETURNING id::text,created_at,updated_at`, workflowID, workflowVersion, organizationID, organizationVersion, policyID, policyVersion, workflow.Entry, string(ctxJSON), participantID).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
	if err != nil { return Process{}, err }
	p.GraphType = GraphWorkflow; p.GraphID = workflowID; p.GraphVersion = workflowVersion
	p.OrganizationGraphID = organizationID; p.OrganizationVersion = organizationVersion
	p.PolicyGraphID = policyID; p.PolicyVersion = policyVersion
	p.CurrentNode = workflow.Entry; p.Status = "running"; p.Context = processContext; p.CreatedBy = participantID
	metadata, _ := json.Marshal(map[string]any{"workflow_version": workflowVersion, "organization_graph_id": organizationID, "organization_version": organizationVersion, "policy_graph_id": policyID, "policy_version": policyVersion, "authorization_rule": decision.RuleID})
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,to_node,metadata) VALUES($1::uuid,'process_started',$2,$3,$4::jsonb)`, p.ID, participantID, p.CurrentNode, string(metadata)); err != nil { return Process{}, err }
	if err = tx.Commit(); err != nil { return Process{}, err }
	tx = nil
	return p, nil
}'''
authority = authority[:start_begin] + new_start + authority[start_end:]

reauth_begin = authority.index("func (s *GraphStore) ReauthorizeProcessPolicy(")
reauth_end = authority.index("\n// ProcessEvent", reauth_begin)
new_reauth = r'''func (s *GraphStore) ReauthorizeProcessPolicy(ctx context.Context, processID, participantID, policyID string, policyVersion int, reason string) (Process, error) {
	if s == nil || s.DB == nil { return Process{}, fmt.Errorf("governance database is not configured") }
	if strings.TrimSpace(reason) == "" { return Process{}, fmt.Errorf("reauthorization reason is required") }
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil { return Process{}, err }
	defer func() { if tx != nil { _ = tx.Rollback() } }()
	var p Process
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,COALESCE(organization_graph_id,''),COALESCE(organization_version,0),COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,context,created_by,created_at,updated_at FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`, processID).Scan(&p.ID, &p.GraphType, &p.GraphID, &p.GraphVersion, &p.OrganizationGraphID, &p.OrganizationVersion, &p.PolicyGraphID, &p.PolicyVersion, &p.CurrentNode, &p.Status, &raw, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) { return Process{}, ErrProcessNotFound }
	if err != nil { return Process{}, err }
	if err = json.Unmarshal(raw, &p.Context); err != nil { return Process{}, err }
	if p.Status != "running" { return Process{}, fmt.Errorf("only running processes can be reauthorized") }
	if p.OrganizationGraphID == "" || p.PolicyGraphID == "" { return Process{}, fmt.Errorf("legacy process has no pinned authority graphs") }
	// Snapshot the current pins, then release the row lock before policy/IAC/
	// Registry resolution. The pin tuple is compared again before mutation.
	_ = tx.Rollback(); tx = nil
	orgDoc, orgStatus, err := s.Get(ctx, GraphOrganization, p.OrganizationGraphID, p.OrganizationVersion)
	if err != nil { return Process{}, err }
	if orgStatus != "published" { return Process{}, fmt.Errorf("process-pinned Organization Graph must be published") }
	newPolicyDoc, targetStatus, err := s.Get(ctx, GraphPolicy, policyID, policyVersion)
	if err != nil { return Process{}, err }
	if targetStatus != "published" { return Process{}, fmt.Errorf("target Policy Graph must be published") }
	var org OrganizationGraph
	var targetPolicy PolicyGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil { return Process{}, err }
	if err = json.Unmarshal(newPolicyDoc.Definition, &targetPolicy); err != nil { return Process{}, err }
	resource := "workflow." + p.GraphID
	principal, err := (AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)
	if err != nil { return Process{}, err }
	reauthAttrs := map[string]any{"process_id": processID, "from_policy_graph_id": p.PolicyGraphID, "from_policy_version": p.PolicyVersion, "to_policy_graph_id": policyID, "to_policy_version": policyVersion}
	decision := (PolicyEngine{}).Evaluate(targetPolicy, principal, "process.policy.reauthorize", resource, reauthAttrs)
	reauthRequest := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Process: p, Operation: "process.policy.reauthorize", Resource: resource, Attributes: reauthAttrs}
	if !decision.Allowed {
		reauthRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		reauthRequest.LegacyGate = "policy_engine"
		reauthRequest.LegacyReason = decision.Reason
		if tx != nil { _ = tx.Rollback(); tx = nil }
		if enforceErr := s.enforceRegistryRequest(ctx, reauthRequest); enforceErr != nil { return Process{}, enforceErr }
		return Process{}, fmt.Errorf("process policy reauthorization denied: %s", decision.Reason)
	}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{SubjectID: participantID, OperationID: "process.policy.reauthorize", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: reauthAttrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion})
	reauthRequest.LegacyOutcome, reauthRequest.LegacyGate, reauthRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if iacErr != nil {
		if tx != nil { _ = tx.Rollback(); tx = nil }
		if enforceErr := s.enforceRegistryRequest(ctx, reauthRequest); enforceErr != nil { return Process{}, enforceErr }
		return Process{}, iacErr
	}
	// Do not hold a process row lock while AuthorizationService resolves facts
	// and writes its independent durable audit using the shared DB pool.
	if tx != nil { _ = tx.Rollback(); tx = nil }
	if err = s.enforceRegistryRequest(ctx, reauthRequest); err != nil { return Process{}, err }

	// Reacquire and compare the source pin before changing it. A concurrent
	// reauthorization or terminal transition invalidates this authorization attempt.
	tx, err = s.DB.BeginTx(ctx, nil)
	if err != nil { return Process{}, err }
	var currentPolicyID, currentStatus, currentGraphID, currentOrgID string
	var currentPolicyVersion, currentGraphVersion, currentOrgVersion int
	err = tx.QueryRowContext(ctx, `SELECT policy_graph_id,policy_version,status,graph_id,graph_version,organization_graph_id,organization_version FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`, processID).Scan(&currentPolicyID, &currentPolicyVersion, &currentStatus, &currentGraphID, &currentGraphVersion, &currentOrgID, &currentOrgVersion)
	if errors.Is(err, sql.ErrNoRows) { return Process{}, ErrProcessNotFound }
	if err != nil { return Process{}, err }
	if currentStatus != "running" || currentPolicyID != p.PolicyGraphID || currentPolicyVersion != p.PolicyVersion || currentGraphID != p.GraphID || currentGraphVersion != p.GraphVersion || currentOrgID != p.OrganizationGraphID || currentOrgVersion != p.OrganizationVersion {
		return Process{}, fmt.Errorf("process state or pinned authority changed during policy reauthorization; retry against current pins")
	}
	if _, err = loadGraphTx(ctx, tx, GraphPolicy, policyID, policyVersion, true, s); err != nil { return Process{}, fmt.Errorf("revalidate target Policy Graph before pin switch: %w", err) }
	var marker string
	if err = tx.QueryRowContext(ctx, `SELECT set_config('sisflow.governance_policy_reauthorization_process_id',$1,true)`, processID).Scan(&marker); err != nil { return Process{}, err }
	if _, err = tx.ExecContext(ctx, `UPDATE public.governance_process_instances SET policy_graph_id=$2,policy_version=$3,updated_at=now() WHERE id=$1::uuid`, processID, policyID, policyVersion); err != nil { return Process{}, err }
	metadata, _ := json.Marshal(map[string]any{"from_policy_graph_id": p.PolicyGraphID, "from_policy_version": p.PolicyVersion, "to_policy_graph_id": policyID, "to_policy_version": policyVersion, "reason": reason, "authorization_rule": decision.RuleID})
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,command,metadata) VALUES($1::uuid,'process_policy_reauthorized',$2,'process.policy.reauthorize',$3::jsonb)`, processID, participantID, string(metadata)); err != nil { return Process{}, err }
	p.PolicyGraphID = policyID; p.PolicyVersion = policyVersion
	if err = tx.QueryRowContext(ctx, `SELECT updated_at FROM public.governance_process_instances WHERE id=$1::uuid`, processID).Scan(&p.UpdatedAt); err != nil { return Process{}, err }
	if err = tx.Commit(); err != nil { return Process{}, err }
	tx = nil
	return p, nil
}'''
authority = authority[:reauth_begin] + new_reauth + authority[reauth_end:]
src["authority"] = authority

# ---- E2E assertions: real workflow.start + reauthorization Registry audits ----
e2e = src["negative_e2e"]
old_start = '''	processID = process.ID
	process, err = runtime.Store.AdvanceProcessWithAuthority(ctx, process.ID, "owner", "workflow.advance", nil)'''
new_start = '''	processID = process.ID
	var startLegacy, startRegistry, startParity string
	var startAuditID sql.NullInt64
	if err := db.QueryRowContext(ctx, `
		SELECT legacy_outcome,registry_outcome,parity_status,registry_audit_id
		FROM public.governance_authorization_parity_observations
		WHERE operation='workflow.start' AND actor_id='owner' AND workflow_graph_id=$1
		  AND workflow_graph_version=$2 AND organization_graph_id=$3 AND organization_version=$4
		  AND source_policy_graph_id=$5 AND source_policy_version=$6
		ORDER BY id DESC LIMIT 1`, workflowID, workflowVersion, organizationID, organizationVersion, policyID, policyVersion).
		Scan(&startLegacy, &startRegistry, &startParity, &startAuditID); err != nil {
		t.Fatalf("load workflow.start Enforcement observation: %v", err)
	}
	if startLegacy != governance.GovernanceAuthorizationAllowed || startRegistry != governance.GovernanceAuthorizationAllowed || startParity != governance.GovernanceParityMatch || !startAuditID.Valid {
		t.Fatalf("workflow.start Enforcement legacy=%q registry=%q parity=%q audit=%v; want allowed/allowed/match/audited", startLegacy, startRegistry, startParity, startAuditID)
	}
	// A valid non-Owner participant must be denied before a process row or
	// process_started event can be created.
	deniedStartSuffix := suffix + "-denied-start"
	if _, deniedStartErr := runtime.Store.StartProcessWithAuthority(ctx, workflowID, workflowVersion,
		organizationID, organizationVersion, policyID, policyVersion, "trainer",
		map[string]any{"purpose": "Stage 6.6 denied workflow.start E2E", "test_suffix": deniedStartSuffix}); deniedStartErr == nil {
		t.Fatal("Trainer workflow.start unexpectedly succeeded")
	}
	var deniedStartRows, deniedStartEvents int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_process_instances WHERE context->>'test_suffix'=$1`, deniedStartSuffix).Scan(&deniedStartRows); err != nil {
		t.Fatalf("verify denied workflow.start did not create a process: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_process_events e JOIN public.governance_process_instances p ON p.id=e.process_id WHERE p.context->>'test_suffix'=$1 AND e.event_type='process_started'`, deniedStartSuffix).Scan(&deniedStartEvents); err != nil {
		t.Fatalf("verify denied workflow.start did not create process_started: %v", err)
	}
	if deniedStartRows != 0 || deniedStartEvents != 0 {
		t.Fatalf("denied workflow.start created process rows=%d process_started events=%d; want 0/0", deniedStartRows, deniedStartEvents)
	}
	var deniedStartLegacy, deniedStartRegistry, deniedStartParity string
	var deniedStartAudit sql.NullInt64
	if err := db.QueryRowContext(ctx, `
		SELECT legacy_outcome,registry_outcome,parity_status,registry_audit_id
		FROM public.governance_authorization_parity_observations
		WHERE operation='workflow.start' AND actor_id='trainer'
		  AND details->'attributes'->>'workflow_id'=$1
		ORDER BY id DESC LIMIT 1`, workflowID).
		Scan(&deniedStartLegacy, &deniedStartRegistry, &deniedStartParity, &deniedStartAudit); err != nil {
		t.Fatalf("load denied workflow.start parity/audit: %v", err)
	}
	if deniedStartLegacy != governance.GovernanceAuthorizationNotAllowed || deniedStartRegistry != governance.GovernanceAuthorizationNotAllowed || deniedStartParity != governance.GovernanceParityMatch || !deniedStartAudit.Valid {
		t.Fatalf("denied workflow.start legacy=%q registry=%q parity=%q audit=%v; want not_allowed/not_allowed/match/audited", deniedStartLegacy, deniedStartRegistry, deniedStartParity, deniedStartAudit)
	}
	process, err = runtime.Store.AdvanceProcessWithAuthority(ctx, process.ID, "owner", "workflow.advance", nil)'''
e2e = replace_once(e2e, old_start, new_start, "workflow.start E2E assertion insertion")
old_advance = '''	if process.CurrentNode != "analysis" || process.Status != "running" {
		t.Fatalf("unexpected process state before negative decision: node=%q status=%q", process.CurrentNode, process.Status)
	}

	// Negative scenario 1: a valid active participant without Owner authority'''
new_advance = '''	if process.CurrentNode != "analysis" || process.Status != "running" {
		t.Fatalf("unexpected process state before negative decision: node=%q status=%q", process.CurrentNode, process.Status)
	}

	// Reauthorization must select the target Policy Graph pin in the Registry,
	// persist its decision, and only then switch the process pin.
	process, err = runtime.Store.ReauthorizeProcessPolicy(ctx, process.ID, "owner", policyID, policyVersion,
		"Stage 6.6 E2E: verify target Policy Graph pin is used by Registry.")
	if err != nil {
		t.Fatalf("reauthorize process against its selected published Policy Graph: %v", err)
	}
	var reauthLegacy, reauthRegistry, reauthParity string
	var reauthAuditID sql.NullInt64
	var auditedTargetPolicyID sql.NullString
	var auditedTargetPolicyVersion sql.NullInt64
	if err := db.QueryRowContext(ctx, `
		SELECT p.legacy_outcome,p.registry_outcome,p.parity_status,p.registry_audit_id,
		       a.request_snapshot #>> '{resolved_resource,Attributes,resource.policy_graph.id}',
		       (a.request_snapshot #>> '{resolved_resource,Attributes,resource.policy_graph.version}')::bigint
		FROM public.governance_authorization_parity_observations p
		JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.process_id=$1::uuid AND p.operation='process.policy.reauthorize'
		ORDER BY p.id DESC LIMIT 1`, process.ID).
		Scan(&reauthLegacy, &reauthRegistry, &reauthParity, &reauthAuditID, &auditedTargetPolicyID, &auditedTargetPolicyVersion); err != nil {
		t.Fatalf("load process.policy.reauthorize target-pin audit: %v", err)
	}
	if reauthLegacy != governance.GovernanceAuthorizationAllowed || reauthRegistry != governance.GovernanceAuthorizationAllowed || reauthParity != governance.GovernanceParityMatch || !reauthAuditID.Valid || !auditedTargetPolicyID.Valid || auditedTargetPolicyID.String != policyID || !auditedTargetPolicyVersion.Valid || int(auditedTargetPolicyVersion.Int64) != policyVersion {
		t.Fatalf("process.policy.reauthorize legacy=%q registry=%q parity=%q audit=%v target_policy=%v@%v; want allowed/allowed/match/audited target %s@%d", reauthLegacy, reauthRegistry, reauthParity, reauthAuditID, auditedTargetPolicyID, auditedTargetPolicyVersion, policyID, policyVersion)
	}

	// Negative scenario 1: a valid active participant without Owner authority'''
e2e = replace_once(e2e, old_advance, new_advance, "reauthorization E2E assertion insertion")
src["negative_e2e"] = e2e

# Validate expected local partial Stage 6.6 implementation before writing.
store_text = (ROOT / "internal/governance/store.go").read_text(encoding="utf-8")
if "func (s *GraphStore) enforceRegistryRequest(" not in store_text:
    raise SystemExit("Stage 6.6 partial script is not applied: enforceRegistryRequest is missing; no files written")
if "func (s *GraphStore) ObserveRegistryDecision(" not in store_text:
    raise SystemExit("Stage 6.6.1 is missing: ObserveRegistryDecision not found; no files written")

for name, path in FILES.items():
    path.write_text(src[name], encoding="utf-8", newline="\n")

print("Stage 6.6 remaining Enforcement routes applied.")
print("Changed:")
print("  internal/governance/authority_store.go")
print("  internal/ai/governance_process_authorization.go")
print("  internal/ai/governance_authorization_negative_postgres_e2e_test.go")
print("Added:")
print("  workflow.start pre-creation Registry authorization and audit")
print("  process.policy.reauthorize target-Policy-Graph Rule Set resolution")
print("  transaction release/revalidation to avoid DB-pool deadlocks and stale pin writes")
print("  PostgreSQL E2E assertions for start and reauthorization audit/pins")
