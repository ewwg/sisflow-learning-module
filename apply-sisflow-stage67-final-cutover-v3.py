#!/usr/bin/env python3
"""Stage 6.7 consolidated Registry cutover and policy v18 migration.

Applies only to the post-Stage-6.7 source snapshot containing the interaction
reply Registry + RequestID fixes. Existing graph versions, process pins, audit
rows, and interaction history are never rewritten.
"""
from __future__ import annotations
import json
import re
import sys
from pathlib import Path

ROOT = Path.cwd()
STAGED: dict[str, str] = {}

def read(rel: str) -> str:
    if rel in STAGED:
        return STAGED[rel]
    p = ROOT / rel
    if not p.is_file():
        raise RuntimeError(f"required file is missing: {rel}")
    return p.read_text(encoding="utf-8")

def write(rel: str, content: str) -> None:
    STAGED[rel] = content

def replace_once(text: str, old: str, new: str, label: str) -> str:
    n = text.count(old)
    if n != 1:
        raise RuntimeError(f"{label}: expected exactly one anchor, found {n}")
    return text.replace(old, new, 1)

def replace_in_func(text: str, func_sig: str, next_sig: str, old: str, new: str, label: str) -> str:
    start = text.find(func_sig)
    if start < 0:
        raise RuntimeError(f"{label}: function start not found")
    end = text.find(next_sig, start + len(func_sig))
    if end < 0:
        raise RuntimeError(f"{label}: function end marker not found")
    block = text[start:end]
    block = replace_once(block, old, new, label)
    return text[:start] + block + text[end:]

# Verify this is the exact post-reply-fix working tree expected by this patch.
worker = read("internal/ai/governance_interaction_worker.go")
if "authorizePinnedGovernanceInteraction" not in worker:
    raise RuntimeError("interaction reply Registry patch is missing; apply it before this patch")
interactions = read("internal/ai/governance_interactions.go")
if "governanceProcessAuthorizationSequence.Add(1)" not in interactions:
    raise RuntimeError("processless interaction RequestID fix is missing; apply it before this patch")
if (ROOT / "governance/examples/v1/policy-v18.example.json").exists():
    raise RuntimeError("policy-v18.example.json already exists; refusing to overwrite")
if (ROOT / "db/migrations/20261226_01_governance_policy_registry_v4.sql").exists():
    raise RuntimeError("Registry v4 migration already exists; refusing to overwrite")

# 1. Register the missing runtime Governance operations.
p = "internal/governance/registry.go"
s = read(p)
s = replace_once(s,
    '\t\t{ID: "assignment.schedule.create", Description: "Create a schedule slot for an active assignment"},\n',
    '\t\t{ID: "assignment.schedule.create", Description: "Create a schedule slot for an active assignment"},\n'
    '\t\t{ID: "assignment.read", Description: "Read assignments addressed to the authenticated participant"},\n',
    "register assignment.read")
s = replace_once(s,
    '\t\t{ID: "governance.consultation.open", Description: "Open a consultation with another governance participant"},\n',
    '\t\t{ID: "governance.consultation.open", Description: "Open a consultation with another governance participant"},\n'
    '\t\t{ID: "governance.interactions.read", Description: "Read Governance interactions involving the authenticated participant"},\n'
    '\t\t{ID: "governance.request.close", Description: "Close a completed Governance request created by the authenticated participant"},\n',
    "register interaction read and request close")
write(p, s)

# 2. Add the trusted same-subject fact used by assignment read/schedule and interaction read.
p = "internal/ai/governance_process_authorization.go"
s = read(p)
s = replace_once(s,
    'if r.db == nil || principal.Kind != "governance_participant" {\n\t\treturn policy.AuthorizationSubject{}, errors.New("invalid Governance workflow starter resolver context")\n\t}',
    'if r.db == nil || (principal.Kind != "governance_participant" && principal.Kind != "governance_local_user") {\n\t\treturn policy.AuthorizationSubject{}, errors.New("invalid Governance workflow starter resolver context")\n\t}',
    "allow local-user prestart principal")
# Insert local-user branch after published Organization Graph has been decoded.
s = replace_once(s,
    '\tvar org governance.OrganizationGraph\n\tif err := json.Unmarshal(orgDoc.Definition, &org); err != nil {\n\t\treturn policy.AuthorizationSubject{}, err\n\t}\n\tresolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, "workflow."+pin.WorkflowID)',
    '\tvar org governance.OrganizationGraph\n\tif err := json.Unmarshal(orgDoc.Definition, &org); err != nil {\n\t\treturn policy.AuthorizationSubject{}, err\n\t}\n\tif principal.Kind == "governance_local_user" {\n\t\tif principal.ID != "local-user" {\n\t\t\treturn policy.AuthorizationSubject{}, errors.New("invalid trusted local Governance principal")\n\t\t}\n\t\treturn policy.AuthorizationSubject{Kind: "service", ID: principal.ID, Attributes: map[string]any{\n\t\t\t"subject.role.any": true, "subject.role.owner-superuser": true,\n\t\t\t"subject.governance.organization_graph.id": pin.OrganizationGraphID,\n\t\t\t"subject.governance.organization_graph.version": pin.OrganizationVersion,\n\t\t\t"subject.governance.policy_graph.id": pin.PolicyGraphID,\n\t\t\t"subject.governance.policy_graph.version": pin.PolicyVersion,\n\t\t}}, nil\n\t}\n\tresolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, "workflow."+pin.WorkflowID)',
    "resolve local-user workflow.start subject")
# Process-bound Registry subject supports the trusted local-user separately from participants.
s = replace_once(s,
    'if r.db == nil || principal.Kind != "governance_participant" {\n\t\treturn policy.AuthorizationSubject{}, errors.New("invalid Governance participant resolver context")\n\t}',
    'if r.db == nil || (principal.Kind != "governance_participant" && principal.Kind != "governance_local_user") {\n\t\treturn policy.AuthorizationSubject{}, errors.New("invalid Governance participant resolver context")\n\t}',
    "allow local-user process subject")
s = replace_once(s,
    '\tvar org governance.OrganizationGraph\n\tif err := json.Unmarshal(orgDoc.Definition, &org); err != nil {\n\t\treturn policy.AuthorizationSubject{}, fmt.Errorf("decode process-pinned Organization Graph: %w", err)\n\t}\n\tresource := "workflow." + process.GraphID',
    '\tvar org governance.OrganizationGraph\n\tif err := json.Unmarshal(orgDoc.Definition, &org); err != nil {\n\t\treturn policy.AuthorizationSubject{}, fmt.Errorf("decode process-pinned Organization Graph: %w", err)\n\t}\n\tif principal.Kind == "governance_local_user" {\n\t\tif principal.ID != "local-user" { return policy.AuthorizationSubject{}, errors.New("invalid trusted local Governance principal") }\n\t\treturn policy.AuthorizationSubject{Kind: "service", ID: principal.ID, Attributes: map[string]any{\n\t\t\t"subject.role.any": true, "subject.role.owner-superuser": true,\n\t\t\t"subject.governance.process_id": process.ID,\n\t\t\t"subject.governance.organization_graph.id": process.OrganizationGraphID,\n\t\t\t"subject.governance.organization_graph.version": process.OrganizationVersion,\n\t\t\t"subject.governance.policy_graph.id": process.PolicyGraphID,\n\t\t\t"subject.governance.policy_graph.version": process.PolicyVersion,\n\t\t}}, nil\n\t}\n\tresource := "workflow." + process.GraphID',
    "resolve local-user process subject")
# Principal kind helper used for all Registry AuthorizationService calls.
s = replace_once(s,
    'func (a *governanceProcessReadAuthorizer) authorizeWorkflowStart(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {',
    'func governanceAuthorizationPrincipalKind(actorID string) string {\n\tif strings.TrimSpace(actorID) == "local-user" {\n\t\treturn "governance_local_user"\n\t}\n\treturn "governance_participant"\n}\n\nfunc (a *governanceProcessReadAuthorizer) authorizeWorkflowStart(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {',
    "add principal-kind resolver")
s = replace_in_func(s,
    'func (a *governanceProcessReadAuthorizer) authorizeOperationResultWithPolicyPin(',
    'func (a *governanceProcessReadAuthorizer) authorizeWorkflowStart(',
    'Kind: "governance_participant", ID: actor, Caller: "governance.runtime", RequestID: requestID,',
    'Kind: governanceAuthorizationPrincipalKind(actor), ID: actor, Caller: "governance.runtime", RequestID: requestID,',
    "use trusted principal kind for process operations")
s = replace_in_func(s,
    'func (a *governanceProcessReadAuthorizer) authorizeWorkflowStart(',
    'func (a *governanceProcessReadAuthorizer) AuthorizeGovernanceOperation(',
    'Kind: "governance_participant", ID: actor, Caller: "governance.runtime", RequestID: requestID,',
    'Kind: governanceAuthorizationPrincipalKind(actor), ID: actor, Caller: "governance.runtime", RequestID: requestID,',
    "use trusted principal kind for workflow.start")
s = replace_once(s,
    'if strings.TrimSpace(request.Process.ID) == "" && strings.HasPrefix(request.Operation, "governance.") {\n\t\treturn a.authorizeProcesslessInteraction(ctx, request)\n\t}',
    'if strings.TrimSpace(request.Process.ID) == "" && (strings.HasPrefix(request.Operation, "governance.") || request.Operation == "assignment.read") {\n\t\treturn a.authorizeProcesslessGovernanceOperation(ctx, request)\n\t}',
    "route processless assignment.read")
s = replace_once(s,
    'Kind: "governance_participant", ID: request.ActorID, Caller: "governance.runtime", RequestID: requestID,',
    'Kind: governanceAuthorizationPrincipalKind(request.ActorID), ID: request.ActorID, Caller: "governance.runtime", RequestID: requestID,',
    "use trusted principal kind for processless operations")
# Generalize processless subject resolver for trusted local-user.
s = replace_once(s,
    'if r.db == nil || principal.Kind != "governance_participant" {\n\t\treturn policy.AuthorizationSubject{}, errors.New("invalid Governance interaction subject resolver context")\n\t}',
    'if r.db == nil || (principal.Kind != "governance_participant" && principal.Kind != "governance_local_user") {\n\t\treturn policy.AuthorizationSubject{}, errors.New("invalid Governance interaction subject resolver context")\n\t}',
    "allow local-user processless subject")
s = replace_once(s,
    '\tvar org governance.OrganizationGraph\n\tif err := json.Unmarshal(doc.Definition, &org); err != nil {\n\t\treturn policy.AuthorizationSubject{}, err\n\t}\n\tresolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, ref.Resource)',
    '\tvar org governance.OrganizationGraph\n\tif err := json.Unmarshal(doc.Definition, &org); err != nil {\n\t\treturn policy.AuthorizationSubject{}, err\n\t}\n\tif principal.Kind == "governance_local_user" {\n\t\tif principal.ID != "local-user" {\n\t\t\treturn policy.AuthorizationSubject{}, errors.New("invalid trusted local Governance principal")\n\t\t}\n\t\treturn policy.AuthorizationSubject{Kind: "service", ID: principal.ID, Attributes: map[string]any{\n\t\t\t"subject.role.any": true, "subject.role.owner-superuser": true,\n\t\t\t"subject.governance.organization_graph.id": ref.OrganizationGraphID,\n\t\t\t"subject.governance.organization_graph.version": ref.OrganizationVersion,\n\t\t\t"subject.governance.policy_graph.id": ref.PolicyGraphID,\n\t\t\t"subject.governance.policy_graph.version": ref.PolicyVersion,\n\t\t}}, nil\n\t}\n\tresolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, ref.Resource)',
    "resolve local-user processless subject")
