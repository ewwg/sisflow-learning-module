#!/usr/bin/env python3
"""Stage 6.7 Registry cutover for remaining Governance mutation paths.

Applies only to the exact Stage 6.6 base plus the already-applied Stage 6.7
parity patch. It changes application code only; no database/history writes.
"""
from pathlib import Path
import subprocess
import re

ROOT = Path.cwd()
BASE = "4666bc648289b7ef0ca82cba79ad792e89e1820e"
head = subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, capture_output=True, text=True, check=True).stdout.strip()
if head != BASE:
    raise SystemExit(f"Wrong base commit: expected {BASE}, got {head}")

FILES = [
    "internal/governance/store.go",
    "internal/governance/authority_store.go",
    "internal/governance/registry.go",
    "internal/governance/assignments.go",
    "internal/ai/governance_process_authorization.go",
    "internal/ai/governance_interactions.go",
    "internal/ai/governance_interaction_requests.go",
]
staged = {name: (ROOT / name).read_text(encoding="utf-8") for name in FILES}


def replace_once(data, path, old, new):
    count = data.count(old)
    if count != 1:
        raise RuntimeError(f"{path}: expected exactly one matching block, found {count}: {old[:100]!r}")
    return data.replace(old, new, 1)


def replace_func(data, path, signature, new_func):
    start = data.find(signature)
    if start < 0:
        raise RuntimeError(f"{path}: function not found: {signature}")
    next_func = data.find("\nfunc ", start + len(signature))
    if next_func < 0:
        end = len(data)
    else:
        # Preserve a documentation comment belonging to the next function.
        comment = data.rfind("\n//", start + len(signature), next_func)
        end = comment + 1 if comment >= 0 else next_func + 1
    old = data[start:end]
    if old.count("{") == 0:
        raise RuntimeError(f"{path}: malformed function block: {signature}")
    return data[:start] + new_func.rstrip() + "\n\n" + data[end:]

# 1) Public legacy entry points remain source-compatible, but no longer execute
# mutations outside the universal AuthorizationService.
p = "internal/governance/store.go"
staged[p] = replace_func(staged[p], p, "func (s *GraphStore) StartProcess(", r'''func (s *GraphStore) StartProcess(ctx context.Context, kind GraphType, id string, version int, principal Principal, policy PolicyGraph, policyAttributes, processContext map[string]any) (Process, error) {
	if kind != GraphWorkflow {
		return Process{}, fmt.Errorf("only workflow graphs can start processes")
	}
	if !principal.trusted || strings.TrimSpace(principal.ID) == "" {
		return Process{}, fmt.Errorf("StartProcess requires a server-resolved trusted principal")
	}
	if strings.TrimSpace(principal.OrganizationGraphID) == "" || principal.OrganizationVersion < 1 || strings.TrimSpace(policy.ID) == "" || policy.Version < 1 {
		return Process{}, fmt.Errorf("StartProcess requires pinned Organization and Policy graph versions; use StartProcessWithAuthority")
	}
	return s.StartProcessWithAuthority(ctx, id, version,
		principal.OrganizationGraphID, principal.OrganizationVersion,
		policy.ID, policy.Version, principal.ID, processContext, policyAttributes)
}''')
staged[p] = replace_func(staged[p], p, "func (s *GraphStore) AdvanceProcess(", r'''func (s *GraphStore) AdvanceProcess(ctx context.Context, processID, command string, principal Principal, policy PolicyGraph, resource string, attributes, contextPatch map[string]any) (Process, error) {
	if !principal.trusted || strings.TrimSpace(principal.ID) == "" {
		return Process{}, fmt.Errorf("AdvanceProcess requires a server-resolved trusted principal")
	}
	process, err := s.GetProcess(ctx, processID)
	if err != nil {
		return Process{}, err
	}
	canonicalResource := "workflow." + process.GraphID
	if strings.TrimSpace(resource) != "" && resource != canonicalResource {
		return Process{}, fmt.Errorf("workflow resource %q does not match process resource %q", resource, canonicalResource)
	}
	return s.advanceProcessWithAuthority(ctx, processID, principal.ID, command, contextPatch, false, attributes)
}''')