# Allow processless assignment collection resource and add target-is-subject fact.
old_resource_guard = 'if ref.OrganizationGraphID == "" || ref.OrganizationVersion < 1 || ref.PolicyGraphID == "" || ref.PolicyVersion < 1 || ref.Resource != "interaction.*" || ref.TargetID == "" {'
new_resource_guard = 'if ref.OrganizationGraphID == "" || ref.OrganizationVersion < 1 || ref.PolicyGraphID == "" || ref.PolicyVersion < 1 || (ref.Resource != "interaction.*" && ref.Resource != "assignment.*") || ref.TargetID == "" {'
if s.count(old_resource_guard) != 2:
    raise RuntimeError(f"allow processless assignment collection resource: expected 2 anchors, found {s.count(old_resource_guard)}")
s = s.replace(old_resource_guard, new_resource_guard)
s = replace_once(s,
    '\tattrs := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.matches.interaction.*":      true,',
    '\tattrs := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.matches.interaction.*":      ref.Resource == "interaction.*",\n\t\t"resource.matches.assignment.*":       ref.Resource == "assignment.*",\n\t\t"resource.target.is_subject":          ref.TargetID == subject.ID,',
    "resolve trusted target-is-subject fact")
s = replace_once(s,
    '\treturn policy.AuthorizationResource{Type: "governance_interaction", ID: ref.TargetID, Attributes: attrs}, nil',
    '\tresourceType := "governance_interaction"\n\tif ref.Resource == "assignment.*" {\n\t\tresourceType = "governance_assignment_collection"\n\t}\n\treturn policy.AuthorizationResource{Type: resourceType, ID: ref.TargetID, Attributes: attrs}, nil',
    "type processless assignment collection resource")
# Process-bound resource resolver receives same-subject fact.
s = replace_once(s,
    '\t\tattributes["resource.target.kind"] = target.Kind\n\t\tfor _, role := range org.Roles {',
    '\t\tattributes["resource.target.kind"] = target.Kind\n\t\tattributes["resource.target.is_subject"] = targetID == subject.ID\n\t\tfor _, role := range org.Roles {',
    "set process-bound target-is-subject fact")
# Rename/generalize processless authorizer and resource check.
s = replace_once(s,
    'func (a *governanceProcessReadAuthorizer) authorizeProcesslessInteraction(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {',
    'func (a *governanceProcessReadAuthorizer) authorizeProcesslessGovernanceOperation(ctx context.Context, request governance.GovernanceRegistryAuthorizationRequest) (governance.GovernanceRegistryAuthorizationDecision, error) {',
    "rename processless authorizer")
s = replace_once(s,
    '\tif strings.TrimSpace(request.ActorID) == "" || strings.TrimSpace(request.TargetID) == "" ||\n\t\tstrings.TrimSpace(p.OrganizationGraphID) == "" || p.OrganizationVersion < 1 ||\n\t\tstrings.TrimSpace(p.PolicyGraphID) == "" || p.PolicyVersion < 1 || request.Resource != "interaction.*" {\n\t\treturn governance.GovernanceRegistryAuthorizationDecision{}, errors.New("processless Governance interaction requires trusted actor, target and complete published graph pins")\n\t}',
    '\texpectedResource := "interaction.*"\n\tif request.Operation == "assignment.read" {\n\t\texpectedResource = "assignment.*"\n\t}\n\tif strings.TrimSpace(request.ActorID) == "" || strings.TrimSpace(request.TargetID) == "" ||\n\t\tstrings.TrimSpace(p.OrganizationGraphID) == "" || p.OrganizationVersion < 1 ||\n\t\tstrings.TrimSpace(p.PolicyGraphID) == "" || p.PolicyVersion < 1 || request.Resource != expectedResource {\n\t\treturn governance.GovernanceRegistryAuthorizationDecision{}, errors.New("processless Governance operation requires trusted actor, target and complete published graph pins")\n\t}',
    "validate processless Governance operation")
write(p, s)

# 3. Add a trusted local-user resolver in the Governance domain and use it in all runtime entrypoints.
p = "internal/governance/authority.go"
s = read(p)
s += '\n// resolveGovernancePrincipal resolves ordinary participants from the Organization Graph.\n// The trusted local-user is a separate server-injected Governance/API principal; it is\n// deliberately not inserted into the participant roster or conflated with sissy/Owner.\nfunc resolveGovernancePrincipal(org OrganizationGraph, participantID, resource string) (Principal, error) {\n\tif participantID == "local-user" {\n\t\tif err := validateOrganization(org); err != nil {\n\t\t\treturn Principal{}, fmt.Errorf("organization graph is invalid: %w", err)\n\t\t}\n\t\treturn Principal{ID: "local-user", Role: "owner-superuser", Roles: []string{"owner-superuser"},\n\t\t\tAuthority: "superuser", OrganizationGraphID: org.ID, OrganizationVersion: org.Version, trusted: true}, nil\n\t}\n\treturn (AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)\n}\n'
write(p, s)

# Authority store: replace participant resolution and keep legacy engines parity-only for local-user.
p = "internal/governance/authority_store.go"
s = read(p)
s = s.replace('(AuthorityEngine{}).ResolvePrincipal(organization, participantID, resource)', 'resolveGovernancePrincipal(organization, participantID, resource)', 1)
s = s.replace('(AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)', 'resolveGovernancePrincipal(org, participantID, resource)', 2)
# StartProcess legacy decision/IAC branch.
s = replace_once(s,
    '\tdecision := (PolicyEngine{}).Evaluate(policy, principal, "workflow.start", resource, attrs)\n\tstartRequest := GovernanceRegistryAuthorizationRequest{\n\t\tActorID: participantID,\n\t\tProcess: Process{GraphType: GraphWorkflow, GraphID: workflowID, GraphVersion: workflowVersion,\n\t\t\tOrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,\n\t\t\tPolicyGraphID: policyID, PolicyVersion: policyVersion},\n\t\tOperation: "workflow.start", Resource: resource, Attributes: attrs,\n\t}\n\tif !decision.Allowed {\n\t\tstartRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\tstartRequest.LegacyGate = "policy_engine"\n\t\tstartRequest.LegacyReason = decision.Reason\n\t} else {\n\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{\n\t\t\tSubjectID: participantID, OperationID: "workflow.start", ObjectType: "workflow", ObjectID: workflowID,\n\t\t\tResource: resource, Attributes: attrs,\n\t\t\tOrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,\n\t\t\tPolicyGraphID: policyID, PolicyVersion: policyVersion,\n\t\t})\n\t\tstartRequest.LegacyOutcome, startRequest.LegacyGate, startRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t}',
    '\tstartRequest := GovernanceRegistryAuthorizationRequest{\n\t\tActorID: participantID,\n\t\tProcess: Process{GraphType: GraphWorkflow, GraphID: workflowID, GraphVersion: workflowVersion,\n\t\t\tOrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,\n\t\t\tPolicyGraphID: policyID, PolicyVersion: policyVersion},\n\t\tOperation: "workflow.start", Resource: resource, Attributes: attrs,\t}\n\tif participantID == "local-user" {\n\t\tstartRequest.LegacyOutcome = GovernanceAuthorizationNotComparable\n\t\tstartRequest.LegacyGate = "trusted_local_user_registry_only"\n\t} else {\n\t\tdecision := (PolicyEngine{}).Evaluate(policy, principal, "workflow.start", resource, attrs)\n\t\tif !decision.Allowed {\n\t\t\tstartRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\t\tstartRequest.LegacyGate = "policy_engine"\n\t\t\tstartRequest.LegacyReason = decision.Reason\n\t\t} else {\n\t\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{\n\t\t\t\tSubjectID: participantID, OperationID: "workflow.start", ObjectType: "workflow", ObjectID: workflowID,\n\t\t\t\tResource: resource, Attributes: attrs,\n\t\t\t\tOrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,\n\t\t\t\tPolicyGraphID: policyID, PolicyVersion: policyVersion,\n\t\t\t})\n\t\t\tstartRequest.LegacyOutcome, startRequest.LegacyGate, startRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t\t}\n\t}',
    "local-user workflow.start parity branch")
# Reauthorization parity branch.
s = replace_once(s,
    '\tdecision := (PolicyEngine{}).Evaluate(targetPolicy, principal, "process.policy.reauthorize", resource, reauthAttrs)\n\treauthRequest := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Process: p, Operation: "process.policy.reauthorize", Resource: resource, Attributes: reauthAttrs}\n\tif !decision.Allowed {\n\t\treauthRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\treauthRequest.LegacyGate = "policy_engine"\n\t\treauthRequest.LegacyReason = decision.Reason\n\t} else {\n\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{SubjectID: participantID, OperationID: "process.policy.reauthorize", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: reauthAttrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion})\n\t\treauthRequest.LegacyOutcome, reauthRequest.LegacyGate, reauthRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t}',
    '\treauthRequest := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Process: p, Operation: "process.policy.reauthorize", Resource: resource, Attributes: reauthAttrs}\n\tif participantID == "local-user" {\n\t\treauthRequest.LegacyOutcome = GovernanceAuthorizationNotComparable\n\t\treauthRequest.LegacyGate = "trusted_local_user_registry_only"\n\t} else {\n\t\tdecision := (PolicyEngine{}).Evaluate(targetPolicy, principal, "process.policy.reauthorize", resource, reauthAttrs)\n\t\tif !decision.Allowed {\n\t\t\treauthRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\t\treauthRequest.LegacyGate = "policy_engine"\n\t\t\treauthRequest.LegacyReason = decision.Reason\n\t\t} else {\n\t\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{SubjectID: participantID, OperationID: "process.policy.reauthorize", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: reauthAttrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion})\n\t\t\treauthRequest.LegacyOutcome, reauthRequest.LegacyGate, reauthRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t\t}\n\t}',
    "local-user policy reauthorization parity branch")
write(p, s)