# 2) StartProcessWithAuthority accepts trusted operation attributes and treats
# PolicyEngine/IAC as parity evidence, not independent vetoes.
p = "internal/governance/authority_store.go"
staged[p] = replace_once(staged[p], p,
'''func (s *GraphStore) StartProcessWithAuthority(ctx context.Context, workflowID string, workflowVersion int, organizationID string, organizationVersion int, policyID string, policyVersion int, participantID string, processContext map[string]any) (Process, error) {''',
'''func (s *GraphStore) StartProcessWithAuthority(ctx context.Context, workflowID string, workflowVersion int, organizationID string, organizationVersion int, policyID string, policyVersion int, participantID string, processContext map[string]any, authorizationAttributes ...map[string]any) (Process, error) {''')
staged[p] = replace_once(staged[p], p,
'''\tattrs := map[string]any{"workflow_id": workflowID}
\tdecision := (PolicyEngine{}).Evaluate(policy, principal, "workflow.start", resource, attrs)'''.replace('\\t','\t'),
'''\tattrs := map[string]any{}
\tfor _, extra := range authorizationAttributes {
\t\tfor key, value := range extra {
\t\t\tif strings.TrimSpace(key) != "" {
\t\t\t\tattrs[key] = value
\t\t\t}
\t\t}
\t}
\tattrs["workflow_id"] = workflowID
\tdecision := (PolicyEngine{}).Evaluate(policy, principal, "workflow.start", resource, attrs)'''.replace('\\t','\t'))
old = '''\tif !decision.Allowed {
\t\tstartRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
\t\tstartRequest.LegacyGate = "policy_engine"
\t\tstartRequest.LegacyReason = decision.Reason
\t\tif tx != nil {
\t\t\t_ = tx.Rollback()
\t\t\ttx = nil
\t\t}
\t\tif enforceErr := s.enforceRegistryRequest(ctx, startRequest); enforceErr != nil {
\t\t\treturn Process{}, enforceErr
\t\t}
\t\treturn Process{}, fmt.Errorf("workflow start denied: %s", decision.Reason)
\t}
\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{
\t\tSubjectID: participantID, OperationID: "workflow.start", ObjectType: "workflow", ObjectID: workflowID,
\t\tResource: resource, Attributes: attrs,
\t\tOrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,
\t\tPolicyGraphID: policyID, PolicyVersion: policyVersion,
\t})
\tstartRequest.LegacyOutcome, startRequest.LegacyGate, startRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
\tif iacErr != nil {
\t\tif tx != nil {
\t\t\t_ = tx.Rollback()
\t\t\ttx = nil
\t\t}
\t\tif enforceErr := s.enforceRegistryRequest(ctx, startRequest); enforceErr != nil {
\t\t\treturn Process{}, enforceErr
\t\t}
\t\treturn Process{}, iacErr
\t}
'''
new = '''\tif !decision.Allowed {
\t\tstartRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
\t\tstartRequest.LegacyGate = "policy_engine"
\t\tstartRequest.LegacyReason = decision.Reason
\t} else {
\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{
\t\t\tSubjectID: participantID, OperationID: "workflow.start", ObjectType: "workflow", ObjectID: workflowID,
\t\t\tResource: resource, Attributes: attrs,
\t\t\tOrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,
\t\t\tPolicyGraphID: policyID, PolicyVersion: policyVersion,
\t\t})
\t\tstartRequest.LegacyOutcome, startRequest.LegacyGate, startRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
\t}
'''
staged[p] = replace_once(staged[p], p, old, new)

# Reauthorization is also Registry-authoritative; the old PolicyEngine/IAC
# result is retained in the append-only parity observation only.
old = '''\tif !decision.Allowed {
\t\treauthRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
\t\treauthRequest.LegacyGate = "policy_engine"
\t\treauthRequest.LegacyReason = decision.Reason
\t\tif tx != nil {
\t\t\t_ = tx.Rollback()
\t\t\ttx = nil
\t\t}
\t\tif enforceErr := s.enforceRegistryRequest(ctx, reauthRequest); enforceErr != nil {
\t\t\treturn Process{}, enforceErr
\t\t}
\t\treturn Process{}, fmt.Errorf("process policy reauthorization denied: %s", decision.Reason)
\t}
\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{SubjectID: participantID, OperationID: "process.policy.reauthorize", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: reauthAttrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion})
\treauthRequest.LegacyOutcome, reauthRequest.LegacyGate, reauthRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
\tif iacErr != nil {
\t\tif tx != nil {
\t\t\t_ = tx.Rollback()
\t\t\ttx = nil
\t\t}
\t\tif enforceErr := s.enforceRegistryRequest(ctx, reauthRequest); enforceErr != nil {
\t\t\treturn Process{}, enforceErr
\t\t}
\t\treturn Process{}, iacErr
\t}
'''
new = '''\tif !decision.Allowed {
\t\treauthRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
\t\treauthRequest.LegacyGate = "policy_engine"
\t\treauthRequest.LegacyReason = decision.Reason
\t} else {
\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{SubjectID: participantID, OperationID: "process.policy.reauthorize", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: reauthAttrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion})
\t\treauthRequest.LegacyOutcome, reauthRequest.LegacyGate, reauthRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
\t}
'''
staged[p] = replace_once(staged[p], p, old, new)

# 3) Dispatch's trusted assignment->execution transition must also be evaluated
# by the Registry. It is not a bypass around universal authorization.
staged[p] = replace_once(staged[p], p,
'''func (s *GraphStore) AdvanceProcessWithAuthority(ctx context.Context, processID, participantID, command string, contextPatch map[string]any) (Process, error) {
\treturn s.advanceProcessWithAuthority(ctx, processID, participantID, command, contextPatch, false)
}''',
'''func (s *GraphStore) AdvanceProcessWithAuthority(ctx context.Context, processID, participantID, command string, contextPatch map[string]any, authorizationAttributes ...map[string]any) (Process, error) {
\treturn s.advanceProcessWithAuthority(ctx, processID, participantID, command, contextPatch, false, authorizationAttributes...)
}''')
staged[p] = replace_func(staged[p], p, "func (s *GraphStore) advanceProcessWithAuthority(", r'''func (s *GraphStore) advanceProcessWithAuthority(ctx context.Context, processID, participantID, command string, contextPatch map[string]any, dispatchInternal bool, authorizationAttributes ...map[string]any) (Process, error) {
	p, err := s.GetProcess(ctx, processID)
	if err != nil {
		return Process{}, err
	}
	if command == "workflow.advance" && p.CurrentNode == "assignment" {
		if !dispatchInternal {
			return Process{}, fmt.Errorf("workflow.advance from assignment to execution is reserved for an explicitly started assignment dispatch")
		}
		var active bool
		err = s.DB.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1
			FROM public.governance_assignments a
			JOIN public.governance_assignment_dispatch d ON d.assignment_id=a.id
			WHERE a.process_id=$1::uuid
			  AND a.started_at IS NOT NULL
			  AND d.status='processing'
		)`, processID).Scan(&active)
		if err != nil {
			return Process{}, fmt.Errorf("verify active assignment dispatch before execution stage: %w", err)
		}
		if !active {
			return Process{}, fmt.Errorf("Governance Process cannot enter execution without an explicitly started assignment dispatch")
		}
	}
	if p.OrganizationGraphID == "" || p.PolicyGraphID == "" {
		return Process{}, fmt.Errorf("process has no pinned authority graph versions; legacy process cannot be advanced through Authority Engine")
	}
	orgDoc, _, err := s.Get(ctx, GraphOrganization, p.OrganizationGraphID, p.OrganizationVersion)
	if err != nil {
		return Process{}, err
	}
	policyDoc, _, err := s.Get(ctx, GraphPolicy, p.PolicyGraphID, p.PolicyVersion)
	if err != nil {
		return Process{}, err
	}
	var org OrganizationGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return Process{}, err
	}
	var policy PolicyGraph
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return Process{}, err
	}
	resource := "workflow." + p.GraphID
	principal, err := (AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)
	if err != nil {
		return Process{}, fmt.Errorf("resolve process actor: %w", err)
	}
	attributes := map[string]any{}
	for _, extra := range authorizationAttributes {
		for key, value := range extra {
			if strings.TrimSpace(key) != "" {
				attributes[key] = value
			}
		}
	}
	attributes["process_id"] = processID
	attributes["workflow_id"] = p.GraphID
	attributes["dispatch_internal"] = dispatchInternal
	// Both participant and Dispatch-owned transitions are subject to the same
	// Registry decision. Dispatch ownership is a server-resolved context fact.
	return s.advanceProcess(ctx, processID, command, principal, policy, resource, attributes, contextPatch, true)
}''')