# Store advance: local-user has no legacy participant/IAC parity source.
p = "internal/governance/store.go"
s = read(p)
s = replace_once(s,
    '\tdecision := (PolicyEngine{}).Evaluate(policy, principal, command, resource, attributes)\n\tlegacyOutcome, legacyGate, legacyReason := GovernanceAuthorizationAllowed, "policy_engine", ""\n\tif !decision.Allowed {\n\t\tlegacyOutcome, legacyReason = GovernanceAuthorizationNotAllowed, decision.Reason\n\t\tif !enforceRegistry {\n\t\t\ts.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason)\n\t\t\treturn Process{}, fmt.Errorf("workflow transition denied: %s", decision.Reason)\n\t\t}\n\t}\n\tiacRequest := IACAccessRequest{SubjectID: principal.ID, OperationID: command, ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attributes, OrganizationGraphID: principal.OrganizationGraphID, OrganizationVersion: principal.OrganizationVersion, PolicyGraphID: policy.ID, PolicyVersion: policy.Version}\n\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)\n\tif legacyOutcome == GovernanceAuthorizationAllowed || legacyOutcome == "" {\n\t\tlegacyOutcome, legacyGate, legacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t}',
    '\tlegacyOutcome, legacyGate, legacyReason := GovernanceAuthorizationAllowed, "policy_engine", ""\n\tvar iacErr error\n\tif principal.ID == "local-user" {\n\t\tlegacyOutcome, legacyGate = GovernanceAuthorizationNotComparable, "trusted_local_user_registry_only"\n\t} else {\n\t\tdecision := (PolicyEngine{}).Evaluate(policy, principal, command, resource, attributes)\n\t\tif !decision.Allowed {\n\t\t\tlegacyOutcome, legacyReason = GovernanceAuthorizationNotAllowed, decision.Reason\n\t\t\tif !enforceRegistry {\n\t\t\t\ts.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason)\n\t\t\t\treturn Process{}, fmt.Errorf("workflow transition denied: %s", decision.Reason)\n\t\t\t}\n\t\t}\n\t\tiacRequest := IACAccessRequest{SubjectID: principal.ID, OperationID: command, ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attributes, OrganizationGraphID: principal.OrganizationGraphID, OrganizationVersion: principal.OrganizationVersion, PolicyGraphID: policy.ID, PolicyVersion: policy.Version}\n\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)\n\t\tif legacyOutcome == GovernanceAuthorizationAllowed || legacyOutcome == "" {\n\t\t\tlegacyOutcome, legacyGate, legacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t\t}\n\t}',
    "local-user workflow.advance parity branch")
write(p, s)

# Analysis decision: local-user uses Registry only.
p = "internal/governance/analysis_decision.go"
s = read(p)
s = replace_once(s, '(AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)', 'resolveGovernancePrincipal(org, participantID, resource)', "local-user analysis principal")
s = replace_once(s,
    '\tdecision := (PolicyEngine{}).Evaluate(policy, principal, "analysis.decide", resource, attrs)\n\tregistryRequest := GovernanceRegistryAuthorizationRequest{\n\t\tActorID: participantID, Process: p, Operation: "analysis.decide",\n\t\tResource: resource, LegacyOutcome: GovernanceAuthorizationAllowed,\n\t\tLegacyGate: "policy_engine", Attributes: attrs,\n\t}\n\tif !decision.Allowed {\n\t\tregistryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\tregistryRequest.LegacyGate = "policy_engine"\n\t\tregistryRequest.LegacyReason = decision.Reason\n\t}\n\tiacRequest := IACAccessRequest{SubjectID: participantID, OperationID: "analysis.decide", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion}\n\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)\n\tif registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed {\n\t\tregistryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t}',
    '\tvar decision PolicyDecision\n\tregistryRequest := GovernanceRegistryAuthorizationRequest{\n\t\tActorID: participantID, Process: p, Operation: "analysis.decide",\n\t\tResource: resource, LegacyOutcome: GovernanceAuthorizationAllowed,\n\t\tLegacyGate: "policy_engine", Attributes: attrs,\n\t}\n\tvar iacErr error\n\tif participantID == "local-user" {\n\t\tregistryRequest.LegacyOutcome = GovernanceAuthorizationNotComparable\n\t\tregistryRequest.LegacyGate = "trusted_local_user_registry_only"\n\t} else {\n\t\tdecision = (PolicyEngine{}).Evaluate(policy, principal, "analysis.decide", resource, attrs)\n\t\tif !decision.Allowed {\n\t\t\tregistryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\t\tregistryRequest.LegacyGate = "policy_engine"\n\t\t\tregistryRequest.LegacyReason = decision.Reason\n\t\t}\n\t\tiacRequest := IACAccessRequest{SubjectID: participantID, OperationID: "analysis.decide", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion}\n\t\tiacDecision, iacErrLocal := s.authorizeIACWithDecision(ctx, iacRequest)\n\t\tiacErr = iacErrLocal\n\t\tif registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed {\n\t\t\tregistryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErrLocal)\n\t\t}\n\t}',
    "local-user analysis parity branch")
write(p, s)

# 4. Assignment methods: Registry-protect Dispatch auto-start and assignment listing.
p = "internal/governance/assignments.go"
s = read(p)
s = replace_once(s, '(AuthorityEngine{}).ResolvePrincipal(org, actorID, resource)', 'resolveGovernancePrincipal(org, actorID, resource)', "local-user assignment principal")
# Skip legacy PolicyEngine/IAC gates for local-user in loadAuthorizedProcessTx, but keep target validation.
s = replace_once(s,
    '\t\tdecision = (PolicyEngine{}).EvaluateForRecipient(policy, principal, command, resource, attrs, recipient.Kind, roles)\n\t} else {\n\t\tif command == "assignment.create" {\n\t\t\treturn p, org, policy, principal, fmt.Errorf("assignment.create requires a server-resolved recipient")\n\t\t}\n\t\tdecision = (PolicyEngine{}).Evaluate(policy, principal, command, resource, attrs)\n\t}',
    '\t\tif actorID != "local-user" {\n\t\t\tdecision = (PolicyEngine{}).EvaluateForRecipient(policy, principal, command, resource, attrs, recipient.Kind, roles)\n\t\t}\n\t} else {\n\t\tif command == "assignment.create" {\n\t\t\treturn p, org, policy, principal, fmt.Errorf("assignment.create requires a server-resolved recipient")\n\t\t}\n\t\tif actorID != "local-user" {\n\t\t\tdecision = (PolicyEngine{}).Evaluate(policy, principal, command, resource, attrs)\n\t\t}\n\t}',
    "local-user assignment legacy policy skip")
s = replace_once(s,
    '\tif !decision.Allowed {\n\t\tregistryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\tregistryRequest.LegacyGate = "policy_engine"\n\t\tregistryRequest.LegacyReason = decision.Reason\n\t}\n\tiacRequest := IACAccessRequest{SubjectID: actorID, OperationID: command, ObjectType: "workflow", ObjectID: p.ID, Resource: resource, TargetSubjectID: targetSubjectID, Attributes: attrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion}\n\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)\n\tif registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed || registryRequest.LegacyOutcome == "" {\n\t\tregistryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t}',
    '\tif actorID == "local-user" {\n\t\tregistryRequest.LegacyOutcome = GovernanceAuthorizationNotComparable\n\t\tregistryRequest.LegacyGate = "trusted_local_user_registry_only"\n\t} else {\n\t\tif !decision.Allowed {\n\t\t\tregistryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed\n\t\t\tregistryRequest.LegacyGate = "policy_engine"\n\t\t\tregistryRequest.LegacyReason = decision.Reason\n\t\t}\n\t\tiacRequest := IACAccessRequest{SubjectID: actorID, OperationID: command, ObjectType: "workflow", ObjectID: p.ID, Resource: resource, TargetSubjectID: targetSubjectID, Attributes: attrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion}\n\t\tiacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)\n\t\tif registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed || registryRequest.LegacyOutcome == "" {\n\t\t\tregistryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)\n\t\t}\n\t}',
    "local-user assignment legacy IAC skip")
# Auto-start Registry checks, immediately after dispatch-start eligibility.
s = replace_once(s,
    '\tif !assignmentDispatchCanStart(dispatchStatus) {\n\t\treturn Assignment{}, fmt.Errorf("AI assignment dispatch is %s; it cannot be automatically started", dispatchStatus)\n\t}\n\n\tif !acknowledgedAt.Valid {',
    '\tif !assignmentDispatchCanStart(dispatchStatus) {\n\t\treturn Assignment{}, fmt.Errorf("AI assignment dispatch is %s; it cannot be automatically started", dispatchStatus)\n\t}\n\tauthorizationAttributes := map[string]any{\n\t\t"assignment_id": a.ID, "process_id": a.ProcessID, "assignee_id": participantID,\n\t\t"assigned_to": participantID, "participant_id": participantID, "status": a.Status,\n\t}\n\tif !acknowledgedAt.Valid {\n\t\tif _, _, _, _, err = s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, participantID, "assignment.acknowledge", "assignment."+a.ID, authorizationAttributes); err != nil {\n\t\t\treturn Assignment{}, fmt.Errorf("authorize automatic assignment acknowledgement through Registry: %w", err)\n\t\t}\n\t}\n\tif _, _, _, _, err = s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, participantID, "assignment.start", "assignment."+a.ID, authorizationAttributes); err != nil {\n\t\treturn Assignment{}, fmt.Errorf("authorize automatic assignment start through Registry: %w", err)\n\t}\n\n\tif !acknowledgedAt.Valid {',
    "Registry authorization for Dispatch auto-start")
# List method signature and one processless Registry decision before reading rows.
s = replace_once(s,
    """func (s *GraphStore) ListAssignmentsForParticipant(ctx context.Context, participantID string) ([]Assignment, error) {
	if strings.TrimSpace(participantID) == "" {
		return nil, fmt.Errorf("participant id is required")
	}""",
    """func (s *GraphStore) ListAssignmentsForParticipant(ctx context.Context, participantID string, selection GraphSelection) ([]Assignment, error) {
	if s == nil || s.DB == nil { return nil, fmt.Errorf("governance database is not configured") }
	if strings.TrimSpace(participantID) == "" {
		return nil, fmt.Errorf("participant id is required")
	}
	if err := selection.Validate(); err != nil { return nil, fmt.Errorf("assignment list requires the active Governance graph selection: %w", err) }
	request := GovernanceRegistryAuthorizationRequest{
		ActorID: participantID,
		Process: Process{GraphType: GraphWorkflow, GraphID: selection.Workflow.GraphID, GraphVersion: selection.Workflow.Version,
			OrganizationGraphID: selection.Organization.GraphID, OrganizationVersion: selection.Organization.Version,
			PolicyGraphID: selection.Policy.GraphID, PolicyVersion: selection.Policy.Version},
		Operation: "assignment.read", Resource: "assignment.*", TargetID: participantID,
		LegacyOutcome: GovernanceAuthorizationNotComparable, LegacyGate: "legacy_assignment_list_filter_retired",
		Attributes: map[string]any{"participant_id": participantID, "read_scope": "assigned_to"},
	}
	if err := s.enforceRegistryRequest(ctx, request); err != nil { return nil, fmt.Errorf("authorize assignment list through Registry: %w", err) }""",
    "Registry authorization for assignment list")
write(p, s)

# 5. Retire the parallel AI-role permission allowlist; RoleCatalog remains the enabled-role resolver.
p = "internal/ai/role_engine.go"
s = read(p)
s = replace_once(s, '\tPermissions            json.RawMessage `json:"permissions,omitempty"`\n', '', "remove RoleContext permission allowlist")
s = s.replace('\t"encoding/json"\n', '')
write(p, s)

p = "internal/ai/role_catalog.go"
s = r"""package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var ErrAIRoleNotFound = errors.New("AI role does not exist or is disabled")

const roleCatalogSelect = `SELECT role_id, name, description, chat_instructions, governance_instructions
FROM public.ai_roles
WHERE role_id=$1 AND enabled=true`

type RoleResolver interface {
	ResolveRole(context.Context, string, string) (RoleContext, error)
}

type PostgresRoleCatalog struct{ DB *sql.DB }

func NewPostgresRoleCatalog(db *sql.DB) *PostgresRoleCatalog {
	return &PostgresRoleCatalog{DB: db}
}

func (c *PostgresRoleCatalog) ResolveRole(ctx context.Context, requested, current string) (RoleContext, error) {
	if c == nil || c.DB == nil {
		return RoleContext{}, errors.New("AI role catalog database is not configured")
	}
	roleID := strings.ToLower(strings.TrimSpace(requested))
	if roleID == "" {
		roleID = strings.ToLower(strings.TrimSpace(current))
	}
	if roleID == "" {
		roleID = string(RoleCurator)
	}
	var role RoleContext
	var resolvedID string
	err := c.DB.QueryRowContext(ctx, roleCatalogSelect, roleID).Scan(&resolvedID, &role.Title, &role.Description, &role.ChatInstructions, &role.GovernanceInstructions)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleContext{}, fmt.Errorf("%w: %q", ErrAIRoleNotFound, roleID)
	}
	if err != nil {
		return RoleContext{}, fmt.Errorf("resolve AI role %q: %w", roleID, err)
	}
	role.ID = Role(resolvedID)
	role.Authority = "role"
	if role.ID == RoleOwner {
		role.Authority = "superuser"
	}
	return role, nil
}
"""
write(p, s)

# Governance tools: keep command mapping, but never let ai_roles.permissions act as a second policy engine.
p = "internal/ai/governance_tools.go"
s = read(p)
s = replace_once(s,
    '\t// Resolve the command once so interaction creation can pass the same\n\t// canonical command into createInteraction after actor resolution.\n\t// Read-only interaction listing/lookup use their dedicated authorization\n\t// path and do not have a role-catalog command here.\n\tcommand := ""\n\tif args.Operation != "list_interactions" && args.Operation != "read_interaction" {\n\t\tresolvedCommand, err := governanceCommandForArgs(args)\n\t\tif err != nil {\n\t\t\treturn nil, err\n\t\t}\n\t\tcommand = resolvedCommand\n\n\t\t// Check the role catalog before resolving an Organization participant.\n\t\t// This makes an explicit role denial deterministic even when the active\n\t\t// graph selection is unavailable, and avoids graph lookups for commands\n\t\t// the role is not permitted to invoke.\n\t\tif err := g.requireRoleGovernancePermission(ctx, role, command); err != nil {\n\t\t\treturn nil, err\n\t\t}\n\t}',
    '\t// Resolve the canonical Registry operation once. The Organization/Policy\n\t// pins and Registry are the only Governance authorization authority; the\n\t// legacy ai_roles.permissions array is retained as inert configuration data.\n\tcommand := ""\n\tif args.Operation != "list_interactions" && args.Operation != "read_interaction" {\n\t\tresolvedCommand, err := governanceCommandForArgs(args)\n\t\tif err != nil {\n\t\t\treturn nil, err\n\t\t}\n\t\tcommand = resolvedCommand\n\t}',
    "remove role permission gate from Execute")
s = replace_once(s,
    '\t// The composite operation is not an authority shortcut: preflight the\n\t// Owner\'s role-catalog grants, then each GraphStore operation independently\n\t// evaluates the immutable Policy Graph pinned to the process.\n\tfor _, command := range []string{"workflow.start", "workflow.advance", "analysis.decide", "directive.issue", "assignment.create"} {\n\t\tif err := g.requireRoleGovernancePermission(ctx, role, command); err != nil {\n\t\t\treturn nil, fmt.Errorf("delegate_task requires %s: %w", command, err)\n\t\t}\n\t}\n',
    '\t// Every constituent state change is independently authorized by the\n\t// process-pinned Policy Registry. The role-catalog permissions array is not\n\t// an independent allowlist.\n',
    "remove delegate_task role permission preflight")
# Remove the composite delegate_task role allowlist too; its constituent operations are Registry-authorized.
s = replace_once(s,
    'func (g *GovernanceRuntime) delegateTask(ctx context.Context, role Role, actor string, args governanceToolArgs) (any, error) {\n\tif role != RoleOwner {\n\t\treturn nil, fmt.Errorf("delegate_task is available only to the Owner role")\n\t}',
    'func (g *GovernanceRuntime) delegateTask(ctx context.Context, actor string, args governanceToolArgs) (any, error) {',
    "remove delegate_task role allowlist")
s = replace_once(s, 'g.delegateTask(ctx, role, actor, args)', 'g.delegateTask(ctx, actor, args)', "update delegate_task caller")
s = s.replace('delegate_task can resume only a process created by the current Owner participant', 'delegate_task can resume only a process created by the current actor')

# Remove obsolete allowlist method.
start = s.find('// requireRoleGovernancePermission is an additional role-catalog allowlist.')
end = s.find('// authorizeProcessRead enforces the process-pinned Policy Registry decision.', start)
if start < 0 or end < 0:
    raise RuntimeError("remove role allowlist method: boundaries not found")
s = s[:start] + s[end:]
# Split close_request into its own canonical operation.
s = replace_once(s,
    '\tcase "send_request", "close_request":\n\t\treturn "governance.request.send", nil',
    '\tcase "send_request":\n\t\treturn "governance.request.send", nil\n\tcase "close_request":\n\t\treturn "governance.request.close", nil',
    "map close_request to distinct Registry operation")
s = replace_once(s,
    '\tcase "decline_request":\n\t\treturn g.declineInterdepartmentalRequest(ctx, role, actor, args)',
    '\tcase "decline_request":\n\t\treturn g.declineInterdepartmentalRequest(ctx, actor, args)',
    "update decline request call")
write(p, s)

# Interaction worker: actual replies use the current process/current configured policy, not a stale saved pin; remove role allowlist.
p = "internal/ai/governance_interaction_worker.go"
s = read(p)
s = s.replace('w.persistReply(ctx, role, item, stored.Content)', 'w.persistReply(ctx, item, stored.Content)')
s = s.replace('w.persistReply(ctx, role, item, answer)', 'w.persistReply(ctx, item, answer)')
s = replace_once(s,
    'func (w *GovernanceInteractionWorker) persistReply(ctx context.Context, role RoleContext, original governanceInteraction, answer string) error {',
    'func (w *GovernanceInteractionWorker) persistReply(ctx context.Context, original governanceInteraction, answer string) error {',
    "remove role parameter from persistReply")
s = replace_once(s,
    '\tif err := w.Governance.requireRoleGovernancePermission(ctx, role.ID, command); err != nil {\n\t\treturn err\n\t}\n',
    '',
    "remove interaction reply role allowlist")
s = replace_once(s,
    '\tif err := w.Governance.authorizePinnedGovernanceInteraction(ctx, actor, original.From,\n\t\toriginal.OrganizationGraphID, original.OrganizationVersion,\n\t\toriginal.PolicyGraphID, original.PolicyVersion, original.ProcessID, command, attrs); err != nil {',
    '\tif err := w.Governance.authorizeCurrentGovernanceInteraction(ctx, actor, original.From, original.ProcessID, command, attrs); err != nil {',
    "authorize reply against current pinned process/current active policy")
write(p, s)

# Interaction request lifecycle: remove role allowlist and use current authorization context for new actions.
p = "internal/ai/governance_interaction_requests.go"
s = read(p)
s = replace_once(s,
    'func (g *GovernanceRuntime) declineInterdepartmentalRequest(ctx context.Context, role Role, actor string, args governanceToolArgs) (any, error) {',
    'func (g *GovernanceRuntime) declineInterdepartmentalRequest(ctx context.Context, actor string, args governanceToolArgs) (any, error) {',
    "remove decline role parameter")
s = replace_once(s,
    '\tif err := g.requireRoleGovernancePermission(ctx, role, "governance.report.submit"); err != nil {\n\t\treturn nil, err\n\t}\n',
    '',
    "remove decline role allowlist")
s = replace_once(s,
    '\tif err := g.authorizePinnedGovernanceInteraction(ctx, actor, original.From, original.OrganizationGraphID, original.OrganizationVersion, original.PolicyGraphID, original.PolicyVersion, original.ProcessID, "governance.report.submit", attrs); err != nil {',
    '\tif err := g.authorizeCurrentGovernanceInteraction(ctx, actor, original.From, original.ProcessID, "governance.report.submit", attrs); err != nil {',
    "authorize decline using current process/active policy")
# close query no longer needs saved pins; authorize using current policy context.
s = replace_once(s,
    '\tvar recipient, processID, title, orgID, policyID string\n\tvar orgVersion, policyVersion int\n\tvar dueAt time.Time\n\tvar status string\n\terr := g.Store.DB.QueryRowContext(ctx, `SELECT i.recipient_id,COALESCE(i.process_id::text,\'\'),i.title,i.organization_graph_id,i.organization_version,i.policy_graph_id,i.policy_version,r.due_at,r.status\n\t\tFROM public.governance_interactions i JOIN public.governance_interaction_requests r ON r.interaction_id=i.id\n\t\tWHERE i.id=$1::uuid AND i.sender_id=$2`, requestID, actor).Scan(&recipient, &processID, &title, &orgID, &orgVersion, &policyID, &policyVersion, &dueAt, &status)',
    '\tvar recipient, processID, title, status string\n\tvar dueAt time.Time\n\terr := g.Store.DB.QueryRowContext(ctx, `SELECT i.recipient_id,COALESCE(i.process_id::text,\'\'),i.title,r.due_at,r.status\n\t\tFROM public.governance_interactions i JOIN public.governance_interaction_requests r ON r.interaction_id=i.id\n\t\tWHERE i.id=$1::uuid AND i.sender_id=$2`, requestID, actor).Scan(&recipient, &processID, &title, &dueAt, &status)',
    "load close request without treating original pins as current policy")
s = replace_once(s,
    '\tif err := g.authorizePinnedGovernanceInteraction(ctx, actor, recipient, orgID, orgVersion, policyID, policyVersion, processID, "governance.request.send", attrs); err != nil {',
    '\tif err := g.authorizeCurrentGovernanceInteraction(ctx, actor, recipient, "", "governance.request.close", attrs); err != nil {',
    "authorize request close as its own current operation")
start = s.find('func (g *GovernanceRuntime) authorizePinnedGovernanceInteraction(')
if start >= 0:
    s = s[:start].rstrip() + "\n"
write(p, s)

# Add current-context interaction authorizer and Registry checks to list/read.
p = "internal/ai/governance_interactions.go"
s = read(p)
# Insert helper immediately before listInteractions.
marker = 'func (g *GovernanceRuntime) listInteractions(ctx context.Context, actor string, limit int) (any, error) {'
helper = '''func (g *GovernanceRuntime) currentGovernanceInteractionProcess(processID string) (governance.Process, error) {
\tif strings.TrimSpace(processID) != "" {
\t\treturn g.Store.GetProcess(context.Background(), strings.TrimSpace(processID))
\t}
\tif err := g.Selection.Validate(); err != nil {
\t\treturn governance.Process{}, fmt.Errorf("active Governance graph selection is invalid: %w", err)
\t}
\treturn governance.Process{GraphType: governance.GraphWorkflow,
\t\tGraphID: g.Selection.Workflow.GraphID, GraphVersion: g.Selection.Workflow.Version,
\t\tOrganizationGraphID: g.Selection.Organization.GraphID, OrganizationVersion: g.Selection.Organization.Version,
\t\tPolicyGraphID: g.Selection.Policy.GraphID, PolicyVersion: g.Selection.Policy.Version}, nil
}

func (g *GovernanceRuntime) authorizeCurrentGovernanceInteraction(ctx context.Context, actor, recipient, processID, command string, attrs map[string]any) error {
\tif g == nil || g.Store == nil || g.Store.DB == nil {
\t\treturn fmt.Errorf("Governance interaction store is unavailable")
\t}
\tprocess, err := g.currentGovernanceInteractionProcess(processID)
\tif err != nil {
\t\treturn err
\t}
\treturn g.authorizeGovernanceInteraction(ctx, actor, recipient, process, command, attrs)
}

func (g *GovernanceRuntime) authorizeInteractionRead(ctx context.Context, actor, interactionID string) error {
\tattrs := map[string]any{"interaction_type": "read", "reader_id": actor, "related_id": interactionID}
\treturn g.authorizeCurrentGovernanceInteraction(ctx, actor, actor, "", "governance.interactions.read", attrs)
}

'''
s = replace_once(s, marker, helper + marker, "add current interaction authorizer")
# Fix helper to use supplied ctx rather than background.
s = replace_once(s,
    'func (g *GovernanceRuntime) currentGovernanceInteractionProcess(processID string) (governance.Process, error) {\n\tif strings.TrimSpace(processID) != "" {\n\t\treturn g.Store.GetProcess(context.Background(), strings.TrimSpace(processID))',
    'func (g *GovernanceRuntime) currentGovernanceInteractionProcess(ctx context.Context, processID string) (governance.Process, error) {\n\tif strings.TrimSpace(processID) != "" {\n\t\treturn g.Store.GetProcess(ctx, strings.TrimSpace(processID))',
    "pass context into current process helper")