# 4) Add a first-class command contract for schedule-slot creation.
p = "internal/governance/registry.go"
staged[p] = replace_once(staged[p], p,
'''\t\t{ID: "assignment.start", Description: "Release an acknowledged assignment to its registered executor"},''',
'''\t\t{ID: "assignment.start", Description: "Release an acknowledged assignment to its registered executor"},
\t\t{ID: "assignment.schedule.create", Description: "Create a schedule slot for an active assignment"},''')

# 5) Schedule-slot mutation is authorized against the assignment's pinned process
# before mutation, then its process binding is rechecked under the row lock.
p = "internal/governance/assignments.go"
staged[p] = replace_func(staged[p], p, "func (s *GraphStore) CreateAssignmentScheduleSlot(", r'''func (s *GraphStore) CreateAssignmentScheduleSlot(ctx context.Context, assignmentID, participantID, actorID string, startsAt time.Time, durationMinutes int, mode string) (AssignmentScheduleSlot, error) {
	if s == nil || s.DB == nil {
		return AssignmentScheduleSlot{}, fmt.Errorf("governance database is not configured")
	}
	if strings.TrimSpace(participantID) == "" || strings.TrimSpace(actorID) == "" {
		return AssignmentScheduleSlot{}, fmt.Errorf("participant and actor are required")
	}
	if durationMinutes < 1 || durationMinutes > 1440 {
		return AssignmentScheduleSlot{}, fmt.Errorf("duration_minutes must be between 1 and 1440")
	}
	if startsAt.IsZero() {
		return AssignmentScheduleSlot{}, fmt.Errorf("starts_at is required")
	}
	if mode != "fixed" && mode != "recommended" {
		return AssignmentScheduleSlot{}, fmt.Errorf("schedule_mode must be fixed or recommended")
	}
	var authorizedProcessID string
	if err := s.DB.QueryRowContext(ctx, `SELECT process_id::text FROM public.governance_assignments WHERE id=$1::uuid`, assignmentID).Scan(&authorizedProcessID); errors.Is(err, sql.ErrNoRows) {
		return AssignmentScheduleSlot{}, ErrAssignmentNotFound
	} else if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	process, err := s.GetProcess(ctx, authorizedProcessID)
	if err != nil {
		return AssignmentScheduleSlot{}, fmt.Errorf("load pinned process for assignment schedule authorization: %w", err)
	}
	if process.OrganizationGraphID == "" || process.PolicyGraphID == "" || process.OrganizationVersion < 1 || process.PolicyVersion < 1 {
		return AssignmentScheduleSlot{}, fmt.Errorf("assignment schedule requires a process with pinned Organization and Policy graphs")
	}
	attrs := map[string]any{
		"process_id": process.ID, "assignment_id": assignmentID, "participant_id": participantID,
		"starts_at": startsAt.UTC().Format(time.RFC3339Nano), "duration_minutes": durationMinutes, "schedule_mode": mode,
	}
	request := GovernanceRegistryAuthorizationRequest{
		ActorID: actorID, Process: process, Operation: "assignment.schedule.create",
		Resource: "assignment." + assignmentID, TargetID: participantID,
		LegacyOutcome: GovernanceAuthorizationNotComparable, LegacyGate: "no_legacy_schedule_authorizer",
		Attributes: attrs,
	}
	if err := s.enforceRegistryRequest(ctx, request); err != nil {
		return AssignmentScheduleSlot{}, err
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	defer tx.Rollback()
	var assignedTo, status, currentProcessID string
	if err = tx.QueryRowContext(ctx, `SELECT assigned_to,status,process_id::text FROM public.governance_assignments WHERE id=$1::uuid FOR UPDATE`, assignmentID).Scan(&assignedTo, &status, &currentProcessID); errors.Is(err, sql.ErrNoRows) {
		return AssignmentScheduleSlot{}, ErrAssignmentNotFound
	} else if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	if currentProcessID != authorizedProcessID {
		return AssignmentScheduleSlot{}, fmt.Errorf("assignment process changed during schedule authorization; retry")
	}
	if assignedTo != participantID {
		return AssignmentScheduleSlot{}, fmt.Errorf("assignment does not belong to this participant")
	}
	if status == "completed" || status == "cancelled" {
		return AssignmentScheduleSlot{}, fmt.Errorf("closed assignment cannot be scheduled")
	}
	var slot AssignmentScheduleSlot
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_assignment_schedule_slots(assignment_id,starts_at,duration_minutes,schedule_mode,created_by) VALUES($1::uuid,$2,$3,$4,$5) RETURNING id::text,assignment_id::text,starts_at,duration_minutes,schedule_mode`, assignmentID, startsAt, durationMinutes, mode, actorID).Scan(&slot.ID, &slot.AssignmentID, &slot.StartsAt, &slot.DurationMinutes, &slot.ScheduleMode)
	if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	payload, _ := json.Marshal(map[string]any{"starts_at": startsAt, "duration_minutes": durationMinutes, "schedule_mode": mode})
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_schedule_events(assignment_id,slot_id,event_type,actor_id,payload) VALUES($1::uuid,$2::uuid,'slot_created',$3,$4::jsonb)`, assignmentID, slot.ID, actorID, string(payload)); err != nil {
		return AssignmentScheduleSlot{}, err
	}
	if err = tx.Commit(); err != nil {
		return AssignmentScheduleSlot{}, err
	}
	return slot, nil
}''')