s = replace_once(s,
    'process, err := g.currentGovernanceInteractionProcess(processID)',
    'process, err := g.currentGovernanceInteractionProcess(ctx, processID)',
    "use current process helper context")
# listInteractions: authorize before querying the collection.
s = replace_once(s,
    '\tif limit < 1 || limit > 100 {\n\t\tlimit = 30\n\t}\n\trows, err := g.Store.DB.QueryContext(ctx, `SELECT id::text,interaction_type,status,COALESCE(process_id::text,\'\'),COALESCE(related_id::text,\'\'),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at\n',
    '\tif limit < 1 || limit > 100 {\n\t\tlimit = 30\n\t}\n\tif err := g.authorizeInteractionRead(ctx, actor, ""); err != nil {\n\t\treturn nil, fmt.Errorf("authorize Governance interaction list through Registry: %w", err)\n\t}\n\trows, err := g.Store.DB.QueryContext(ctx, `SELECT id::text,interaction_type,status,COALESCE(process_id::text,\'\'),COALESCE(related_id::text,\'\'),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at\n',
    "Registry protect listInteractions")
# getInteraction: authorize after confirming actor membership and before loading request events/return.
s = replace_in_func(s,
    'func (g *GovernanceRuntime) getInteraction(ctx context.Context, actor, id string) (any, error) {',
    'func (g *GovernanceRuntime) waitForInteractionReply(',
    '\tif err != nil {\n\t\treturn nil, err\n\t}\n\tvar lifecycle map[string]any',
    '\tif err != nil {\n\t\treturn nil, err\n\t}\n\tif err := g.authorizeInteractionRead(ctx, actor, id); err != nil {\n\t\treturn nil, fmt.Errorf("authorize Governance interaction read through Registry: %w", err)\n\t}\n\tvar lifecycle map[string]any',
    "Registry protect getInteraction")
write(p, s)

# 6. HTTP Governance management endpoints use the distinct trusted local-user principal; learner routes remain sissy.
p = "internal/httpapi/governance_handler.go"
s = read(p)
s = replace_once(s,
    'type GovernanceHandler struct {\n\tRegistry           *governance.Registry',
    'type GovernanceHandler struct {\n\tActorID            string // server-injected trusted Governance/API principal; defaults to local-user\n\tRegistry           *governance.Registry',
    "add trusted API principal")
s = replace_once(s,
    'func (h *GovernanceHandler) graphStore() *governance.GraphStore {',
    'func (h *GovernanceHandler) trustedActorID() string {\n\tif h != nil && strings.TrimSpace(h.ActorID) != "" {\n\t\treturn strings.TrimSpace(h.ActorID)\n\t}\n\treturn "local-user"\n}\n\nfunc (h *GovernanceHandler) graphStore() *governance.GraphStore {',
    "add trusted actor helper")
s = s.replace('participant := ""', 'participant := h.trustedActorID()')
s = replace_once(s,
    'items, err := h.graphStore().ListAssignmentsForParticipant(r.Context(), assignee)',
    'items, err := h.graphStore().ListAssignmentsForParticipant(r.Context(), assignee, h.GraphSelection)',
    "pass active graph selection to assignment read")
write(p, s)

# Unit-test the server-side trusted Governance principal default and normalization.
write("internal/httpapi/governance_handler_actor_test.go", r'''package httpapi

import "testing"

func TestGovernanceHandlerTrustedActorID(t *testing.T) {
	h := &GovernanceHandler{}
	if got := h.trustedActorID(); got != "local-user" {
		t.Fatalf("default trusted actor=%q, want local-user", got)
	}
	h.ActorID = "  local-user  "
	if got := h.trustedActorID(); got != "local-user" {
		t.Fatalf("normalized trusted actor=%q, want local-user", got)
	}
}
''')

p = "cmd/server/main.go"
s = read(p)
s = replace_once(s,
    '&httpapi.GovernanceHandler{DB: db, Dispatch: governanceDispatch, GraphSelection: cfg.Governance, PolicyOutbox: policyOutbox, IACAuthorizer: iacAuthorizer, RegistryAuthorizer: governanceRegistryAuthorizer}',
    '&httpapi.GovernanceHandler{ActorID: "local-user", DB: db, Dispatch: governanceDispatch, GraphSelection: cfg.Governance, PolicyOutbox: policyOutbox, IACAuthorizer: iacAuthorizer, RegistryAuthorizer: governanceRegistryAuthorizer}',
    "inject trusted local-user into Governance API")
write(p, s)

# 7. Update config default and docs to Policy Graph v18.
p = "internal/config/config.go"
s = read(p)
s = replace_once(s,
    'Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 17},',
    'Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 18},',
    "default Policy Graph v18")
write(p, s)

p = "governance/CONFIGURATION.md"
s = read(p)
s = s.replace('"policy": { "graph_id": "sisflow-ai-governance-policy", "version": 14 }', '"policy": { "graph_id": "sisflow-ai-governance-policy", "version": 18 }')
s += '''\n\n## Policy Graph v18 — complete Registry operation coverage\n\nPolicy v18 preserves the 179 v17 participant rules and adds Registry permissions\nfor assignment-list reads, self-scheduling, interaction reads, and request closure.\nIt also defines the separate trusted `local-user` / `owner-superuser` Governance API\nprincipal. `local-user` is server-injected by the trusted local API and is not an\nOrganization participant, Owner AI role, or the human learner `sissy`.\n\nThe role-catalog `ai_roles.permissions` array is now inert legacy configuration;\nGovernance operations are authorized by the process-pinned Policy Registry. The\nAI role catalog still controls whether a role is enabled and supplies its prompts.\n\nNew processes use Policy Graph v18 and Registry Rule Set v4. Existing process pins\nand all historical graph versions remain unchanged.\n'''
write(p, s)

# 8. Generate immutable Policy Graph v18 from v17 plus new operation rules and explicit local-user superuser rules.
policy17 = json.loads(read("governance/examples/v1/policy-v17.example.json"))
if policy17.get("version") != 17 or len(policy17.get("rules", [])) != 179:
    raise RuntimeError("policy-v17 source must be version 17 with exactly 179 rules")
policy18 = dict(policy17)
policy18["version"] = 18
rules = list(policy17["rules"])
new_rules = [
    {"id":"participant-can-read-own-assignments","subject_role":"*","command":"assignment.read","resource":"assignment.*","effect":"allow","priority":100,"conditions":[{"path":"resource.target.is_subject","operator":"equals","value":True}]},
    {"id":"participant-can-create-own-assignment-schedule","subject_role":"*","command":"assignment.schedule.create","resource":"assignment.*","effect":"allow","priority":100,"conditions":[{"path":"resource.target.is_subject","operator":"equals","value":True}]},
    {"id":"participant-can-read-own-governance-interactions","subject_role":"*","command":"governance.interactions.read","resource":"*","effect":"allow","priority":100,"conditions":[{"path":"resource.target.is_subject","operator":"equals","value":True}]},
    {"id":"participant-can-close-own-completed-governance-request","subject_role":"*","command":"governance.request.close","resource":"*","effect":"allow","priority":100,"target_kind":"agent"},
]
rules.extend(new_rules)
registry_text = read("internal/governance/registry.go")
command_ids = re.findall(r'\{ID: "([^"]+)"', registry_text)
if len(command_ids) != len(set(command_ids)):
    raise RuntimeError("DefaultCommands contains duplicate operation IDs")
for command in command_ids:
    slug = re.sub(r'[^a-z0-9]+', '-', command.lower()).strip('-')
    rules.append({
        "id": f"local-user-superuser-can-{slug}",
        "subject_role": "owner-superuser",
        "command": command,
        "resource": "*",
        "effect": "allow",
        "priority": 1000,
    })
policy18["rules"] = rules
if len(rules) != 179 + 4 + len(command_ids):
    raise RuntimeError("unexpected Policy v18 rule count")
write("governance/examples/v1/policy-v18.example.json", json.dumps(policy18, ensure_ascii=False, indent=2) + "\n")

# Optional deployment config update: only change an exact existing v17 policy pin.
config_path = ROOT / "config.json"
if config_path.exists():
    cfg = json.loads(config_path.read_text(encoding="utf-8"))
    policy_cfg = cfg.get("governance", {}).get("policy", {})
    if policy_cfg.get("graph_id") == "sisflow-ai-governance-policy" and policy_cfg.get("version") == 17:
        policy_cfg["version"] = 18
        write("config.json", json.dumps(cfg, ensure_ascii=False, indent=2) + "\n")

# 9. Registry v4 migration. It adds one new fact, imports Policy Graph v18,
# preserves v3 normalized conditions/provenance, appends the new source rules,
# and never updates process pins or historical graph definitions.
expected_rules = len(rules)
migration = f'''-- SisFlow Governance Policy Registry v4: complete active runtime operation coverage.
-- Source: immutable Governance Policy Graph sisflow-ai-governance-policy@18.
-- Existing v1-v3 documents, Rule Sets, graph versions and process pins remain unchanged.
BEGIN;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.governance_graph_definitions
        WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
          AND version=18 AND status='published'
          AND jsonb_array_length(definition->'definition'->'rules')={expected_rules}
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy@18 ({expected_rules} rules) is required; run governance-bootstrap first';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND version=3 AND status='published'
    ) THEN
        RAISE EXCEPTION 'published Governance Policy Registry document v3 is required';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_fact_definitions
        WHERE fact_key='resource.process.access' AND value_type='boolean'
          AND owner='governance-process-access-fact-provider'
          AND normative_status='approved' AND status='active'
    ) THEN
        RAISE EXCEPTION 'approved active resource.process.access fact definition is required';
    END IF;
END $$;

INSERT INTO public.policy_registry_fact_definitions (
    fact_key,value_type,description,owner,source_document_id,source_document_version,
    normative_status,status,metadata
) VALUES (
    'resource.target.is_subject','boolean',
    'Whether the server-resolved resource target is exactly the authenticated Governance subject.',
    'governance-target-binding-resolver','sisflow-ai-governance-policy','18',
    'approved','active',
    jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',18,
                       'fail_closed',true,'server_resolved_only',true)
) ON CONFLICT (fact_key) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_fact_definitions
        WHERE fact_key='resource.target.is_subject' AND value_type='boolean'
          AND owner='governance-target-binding-resolver'
          AND normative_status='approved' AND status='active'
    ) THEN
        RAISE EXCEPTION 'resource.target.is_subject Fact Registry definition conflicts with the trusted resolver contract';
    END IF;
END $$;

-- Preserve all normalized v3 rules and their process-access fact. Refresh source
-- provenance from v18, then append only the newly reviewed v18 source rules.
WITH source AS (
    SELECT definition->'definition' AS graph
    FROM public.governance_graph_definitions
    WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
      AND version=18 AND status='published'
),
source_rules AS (
    SELECT r.value AS source_rule,r.ordinality
    FROM source CROSS JOIN LATERAL jsonb_array_elements(source.graph->'rules')
      WITH ORDINALITY AS r(value,ordinality)
),
existing_rules AS (
    SELECT jsonb_agg(
        jsonb_set(rule_item.value,'{{metadata,source_rule}}',source_rule.source_rule,true)
        ORDER BY rule_item.ordinality
    ) AS rules
    FROM public.policy_registry_documents d
    CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules')
      WITH ORDINALITY AS rule_item(value,ordinality)
    JOIN source_rules source_rule ON source_rule.source_rule->>'id'=rule_item.value->>'id'
    WHERE d.policy_id='sisflow-governance-access' AND d.version=3
),
new_rules AS (
    SELECT jsonb_agg(
        jsonb_build_object(
            'id',source_rule->>'id',
            'effect',CASE source_rule->>'effect' WHEN 'allow' THEN 'allowed' WHEN 'deny' THEN 'not_allowed' ELSE NULL END,
            'priority',COALESCE((source_rule->>'priority')::integer,0),
            'when',
              jsonb_build_array(
                jsonb_build_object('path',CASE WHEN source_rule->>'subject_role'='*' THEN 'subject.role.any' ELSE 'subject.role.'||(source_rule->>'subject_role') END,'operator','equals','value',true),
                jsonb_build_object('path','operation.name','operator','equals','value',source_rule->>'command'),
                jsonb_build_object('path','resource.matches.'||(source_rule->>'resource'),'operator','equals','value',true)
              )
              || CASE WHEN NULLIF(source_rule->>'target_kind','') IS NULL THEN '[]'::jsonb ELSE jsonb_build_array(jsonb_build_object('path','resource.target.kind','operator','equals','value',source_rule->>'target_kind')) END
              || CASE WHEN NULLIF(source_rule->>'target_role','') IS NULL THEN '[]'::jsonb ELSE jsonb_build_array(jsonb_build_object('path','resource.target.role.'||(source_rule->>'target_role'),'operator','equals','value',true)) END
              || COALESCE((SELECT jsonb_agg(jsonb_build_object('path',CASE c.value->>'path' WHEN 'created_by' THEN 'resource.created_by' WHEN 'actor.kind' THEN 'subject.kind' ELSE c.value->>'path' END,'operator',c.value->>'operator','value',c.value->'value') ORDER BY c.ordinality)
                          FROM jsonb_array_elements(COALESCE(source_rule->'conditions','[]'::jsonb)) WITH ORDINALITY AS c(value,ordinality)),'[]'::jsonb),
            'rationale','Governance Policy Graph v18 rule: '||(source_rule->>'id'),
            'metadata',jsonb_build_object('source_rule',source_rule)
        ) ORDER BY ordinality
    ) AS rules
    FROM source_rules WHERE ordinality>179
),
new_document AS (
    SELECT jsonb_set(
        jsonb_set(d.document,'{{version}}','4'::jsonb),
        '{{source_graph_version}}','18'::jsonb
    ) || jsonb_build_object(
        'source','Imported from published Governance Policy Graph sisflow-ai-governance-policy@18',
        'rules',existing_rules.rules || COALESCE(new_rules.rules,'[]'::jsonb)
    ) AS document
    FROM public.policy_registry_documents d CROSS JOIN existing_rules CROSS JOIN new_rules
    WHERE d.policy_id='sisflow-governance-access' AND d.version=3
)
INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT 'sisflow-governance-access',4,'draft',document,'system-bootstrap' FROM new_document
ON CONFLICT(policy_id,version) DO NOTHING;

DO $$
DECLARE n integer; source_n integer; provenance_errors integer;
BEGIN
    SELECT jsonb_array_length(document->'rules') INTO n
    FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND version=4;
    SELECT jsonb_array_length(definition->'definition'->'rules') INTO source_n
    FROM public.governance_graph_definitions WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy' AND version=18 AND status='published';
    IF n IS DISTINCT FROM {expected_rules} OR source_n IS DISTINCT FROM {expected_rules} THEN
        RAISE EXCEPTION 'Governance Registry v4 source/import count mismatch: source %, imported %, expected {expected_rules}',source_n,n;
    END IF;
    SELECT count(*) INTO provenance_errors
    FROM public.policy_registry_documents d
    CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') r(value)
    LEFT JOIN LATERAL jsonb_array_elements((SELECT g.definition->'definition'->'rules' FROM public.governance_graph_definitions g WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=18 AND g.status='published')) s(value)
      ON s.value->>'id'=r.value->>'id'
    WHERE d.policy_id='sisflow-governance-access' AND d.version=4
      AND (s.value IS NULL OR r.value->'metadata'->'source_rule' IS DISTINCT FROM s.value);
    IF provenance_errors<>0 THEN RAISE EXCEPTION 'Governance Registry v4 has % source provenance mismatches',provenance_errors; END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets(rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata)
VALUES('sisflow-governance-access.default',4,'sisflow-governance-access',4,'governance.action','governance',
       jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',18,
                          'source_organization_graph_id','sisflow-organization','source_organization_graph_version',7,
                          'migration','20261226_01_governance_policy_registry_v4.sql',
                          'rule_order_source','source_document_array_ordinality'))
ON CONFLICT(rule_set_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rules(rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata)
SELECT 'sisflow-governance-access.default',4,r.value->>'id',COALESCE((r.value->>'priority')::integer,0),
       (r.ordinality-1)::integer,r.value->>'effect',COALESCE(r.value->'when','[]'::jsonb),
       COALESCE(r.value->>'rationale',''),COALESCE(r.value->'metadata','{{}}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=4
ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO NOTHING;

INSERT INTO public.policy_registry_rule_relations(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata)
SELECT higher.rule_set_id,4,higher.rule_id,lower.rule_id,'overrides',
       jsonb_build_object('semantics','legacy_governance_priority','source_priority',higher.priority,
                          'target_priority',lower.priority,'source_effect',higher.effect,'target_effect',lower.effect,
                          'tie_break',CASE WHEN higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed' THEN 'deny_over_allow' ELSE 'higher_priority' END)
FROM public.policy_registry_rules higher
JOIN public.policy_registry_rules lower ON lower.rule_set_id=higher.rule_set_id AND lower.rule_set_version=higher.rule_set_version
WHERE higher.rule_set_id='sisflow-governance-access.default' AND higher.rule_set_version=4
  AND higher.rule_id<>lower.rule_id
  AND (higher.priority>lower.priority OR (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'))
ON CONFLICT(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type) DO NOTHING;

DO $$
DECLARE n integer; distinct_orders integer; min_order integer; max_order integer; expected_relations integer; actual_relations integer;
BEGIN
    SELECT count(*),count(DISTINCT rule_order),min(rule_order),max(rule_order)
      INTO n,distinct_orders,min_order,max_order
    FROM public.policy_registry_rules WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4;
    IF n<>{expected_rules} OR distinct_orders<>{expected_rules} OR min_order<>0 OR max_order<>{expected_rules-1} THEN
        RAISE EXCEPTION 'Governance Registry v4 rule-order invariant failed: count %, distinct %, min %, max %',n,distinct_orders,min_order,max_order;
    END IF;
    SELECT count(*) INTO expected_relations FROM public.policy_registry_rules higher
    JOIN public.policy_registry_rules lower ON lower.rule_set_id=higher.rule_set_id AND lower.rule_set_version=higher.rule_set_version
    WHERE higher.rule_set_id='sisflow-governance-access.default' AND higher.rule_set_version=4 AND higher.rule_id<>lower.rule_id
      AND (higher.priority>lower.priority OR (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'));
    SELECT count(*) INTO actual_relations FROM public.policy_registry_rule_relations
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4 AND relation_type='overrides';
    IF actual_relations<>expected_relations THEN RAISE EXCEPTION 'Governance Registry v4 override relation count mismatch: expected %, found %',expected_relations,actual_relations; END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_rules WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4 AND rule_id='participant-can-create-own-assignment-schedule' AND conditions @> '[{{"path":"resource.target.is_subject","operator":"equals","value":true}}]'::jsonb) THEN
        RAISE EXCEPTION 'assignment.schedule.create same-subject condition is missing';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_rules WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4 AND rule_id='local-user-superuser-can-workflow-start' AND effect='allowed' AND priority=1000) THEN
        RAISE EXCEPTION 'trusted local-user workflow.start superuser rule is missing';
    END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins(policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by)
VALUES('sisflow-ai-governance-policy',18,'sisflow-governance-access.default',4,'system-bootstrap')
ON CONFLICT(policy_graph_id,policy_graph_version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=17 AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=3) THEN
        RAISE EXCEPTION 'historical Policy Graph v17 -> Rule Set v3 pin was changed or is missing';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=18 AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=4) THEN
        RAISE EXCEPTION 'Policy Graph v18 -> Rule Set v4 pin is missing';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',4,'document_registered','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v18','rule_count',{expected_rules},'rule_set_version',4)
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history WHERE policy_id='sisflow-governance-access' AND policy_version=4 AND event_type='document_registered');

WITH retired AS (
    UPDATE public.policy_registry_documents SET status='retired'
    WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>4
    RETURNING version
)
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',version,'retired','system-bootstrap',jsonb_build_object('replaced_by_version',4,'source','Governance Policy Graph v18')
FROM retired
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history h WHERE h.policy_id='sisflow-governance-access' AND h.policy_version=retired.version AND h.event_type='retired');

UPDATE public.policy_registry_documents SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access' AND version=4 AND status='draft';

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',4,'published','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v18','rule_count',{expected_rules},'rule_set_version',4)
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history WHERE policy_id='sisflow-governance-access' AND policy_version=4 AND event_type='published');

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND version=4 AND status='published') THEN
        RAISE EXCEPTION 'Governance Policy Registry document v4 was not published';
    END IF;
    IF (SELECT count(*) FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND status='published')<>1 THEN
        RAISE EXCEPTION 'Governance Policy Registry must have exactly one published document';
    END IF;
END $$;

COMMIT;
'''
write("db/migrations/20261226_01_governance_policy_registry_v4.sql", migration)