# 6) Universal AuthorizationService support for processless interactions. The
# process-bound path continues to use the process-pinned resolvers.
p = "internal/ai/governance_process_authorization.go"
insert = r'''
type governanceInteractionRef struct {
	OrganizationGraphID string `json:"organization_graph_id"`
	OrganizationVersion int    `json:"organization_version"`
	PolicyGraphID       string `json:"policy_graph_id"`
	PolicyVersion       int    `json:"policy_version"`
	Resource            string `json:"resource"`
	TargetID            string `json:"target_id"`
}

func (a *governanceProcessReadAuthorizer) authorizeProcesslessInteraction(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
	if a == nil || a.service == nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("Governance AuthorizationService is unavailable")
	}
	p := request.Process
	if strings.TrimSpace(request.ActorID) == "" || strings.TrimSpace(request.TargetID) == "" ||
		strings.TrimSpace(p.OrganizationGraphID) == "" || p.OrganizationVersion < 1 ||
		strings.TrimSpace(p.PolicyGraphID) == "" || p.PolicyVersion < 1 || request.Resource != "interaction.*" {
		return governance.GovernanceRegistryAuthorizationDecision{}, errors.New("processless Governance interaction requires trusted actor, target and complete published graph pins")
	}
	requestID := strings.TrimSpace(request.RequestID)
	if requestID == "" {
		requestID = fmt.Sprintf("governance:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
	}
	ref := governanceInteractionRef{
		OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion,
		PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion,
		Resource: request.Resource, TargetID: request.TargetID,
	}
	refRaw, err := json.Marshal(ref)
	if err != nil {
		return governance.GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("encode trusted Governance interaction references: %w", err)
	}
	service := *a.service
	service.SubjectResolver = governanceInteractionSubjectResolver{db: a.service.DB}
	service.ResourceResolver = governanceInteractionResourceResolver{db: a.service.DB}
	result, err := service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: "governance_participant", ID: request.ActorID, Caller: "governance.runtime", RequestID: requestID,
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
	if r.db == nil || principal.Kind != "governance_participant" {
		return policy.AuthorizationSubject{}, errors.New("invalid Governance interaction subject resolver context")
	}
	var ref governanceInteractionRef
	if err := json.Unmarshal([]byte(raw), &ref); err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("decode Governance interaction subject reference: %w", err)
	}
	if ref.OrganizationGraphID == "" || ref.OrganizationVersion < 1 || ref.PolicyGraphID == "" || ref.PolicyVersion < 1 || ref.Resource != "interaction.*" || ref.TargetID == "" {
		return policy.AuthorizationSubject{}, errors.New("Governance interaction subject reference has incomplete pins")
	}
	store := governance.NewGraphStore(r.db)
	doc, status, err := store.Get(ctx, governance.GraphOrganization, ref.OrganizationGraphID, ref.OrganizationVersion)
	if err != nil || status != "published" {
		if err != nil { return policy.AuthorizationSubject{}, fmt.Errorf("load interaction Organization Graph: %w", err) }
		return policy.AuthorizationSubject{}, errors.New("interaction Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(doc.Definition, &org); err != nil { return policy.AuthorizationSubject{}, err }
	resolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, ref.Resource)
	if err != nil { return policy.AuthorizationSubject{}, fmt.Errorf("resolve interaction actor from Organization Graph: %w", err) }
	kind := ""
	for _, participant := range org.Participants { if participant.ID == principal.ID { kind = participant.Kind; break } }
	if kind == "" { return policy.AuthorizationSubject{}, errors.New("interaction actor has no participant kind") }
	attrs := map[string]any{
		"subject.role.any": true,
		"subject.governance.organization_graph.id": ref.OrganizationGraphID,
		"subject.governance.organization_graph.version": ref.OrganizationVersion,
		"subject.governance.policy_graph.id": ref.PolicyGraphID,
		"subject.governance.policy_graph.version": ref.PolicyVersion,
	}
	for _, role := range org.Roles { attrs["subject.role."+role.ID] = false }
	for _, roleID := range resolved.Roles { attrs["subject.role."+roleID] = true }
	return policy.AuthorizationSubject{Kind: kind, ID: principal.ID, Attributes: attrs}, nil
}

type governanceInteractionResourceResolver struct{ db *sql.DB }

func (r governanceInteractionResourceResolver) ResolveAuthorizationResource(ctx context.Context, _ policy.AuthorizationPrincipal, subject policy.AuthorizationSubject, raw string) (policy.AuthorizationResource, error) {
	if r.db == nil { return policy.AuthorizationResource{}, errors.New("Governance interaction resource database is unavailable") }
	var ref governanceInteractionRef
	if err := json.Unmarshal([]byte(raw), &ref); err != nil { return policy.AuthorizationResource{}, fmt.Errorf("decode Governance interaction resource reference: %w", err) }
	if ref.OrganizationGraphID == "" || ref.OrganizationVersion < 1 || ref.PolicyGraphID == "" || ref.PolicyVersion < 1 || ref.Resource != "interaction.*" || ref.TargetID == "" {
		return policy.AuthorizationResource{}, errors.New("Governance interaction resource reference has incomplete pins")
	}
	if subject.Attributes["subject.governance.organization_graph.id"] != ref.OrganizationGraphID || subject.Attributes["subject.governance.organization_graph.version"] != ref.OrganizationVersion ||
		subject.Attributes["subject.governance.policy_graph.id"] != ref.PolicyGraphID || subject.Attributes["subject.governance.policy_graph.version"] != ref.PolicyVersion {
		return policy.AuthorizationResource{}, errors.New("Governance interaction subject/resource graph pins do not match")
	}
	store := governance.NewGraphStore(r.db)
	orgDoc, orgStatus, err := store.Get(ctx, governance.GraphOrganization, ref.OrganizationGraphID, ref.OrganizationVersion)
	if err != nil || orgStatus != "published" {
		if err != nil { return policy.AuthorizationResource{}, fmt.Errorf("load interaction Organization Graph: %w", err) }
		return policy.AuthorizationResource{}, errors.New("interaction Organization Graph is not published")
	}
	if _, status, err := store.Get(ctx, governance.GraphPolicy, ref.PolicyGraphID, ref.PolicyVersion); err != nil || status != "published" {
		if err != nil { return policy.AuthorizationResource{}, fmt.Errorf("load interaction Policy Graph: %w", err) }
		return policy.AuthorizationResource{}, errors.New("interaction Policy Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil { return policy.AuthorizationResource{}, err }
	target, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, ref.TargetID, ref.Resource)
	if err != nil { return policy.AuthorizationResource{}, fmt.Errorf("resolve interaction target from Organization Graph: %w", err) }
	targetKind := ""
	for _, participant := range org.Participants { if participant.ID == ref.TargetID { targetKind = participant.Kind; break } }
	if targetKind == "" { return policy.AuthorizationResource{}, errors.New("interaction target has no participant kind") }
	attrs := map[string]any{
		"resource.matches.*": true,
		"resource.matches.interaction.*": true,
		"resource.policy_graph.id": ref.PolicyGraphID,
		"resource.policy_graph.version": ref.PolicyVersion,
		"resource.organization_graph.id": ref.OrganizationGraphID,
		"resource.organization_graph.version": ref.OrganizationVersion,
		"resource.target.kind": targetKind,
	}
	for _, role := range org.Roles { attrs["resource.target.role."+role.ID] = false }
	for _, roleID := range target.Roles { attrs["resource.target.role."+roleID] = true }
	for _, pattern := range []string{"workflow.*", "process.*", "interaction.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {
		attrs["resource.matches."+pattern] = governanceResourceMatches(pattern, ref.Resource)
	}
	return policy.AuthorizationResource{Type: "governance_interaction", ID: ref.TargetID, Attributes: attrs}, nil
}
'''
marker = "type governanceProcessSubjectResolver struct{ db *sql.DB }"
if staged[p].count(marker) != 1:
    raise RuntimeError(f"{p}: cannot find insertion point for interaction resolvers")
staged[p] = staged[p].replace(marker, insert + "\n" + marker, 1)
staged[p] = replace_once(staged[p], p,
'''func (a *governanceProcessReadAuthorizer) AuthorizeGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
\tif request.Operation == "workflow.start" && strings.TrimSpace(request.Process.ID) == "" {
\t\treturn a.authorizeWorkflowStart(ctx, request)
\t}''',
'''func (a *governanceProcessReadAuthorizer) AuthorizeGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {
\tif request.Operation == "workflow.start" && strings.TrimSpace(request.Process.ID) == "" {
\t\treturn a.authorizeWorkflowStart(ctx, request)
\t}
\tif strings.TrimSpace(request.Process.ID) == "" && strings.HasPrefix(request.Operation, "governance.") {
\t\treturn a.authorizeProcesslessInteraction(ctx, request)
\t}'''.replace('\\t','\t'))
# Process-bound resource matching must recognize interaction resource namespaces.
old_patterns = '''for _, pattern := range []string{"workflow.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {'''
new_patterns = '''for _, pattern := range []string{"workflow.*", "process.*", "interaction.*", "assignment.*", "directive.*", "code.*", "code.sanction.*", "code.violation.*", "department.*", "department.administrative_apparatus", "department.methodology", "department.profile_block", "department.regime_control", "organization.*", "participant.*", "uncodified.violation.*", "owner"} {'''
resolver_start = staged[p].find("func (r governanceProcessResourceResolver) ResolveAuthorizationResource(")
if resolver_start < 0:
    raise RuntimeError(f"{p}: process resource resolver not found")