# 10. Update test coverage and test expectations.
# Role catalog tests: permissions are no longer read from ai_roles.
p = "internal/ai/role_catalog_test.go"
s = read(p)
s = s.replace('SELECT role_id, name, description, chat_instructions, governance_instructions, permissions\\n\\t\\tFROM public.ai_roles', 'SELECT role_id, name, description, chat_instructions, governance_instructions\\n\\t\\tFROM public.ai_roles')
s = s.replace('[]string{"role_id", "name", "description", "chat_instructions", "governance_instructions", "permissions"}', '[]string{"role_id", "name", "description", "chat_instructions", "governance_instructions"}')
s = s.replace('"Работай только с назначенным отчётом.", []byte(`["reports.read"]`))', '"Работай только с назначенным отчётом."')
s = s.replace(' ||\n\t\tstring(got.Permissions) != ` ["reports.read"]`', '')
s = s.replace(' ||\n\t\tstring(got.Permissions) != `["reports.read"]`', '')
s = s.replace('"", []byte(`[]`))', '"")')
s = s.replace('AddRow("analyst", "Аналитик", "Роль анализа данных.", "Ты анализируешь данные.", "Работай только с назначенным отчётом.")\n\n\tgot, err', 'AddRow("analyst", "Аналитик", "Роль анализа данных.", "Ты анализируешь данные.", "Работай только с назначенным отчётом."))\n\n\tgot, err')
const_start = s.find("const roleCatalogSelect =")
if const_start >= 0:
    const_end = s.find("\n\nfunc TestPostgresRoleCatalog", const_start)
    if const_end < 0: raise RuntimeError("RoleCatalog test constant end not found")
    s = s[:const_start] + s[const_end+2:]
write(p, s)

p = "internal/ai/governance_tools_permissions_test.go"
s = read(p)
start = s.find('func TestRequireRoleGovernancePermission')
if start >= 0:
    end = s.find('\nfunc ', start + 5)
    if end < 0: end = len(s)
    s = s[:start] + s[end:]
# Ensure close_request maps to its own Registry operation.
s = replace_once(s,
    '\t	{"read events", governanceToolArgs{Operation: "read_process_events"}, "process.events.read"},',
    '\t	{"read events", governanceToolArgs{Operation: "read_process_events"}, "process.events.read"},\n\t	{"send request", governanceToolArgs{Operation: "send_request"}, "governance.request.send"},\n\t	{"close request", governanceToolArgs{Operation: "close_request"}, "governance.request.close"},',
    "add send/close request command mapping tests")
s = replace_once(s,
    'import (\n\t"context"\n\t//"regexp"\n\t"strings"\n\t"testing"\n\n\tsqlmock "github.com/DATA-DOG/go-sqlmock"\n\t"github.com/sisflow/learning-module/internal/governance"\n)',
    'import "testing"',
    "remove retired role permission test imports")
write(p, s)

p = "internal/ai/orchestrator_test.go"
s = read(p)
s = s.replace('\tmock.ExpectQuery(`(?s)SELECT permissions\\s+FROM public\\.ai_roles\\s+WHERE role_id=\\$1 AND enabled=true`).\n\t\tWithArgs("trainer").WillReturnRows(sqlmock.NewRows([]string{"permissions"}).AddRow([]byte(`[]`)))\n', '')
s = s.replace('does not allow command "governance.request.send"', 'active Governance graph selection is invalid')
write(p, s)

# 11. E2E test additions are inserted in stable, exact places.
p = "internal/ai/governance_authorization_lifecycle_postgres_e2e_test.go"
s = read(p)
s = s.replace('Stage 6.5 authorization lifecycle E2E', 'Stage 6.7 authorization lifecycle E2E')
s = s.replace('Stage 6.5', 'Stage 6.7')
# Cleanup for local-user process/directive/assignment and new interactions.
s = replace_once(s,
    'var mainProcessID, rejectedProcessID, reauthorizedProcessID, directiveID, assignmentID string\n\tcleanup := func() {',
    'var mainProcessID, rejectedProcessID, reauthorizedProcessID, localUserProcessID, directiveID, assignmentID, localUserDirectiveID, localUserAssignmentID string\n\tcleanup := func() {',
    "add local-user and interaction cleanup IDs")
s = replace_once(s,
    '\t\tif directiveID != "" {\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directive_events WHERE directive_id=$1::uuid`, directiveID)\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directives WHERE id=$1::uuid`, directiveID)\n\t\t}\n\t\tfor _, processID := range []string{mainProcessID, rejectedProcessID, reauthorizedProcessID} {',
    '\t\tfor _, aid := range []string{assignmentID, localUserAssignmentID} {\n\t\t\tif aid == "" || aid == assignmentID { continue }\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, aid)\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, aid)\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, aid)\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_schedule_slots WHERE assignment_id=$1::uuid`, aid)\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignments WHERE id=$1::uuid`, aid)\n\t\t}\n\t\tfor _, did := range []string{directiveID, localUserDirectiveID} {\n\t\t\tif did == "" { continue }\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directive_events WHERE directive_id=$1::uuid`, did)\n\t\t\t_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directives WHERE id=$1::uuid`, did)\n\t\t}\n\t\tfor _, processID := range []string{mainProcessID, rejectedProcessID, reauthorizedProcessID, localUserProcessID} {',
    "extend E2E cleanup")
# Fix duplicated cleanup of main assignment/directive by making initial blocks clear; current block deletes main IDs.
# Insert local-user E2E after startProcess closure and before main branch.
anchor = '\t// Main approved branch: workflow.start -> workflow.advance -> analysis.decide(true).\n'
local_test = '''\t// The trusted Governance/API principal is distinct from Owner and sissy.\n\t// It is server-injected as local-user and receives its own Registry subject kind.\n\tlocalUserProcess, localErr := runtime.Store.StartProcessWithAuthority(ctx, workflowID, workflowVersion,\n\t\torganizationID, organizationVersion, policyID, policyVersion, "local-user",\n\t\tmap[string]any{"purpose": "Stage 6.7 local-user API principal E2E", "test_suffix": suffix})\n\tif localErr != nil { t.Fatalf("start process as trusted local-user: %v", localErr) }\n\tlocalUserProcessID = localUserProcess.ID\n\tlocalUserProcess, localErr = runtime.Store.AdvanceProcessWithAuthority(ctx, localUserProcess.ID, "local-user", "workflow.advance", nil)\n\tif localErr != nil { t.Fatalf("advance process as trusted local-user: %v", localErr) }\n\tlocalUserProcess, localErr = runtime.Store.DecideAnalysis(ctx, localUserProcess.ID, "local-user", true, "E2E trusted local-user analysis decision")\n\tif localErr != nil { t.Fatalf("record analysis decision as trusted local-user: %v", localErr) }\n\tlocalUserDirective, localErr := runtime.Store.CreateDirective(ctx, localUserProcess.ID, "local-user", "Local-user E2E directive "+suffix, "Verify trusted local-user Registry authorization.")\n\tif localErr != nil { t.Fatalf("create directive as trusted local-user: %v", localErr) }\n\tlocalUserDirectiveID = localUserDirective.ID\n\tlocalUserAssignment, localErr := runtime.Store.CreateAssignmentWithExecution(ctx, localUserDirective.ID, "local-user", "trainer",\n\t\t"Local-user E2E assignment "+suffix, "Verify trusted local-user assignment authorization.", nil)\n\tif localErr != nil { t.Fatalf("create assignment as trusted local-user: %v", localErr) }\n\tlocalUserAssignmentID = localUserAssignment.ID\n\n'''
s = replace_once(s, anchor, local_test + anchor, "add local-user end-to-end branch")
# Add assignment read and schedule after main assignment creation.
anchor = '\tassignmentID = assignment.ID\n'
extra = '''\tassignmentID = assignment.ID
\tlistedAssignments, listErr := runtime.Store.ListAssignmentsForParticipant(ctx, "trainer", runtime.Selection)
\tif listErr != nil { t.Fatalf("read participant assignments through Registry: %v", listErr) }
\tfoundListedAssignment := false
\tfor _, listed := range listedAssignments { if listed.ID == assignment.ID { foundListedAssignment = true; break } }
\tif !foundListedAssignment { t.Fatalf("Registry-authorized assignment list omitted assignment %s", assignment.ID) }
\tif _, scheduleErr := runtime.Store.CreateAssignmentScheduleSlot(ctx, assignment.ID, "trainer", "trainer", time.Now().UTC().Add(2*time.Hour), 30, "recommended"); scheduleErr != nil {
\t\tt.Fatalf("create assignment schedule through Registry: %v", scheduleErr)
\t}\n\tif _, deniedScheduleErr := runtime.Store.CreateAssignmentScheduleSlot(ctx, assignment.ID, "trainer", "sissy", time.Now().UTC().Add(3*time.Hour), 30, "recommended"); deniedScheduleErr == nil {
\t\tt.Fatal("Registry must deny scheduling another participant's assignment")
\t}\n\tvar scheduleAllowed, scheduleDenied, scheduleBroken int
\tif err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE p.registry_outcome='allowed' AND p.actor_id='trainer'), count(*) FILTER (WHERE p.registry_outcome='not_allowed' AND p.actor_id='sissy'), count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id) FROM public.governance_authorization_parity_observations p LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id WHERE p.operation='assignment.schedule.create' AND p.process_id=$1::uuid`, assignment.ProcessID).Scan(&scheduleAllowed, &scheduleDenied, &scheduleBroken); err != nil { t.Fatalf("audit Registry schedule decisions: %v", err) }
\tif scheduleAllowed < 1 || scheduleDenied < 1 || scheduleBroken != 0 { t.Fatalf("schedule Registry enforcement allowed=%d denied=%d broken_audit_links=%d", scheduleAllowed, scheduleDenied, scheduleBroken) }
\tfor operation, want := range map[string]int{"assignment.read": 1, "governance.interactions.read": 2, "governance.request.close": 1} {
\t\tvar observed int
\t\tif err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_authorization_parity_observations p JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id WHERE p.operation=$1 AND p.registry_outcome='allowed' AND p.registry_audit_id IS NOT NULL AND a.correlation_id=p.request_id`, operation).Scan(&observed); err != nil { t.Fatalf("count processless Registry observations for %s: %v", operation, err) }
\t\tif observed < want { t.Fatalf("processless Registry observations for %s=%d, want at least %d", operation, observed, want) }
\t}
'''
s = replace_once(s, anchor, extra, "add assignment read and schedule E2E")
# Replace first manual initial ack/start with automatic Dispatch start; later manual cycles remain.
s = replace_once(s,
    '\tacknowledgeAndStart("initial")',
    '\torgDoc, _, orgErr := runtime.Store.Get(ctx, governance.GraphOrganization, organizationID, organizationVersion)\n\tif orgErr != nil { t.Fatalf("load pinned Organization Graph for Dispatch auto-start: %v", orgErr) }\n\tvar pinnedOrg governance.OrganizationGraph\n\tif err = json.Unmarshal(orgDoc.Definition, &pinnedOrg); err != nil { t.Fatalf("decode pinned Organization Graph for Dispatch auto-start: %v", err) }\n\tif _, err = runtime.Store.AutoStartAIAssignment(ctx, assignment.ID, "trainer", pinnedOrg); err != nil {\n\t\tt.Fatalf("auto-start AI assignment through Registry: %v", err)\n\t}',
    "exercise Registry-protected Dispatch auto-start")
# Add processless interaction read and request-close authorization checks after reply correlation.
anchor = '\tif replyAuditCount != 1 {\n\t\tt.Fatalf("processless Governance reply Registry audit count=%d, want=1", replyAuditCount)\n\t}\n'
extra = '''\tif replyAuditCount != 1 {
\t\tt.Fatalf("processless Governance reply Registry audit count=%d, want=1", replyAuditCount)
\t}
\tif _, err := runtime.listInteractions(ctx, "trainer", 30); err != nil { t.Fatalf("list interactions through Registry: %v", err) }
\tif err := runtime.authorizeInteractionRead(ctx, "trainer", "e2e-read-probe"); err != nil { t.Fatalf("authorize individual interaction read through Registry: %v", err) }
\tif err := runtime.authorizeCurrentGovernanceInteraction(ctx, "methodology-head", "regime-control-head", "", "governance.request.close", map[string]any{"request_id": "e2e-close-probe"}); err != nil { t.Fatalf("authorize request close through Registry: %v", err) }
'''
s = replace_once(s, anchor, extra, "add interaction read/close E2E")
# Add encoding/json import for pinned organization decoding.
s = replace_once(s,
    'import (\n\t"context"',
    'import (\n\t"context"\n\t"encoding/json"',
    "add JSON import to E2E")