resolver_end = staged[p].find("\nfunc ", resolver_start + 1)
if resolver_end < 0:
    resolver_end = len(staged[p])
resolver_block = staged[p][resolver_start:resolver_end]
if old_patterns in resolver_block:
    resolver_block = resolver_block.replace(old_patterns, new_patterns, 1)
elif new_patterns not in resolver_block:
    raise RuntimeError(f"{p}: process resource matcher pattern list not found inside resolver")
staged[p] = staged[p][:resolver_start] + resolver_block + staged[p][resolver_end:]

# 7) Replace interaction authorization's legacy PolicyEngine/IAC veto with one
# Registry decision. This helper is shared by create/send and request lifecycle.
p = "internal/ai/governance_interactions.go"
staged[p] = replace_func(staged[p], p, "func (g *GovernanceRuntime) interactionAuthority(", r'''func (g *GovernanceRuntime) interactionAuthority(ctx context.Context, actor, recipient, processID, command string, attrs map[string]any) (string, int, string, int, error) {
	var process governance.Process
	var orgRef, policyRef governance.GraphReference
	if strings.TrimSpace(processID) != "" {
		p, err := g.Store.GetProcess(ctx, processID)
		if err != nil {
			return "", 0, "", 0, err
		}
		if p.OrganizationGraphID == "" || p.PolicyGraphID == "" || p.OrganizationVersion < 1 || p.PolicyVersion < 1 {
			return "", 0, "", 0, fmt.Errorf("process has no pinned Organization/Policy graphs")
		}
		process = p
		orgRef = governance.GraphReference{GraphID: p.OrganizationGraphID, Version: p.OrganizationVersion}
		policyRef = governance.GraphReference{GraphID: p.PolicyGraphID, Version: p.PolicyVersion}
	} else {
		if err := g.Selection.Validate(); err != nil {
			return "", 0, "", 0, fmt.Errorf("active Governance graph selection is invalid: %w", err)
		}
		orgRef, policyRef = g.Selection.Organization, g.Selection.Policy
		process = governance.Process{
			GraphType: governance.GraphWorkflow, GraphID: g.Selection.Workflow.GraphID, GraphVersion: g.Selection.Workflow.Version,
			OrganizationGraphID: orgRef.GraphID, OrganizationVersion: orgRef.Version,
			PolicyGraphID: policyRef.GraphID, PolicyVersion: policyRef.Version,
		}
	}
	if attrs == nil {
		attrs = map[string]any{}
	}
	attrs["recipient_id"] = recipient
	attrs["process_id"] = strings.TrimSpace(processID)
	if err := g.authorizeGovernanceInteraction(ctx, actor, recipient, process, command, attrs); err != nil {
		return "", 0, "", 0, err
	}
	return orgRef.GraphID, orgRef.Version, policyRef.GraphID, policyRef.Version, nil
}

func (g *GovernanceRuntime) authorizeGovernanceInteraction(ctx context.Context, actor, recipient string, process governance.Process, command string, attrs map[string]any) error {
	if g == nil || g.Store == nil || g.ProcessReadAuthorization == nil {
		return fmt.Errorf("Governance Registry AuthorizationService is unavailable")
	}
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(recipient) == "" {
		return fmt.Errorf("trusted Governance actor and recipient are required")
	}
	if process.OrganizationGraphID == "" || process.PolicyGraphID == "" || process.OrganizationVersion < 1 || process.PolicyVersion < 1 {
		return fmt.Errorf("Governance interaction requires pinned Organization and Policy graphs")
	}
	if attrs == nil {
		attrs = map[string]any{}
	}
	attrs["recipient_id"] = recipient
	request := governance.GovernanceRegistryAuthorizationRequest{
		ActorID: actor, Process: process, Operation: command, Resource: interactionResource(process.ID), TargetID: recipient,
		LegacyOutcome: governance.GovernanceAuthorizationNotComparable,
		LegacyGate: "legacy_interaction_authority_retired", Attributes: attrs,
	}
	decision, registryErr := g.ProcessReadAuthorization.AuthorizeGovernanceOperation(ctx, request)
	if err := g.Store.ObserveRegistryDecision(ctx, request, decision, registryErr); err != nil {
		return fmt.Errorf("persist Governance interaction Registry decision: %w", err)
	}
	return governanceRegistryEnforcementError(decision, nil)
}''')