# The current-policy helper is the real runtime path for processless replies.
s = replace_once(s,
    '\tif err := runtime.authorizePinnedGovernanceInteraction(ctx, "owner", "methodology-head",\n\t\torganizationID, organizationVersion, policyID, policyVersion, "",\n\t\t"governance.report.submit", replyAttrs); err != nil {',
    '\tif err := runtime.authorizeCurrentGovernanceInteraction(ctx, "owner", "methodology-head", "", "governance.report.submit", replyAttrs); err != nil {',
    "test current-policy processless reply authorization")
# Include the newly Registry-enforced schedule operation in the real process matrix.
s = replace_once(s,
    '\t\t"assignment.retry_execution", "assignment.retry_review", "process.read", "process.events.read",',
    '\t\t"assignment.retry_execution", "assignment.retry_review", "process.read", "process.events.read",',
    "include assignment.schedule.create in E2E matrix")
# The approved flag is parameter four after adding the local-user process.
s = replace_once(s,
    "AND details->'attributes'->>'approved'=$3 AND parity_status='match'",
    "AND details->'attributes'->>'approved'=$4 AND parity_status='match'",
    "fix analysis E2E query parameter")
s = replace_once(s,
    'WHERE process_id IN ($1::uuid,$2::uuid,$3::uuid)\n\t\t\tGROUP BY request_id HAVING count(*)>1',
    'WHERE process_id IN ($1::uuid,$2::uuid,$3::uuid,$4::uuid)\n\t\t\tGROUP BY request_id HAVING count(*)>1',
    "fix duplicate request ID E2E query parameter")

# Ensure process cleanup audit queries include local-user process.
s = s.replace('mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&startObservations', 'mainProcess.ID, rejectedProcess.ID, reauthProcess.ID, localUserProcessID).Scan(&startObservations')
s = s.replace('WHERE p.operation=\'workflow.start\'\n\t\t  AND p.process_id IN ($1::uuid,$2::uuid,$3::uuid)', 'WHERE p.operation=\'workflow.start\'\n\t\t  AND p.process_id IN ($1::uuid,$2::uuid,$3::uuid,$4::uuid)')
s = s.replace('startObservations != 3 || distinctStartProcesses != 3', 'startObservations != 4 || distinctStartProcesses != 4')
s = s.replace('workflow.start observations=%d want=3 distinct_processes=%d want=3', 'workflow.start observations=%d want=4 distinct_processes=%d want=4')
s = s.replace('mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&brokenLinks)', 'mainProcess.ID, rejectedProcess.ID, reauthProcess.ID, localUserProcessID).Scan(&brokenLinks)')
s = s.replace('WHERE p.process_id IN ($1::uuid,$2::uuid,$3::uuid)', 'WHERE p.process_id IN ($1::uuid,$2::uuid,$3::uuid,$4::uuid)')
s = s.replace('mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&duplicateIDs)', 'mainProcess.ID, rejectedProcess.ID, reauthProcess.ID, localUserProcessID).Scan(&duplicateIDs)')
# Add local-user process to process-specific expected operations and approved branch count queries.
s = s.replace('mainProcess.ID, rejectedProcess.ID, approved).Scan(&count)', 'mainProcess.ID, rejectedProcess.ID, localUserProcessID, approved).Scan(&count)')
s = s.replace('process_id IN ($1::uuid,$2::uuid)', 'process_id IN ($1::uuid,$2::uuid,$3::uuid)')
# Add local-user IDs to the main process pin checks/cleanup if not already.
write(p, s)

# 12. New read-only acceptance audit: command coverage, policy pins, Registry observations and immutable history.
audit = f'''-- SisFlow Stage 6.7/6.8 final Governance authorization acceptance audit.
-- READ ONLY. Does not update graphs, pins, processes, interactions or audit rows.
BEGIN;
SET TRANSACTION READ ONLY;

-- A. Published policy and immutable Registry pin alignment.
SELECT d.policy_id,d.version,d.status,rs.rule_set_id,rs.version AS rule_set_version,
       jsonb_array_length(d.document->'rules') AS document_rules,
       (SELECT count(*) FROM public.policy_registry_rules r WHERE r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version) AS normalized_rules,
       p.policy_graph_id,p.policy_graph_version
FROM public.policy_registry_documents d
JOIN public.policy_registry_rule_sets rs ON rs.policy_id=d.policy_id AND rs.policy_version=d.version
LEFT JOIN public.governance_policy_registry_pins p ON p.rule_set_id=rs.rule_set_id AND p.rule_set_version=rs.version
WHERE d.policy_id='sisflow-governance-access' AND d.version=4;

-- B. Required v18 runtime operation rules.
WITH required(rule_id,command) AS (VALUES
 ('participant-can-read-own-assignments','assignment.read'),
 ('participant-can-create-own-assignment-schedule','assignment.schedule.create'),
 ('participant-can-read-own-governance-interactions','governance.interactions.read'),
 ('participant-can-close-own-completed-governance-request','governance.request.close')
)
SELECT q.rule_id,q.command,CASE WHEN r.rule_id IS NULL THEN 'MISSING' ELSE 'PRESENT' END AS status,
       r.effect,r.priority,r.conditions
FROM required q
LEFT JOIN public.policy_registry_rules r
  ON r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=4 AND r.rule_id=q.rule_id
ORDER BY q.command;

-- C. Every registered runtime command has a trusted local-user superuser rule.
SELECT c.command,CASE WHEN r.rule_id IS NULL THEN 'MISSING' ELSE 'PRESENT' END AS status
FROM (VALUES
 {',\n '.join("('"+c+"')" for c in command_ids)}
) AS c(command)
LEFT JOIN public.policy_registry_rules r
 ON r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=4
AND r.rule_id='local-user-superuser-can-'||regexp_replace(c.command,'[^a-z0-9]+','-','g')
ORDER BY c.command;

-- D. Runtime operation observation coverage. Missing means the operation has not
-- yet been exercised in this database; mismatches and broken audit links are defects.
WITH expected(operation) AS (VALUES
 ('workflow.start'),('workflow.advance'),('analysis.decide'),('process.policy.reauthorize'),
 ('directive.issue'),('assignment.create'),('assignment.acknowledge'),('assignment.start'),
 ('assignment.report_blocked'),('assignment.request_clarification'),('assignment.resolve_blocker'),('assignment.resolve_clarification'),('assignment.submit_result'),
 ('assignment.review_result'),('assignment.retry_execution'),('assignment.retry_review'),
 ('assignment.schedule.create'),('assignment.read'),('process.read'),('process.events.read'),
 ('governance.message.send'),('governance.request.send'),('governance.request.close'),
 ('governance.report.submit'),('governance.recommendation.send'),('governance.consultation.open'),
 ('governance.interactions.read')
), observed AS (
 SELECT p.operation,count(*) AS observations,
        count(*) FILTER (WHERE p.registry_outcome='allowed') AS allowed,
        count(*) FILTER (WHERE p.registry_outcome='not_allowed') AS denied,
        count(*) FILTER (WHERE p.registry_outcome='indeterminate') AS indeterminate,
        count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id) AS broken_audit_links
 FROM public.governance_authorization_parity_observations p
 LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
 WHERE NULLIF(p.registry_outcome, '') IS NOT NULL
 GROUP BY p.operation
)
SELECT e.operation,COALESCE(o.observations,0) AS observations,COALESCE(o.allowed,0) AS allowed,
       COALESCE(o.denied,0) AS denied,COALESCE(o.indeterminate,0) AS indeterminate,
       COALESCE(o.broken_audit_links,0) AS broken_audit_links,
       CASE WHEN o.operation IS NULL THEN 'NOT_EXERCISED'
            WHEN o.broken_audit_links>0 THEN 'BROKEN_AUDIT_LINK'
            WHEN o.indeterminate>0 THEN 'INDETERMINATE_REVIEW'
            WHEN o.denied>0 THEN 'DENIALS_REVIEW'
            ELSE 'OBSERVED' END AS status
FROM expected e LEFT JOIN observed o USING(operation)
ORDER BY e.operation;

-- E. No duplicate RequestIDs and no orphaned Registry audit links in observations.
SELECT count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id) AS broken_links,
       (SELECT count(*) FROM (SELECT request_id FROM public.governance_authorization_parity_observations WHERE NULLIF(registry_outcome, '') IS NOT NULL GROUP BY request_id HAVING count(*)>1) d) AS duplicate_request_ids
FROM public.governance_authorization_parity_observations p
LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
WHERE NULLIF(p.registry_outcome, '') IS NOT NULL;

-- F. Active processes without a Registry pin are a hard release blocker.
SELECT p.id,p.status,p.policy_graph_id,p.policy_version
FROM public.governance_process_instances p
LEFT JOIN public.governance_policy_registry_pins pin ON pin.policy_graph_id=p.policy_graph_id AND pin.policy_graph_version=p.policy_version
WHERE p.status='running' AND pin.policy_graph_id IS NULL
ORDER BY p.created_at;

-- G. Process pin history: show counts by immutable Policy Graph/Registry Rule Set.
SELECT p.policy_graph_id,p.policy_version,COALESCE(pin.rule_set_id,'<NO_PIN>') AS rule_set_id,
       COALESCE(pin.rule_set_version,0) AS rule_set_version,count(*) AS process_count
FROM public.governance_process_instances p
LEFT JOIN public.governance_policy_registry_pins pin
  ON pin.policy_graph_id=p.policy_graph_id AND pin.policy_graph_version=p.policy_version
GROUP BY p.policy_graph_id,p.policy_version,pin.rule_set_id,pin.rule_set_version
ORDER BY p.policy_graph_id,p.policy_version;

ROLLBACK;
'''
write("db/audits/20261226_01_governance_authorization_stage67_final_acceptance.sql", audit)

# 13. Migration index note.
readme = ROOT / "db/migrations/README.md"
if readme.exists():
    rs = readme.read_text(encoding="utf-8")
    if "20261226_01_governance_policy_registry_v4.sql" not in rs:
        rs += "\n\n## 2026-12-26 — Governance Policy Registry v4\n\n`20261226_01_governance_policy_registry_v4.sql` imports immutable Policy Graph v18 into Registry Rule Set v4, registers the server-resolved `resource.target.is_subject` fact, and adds permissions for assignment reads/scheduling, interaction reads, request closure, and the distinct trusted `local-user` superuser principal. Existing Policy Graph v17 → Rule Set v3 pins and all process pins remain unchanged.\n"
        write("db/migrations/README.md", rs)

for rel, content in STAGED.items():
    target = ROOT / rel
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(content, encoding="utf-8", newline="\n")

print(f"Stage 6.7 consolidated patch prepared: Policy Graph v18 has {expected_rules} rules; Registry Rule Set v4 migration created.")
print("Run governance-bootstrap before applying db/migrations/20261226_01_governance_policy_registry_v4.sql.")