# The old process-bound and processless interaction checks are now one Registry
# authorization path; preserve graph pins and fail closed on stale process pins.
p = "internal/ai/governance_interaction_requests.go"
staged[p] = replace_func(staged[p], p, "func (g *GovernanceRuntime) authorizePinnedGovernanceInteraction(", r'''func (g *GovernanceRuntime) authorizePinnedGovernanceInteraction(ctx context.Context, actor, recipient, orgID string, orgVersion int, policyID string, policyVersion int, processID, command string, attrs map[string]any) error {
	if g == nil || g.Store == nil || g.ProcessReadAuthorization == nil {
		return fmt.Errorf("Governance Registry AuthorizationService is unavailable")
	}
	var process governance.Process
	if strings.TrimSpace(processID) != "" {
		p, err := g.Store.GetProcess(ctx, processID)
		if err != nil {
			return err
		}
		if p.OrganizationGraphID != orgID || p.OrganizationVersion != orgVersion || p.PolicyGraphID != policyID || p.PolicyVersion != policyVersion {
			return fmt.Errorf("interaction graph pins no longer match the process-pinned authority")
		}
		process = p
	} else {
		process = governance.Process{
			GraphType: governance.GraphWorkflow,
			OrganizationGraphID: orgID, OrganizationVersion: orgVersion,
			PolicyGraphID: policyID, PolicyVersion: policyVersion,
		}
	}
	return g.authorizeGovernanceInteraction(ctx, actor, recipient, process, command, attrs)
}''')

# All exact replacements are staged in memory before writing, so a mismatch
# leaves the working tree untouched.
for name, data in staged.items():
    (ROOT / name).write_text(data, encoding="utf-8", newline="\n")

print("Stage 6.7 Registry cutover v2 applied.")
print("Changed: store.go, authority_store.go, registry.go, assignments.go,")
print("         governance_process_authorization.go, governance_interactions.go,")
print("         governance_interaction_requests.go")
print("Legacy public process entry points now delegate to pinned Registry paths.")
print("Dispatch, assignment schedule slots, and Governance interactions are Registry-enforced.")
print("No database rows, graph versions, process pins, audit history, or conversation authorization were changed.")
