#!/usr/bin/env python3
"""Apply Stage 6.7 race/context hardening on top of bd357d2.

The script is intentionally additive and refuses an unexpected repository state.
It does not touch database records, migrations, historical graph versions, or
Conversation Authorization.
"""
from pathlib import Path
import subprocess

EXPECTED_HEAD = "bd357d2509db2f552636c1e5f9a8301a3f9009ae"
ROOT = Path.cwd()

head = subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True, capture_output=True, check=True).stdout.strip()
if head != EXPECTED_HEAD:
    raise SystemExit(f"Expected HEAD {EXPECTED_HEAD}, found {head}; refusing to patch")

staged = {}
for rel in [
    "internal/governance/store.go",
    "internal/governance/assignments.go",
    "internal/ai/governance_process_authorization.go",
]:
    staged[rel] = (ROOT / rel).read_text(encoding="utf-8")

def replace_once(path, old, new, label):
    content = staged[path]
    count = content.count(old)
    if count != 1:
        raise RuntimeError(f"{path}: expected exactly one occurrence for {label}, found {count}")
    staged[path] = content.replace(old, new, 1)

# 1. A Registry allow is bound to the exact process snapshot that was
# authorized. Reject if the process moved or any pinned authority/context changed
# before the transition transaction acquired its row lock.
p = "internal/governance/store.go"
replace_once(
    p,
    '''\tif p.Status != "running" {\n\t\treturn Process{}, fmt.Errorf("process is %s", p.Status)\n\t}\n\tif err = json.Unmarshal(ctxRaw, &p.Context); err != nil {''',
    '''\tif p.Status != "running" {\n\t\treturn Process{}, fmt.Errorf("process is %s", p.Status)\n\t}\n\tif enforceRegistry && (\n\t\tp.ID != registryProcess.ID || p.GraphType != registryProcess.GraphType ||\n\t\t p.GraphID != registryProcess.GraphID || p.GraphVersion != registryProcess.GraphVersion ||\n\t\t p.OrganizationGraphID != registryProcess.OrganizationGraphID || p.OrganizationVersion != registryProcess.OrganizationVersion ||\n\t\t p.PolicyGraphID != registryProcess.PolicyGraphID || p.PolicyVersion != registryProcess.PolicyVersion ||\n\t\t p.CurrentNode != registryProcess.CurrentNode || p.Status != registryProcess.Status ||\n\t\t !p.UpdatedAt.Equal(registryProcess.UpdatedAt)\n\t) {\n\t\treturn Process{}, fmt.Errorf("process state or authority pins changed after Registry authorization; retry against the current process")\n\t}\n\tif err = json.Unmarshal(ctxRaw, &p.Context); err != nil {''',
    "compare locked process with Registry-authorized snapshot",
)

# 2. Scheduling locks and rechecks the exact process snapshot as well as the
# assignment. FOR SHARE prevents pin/state changes until the schedule tx commits.
p = "internal/governance/assignments.go"
replace_once(
    p,
    '''\tif currentProcessID != authorizedProcessID {\n\t\treturn AssignmentScheduleSlot{}, fmt.Errorf("assignment process changed during schedule authorization; retry")\n\t}\n\tif assignedTo != participantID {''',
    '''\tif currentProcessID != authorizedProcessID {\n\t\treturn AssignmentScheduleSlot{}, fmt.Errorf("assignment process changed during schedule authorization; retry")\n\t}\n\tvar lockedProcess Process\n\terr = tx.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,COALESCE(organization_graph_id,''),COALESCE(organization_version,0),COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,created_by,created_at,updated_at FROM public.governance_process_instances WHERE id=$1::uuid FOR SHARE`, authorizedProcessID).Scan(\n\t\t&lockedProcess.ID, &lockedProcess.GraphType, &lockedProcess.GraphID, &lockedProcess.GraphVersion,\n\t\t&lockedProcess.OrganizationGraphID, &lockedProcess.OrganizationVersion, &lockedProcess.PolicyGraphID, &lockedProcess.PolicyVersion,\n\t\t&lockedProcess.CurrentNode, &lockedProcess.Status, &lockedProcess.CreatedBy, &lockedProcess.CreatedAt, &lockedProcess.UpdatedAt,\n\t)\n\tif err != nil {\n\t\treturn AssignmentScheduleSlot{}, fmt.Errorf("recheck pinned process under schedule transaction: %w", err)\n\t}\n\tif lockedProcess.ID != process.ID || lockedProcess.GraphType != process.GraphType ||\n\t\tlockedProcess.GraphID != process.GraphID || lockedProcess.GraphVersion != process.GraphVersion ||\n\t\tlockedProcess.OrganizationGraphID != process.OrganizationGraphID || lockedProcess.OrganizationVersion != process.OrganizationVersion ||\n\t\tlockedProcess.PolicyGraphID != process.PolicyGraphID || lockedProcess.PolicyVersion != process.PolicyVersion ||\n\t\tlockedProcess.CurrentNode != process.CurrentNode || lockedProcess.Status != process.Status ||\n\t\t!lockedProcess.UpdatedAt.Equal(process.UpdatedAt) {\n\t\treturn AssignmentScheduleSlot{}, fmt.Errorf("process state or authority pins changed after schedule authorization; retry")\n\t}\n\tif assignedTo != participantID {''',
    "lock and compare process snapshot during schedule creation",
)

# 3. Carry trusted server-built operation attributes through the Authorization
# Service resource reference. They are namespaced so they cannot overwrite
# identity, graph-pin, or target facts produced by resolvers.
p = "internal/ai/governance_process_authorization.go"
replace_once(
    p,
    '''func (a *governanceProcessReadAuthorizer) authorizeOperationResultWithPolicyPin(ctx context.Context, actor string, process governance.Process, operation, resource, targetID, requestID, policyGraphID string, policyVersion int) (policy.AuthorizationDecision, policy.AuthorizationServiceResult, error) {''',
    '''func (a *governanceProcessReadAuthorizer) authorizeOperationResultWithPolicyPin(ctx context.Context, actor string, process governance.Process, operation, resource, targetID, requestID, policyGraphID string, policyVersion int, authorizationAttributes ...map[string]any) (policy.AuthorizationDecision, policy.AuthorizationServiceResult, error) {''',
    "accept trusted operation attributes",
)
replace_once(
    p,
    '''\tresourceRef, err := json.Marshal(governanceProcessResourceRef{\n\t\tProcessID: process.ID, Resource: resource, TargetID: targetID,\n\t\tPolicyGraphID: policyGraphID, PolicyVersion: policyVersion,\n\t})''',
    '''\tvar actionAttributes map[string]any\n\tif len(authorizationAttributes) > 0 {\n\t\tactionAttributes = authorizationAttributes[0]\n\t}\n\tresourceRef, err := json.Marshal(governanceProcessResourceRef{\n\t\tProcessID: process.ID, Resource: resource, TargetID: targetID,\n\t\tPolicyGraphID: policyGraphID, PolicyVersion: policyVersion, Attributes: actionAttributes,\n\t})''',
    "include trusted attributes in process resource reference",
)
replace_once(
    p,
    '''\tdecision, result, err := a.authorizeOperationResultWithPolicyPin(ctx, request.ActorID, request.Process, request.Operation, request.Resource, request.TargetID, request.RequestID, policyGraphID, policyVersion)''',
    '''\tdecision, result, err := a.authorizeOperationResultWithPolicyPin(ctx, request.ActorID, request.Process, request.Operation, request.Resource, request.TargetID, request.RequestID, policyGraphID, policyVersion, request.Attributes)''',
    "forward Registry request attributes",
)
replace_once(
    p,
    '''type governanceProcessResourceRef struct {\n\tProcessID     string `json:"process_id"`\n\tResource      string `json:"resource"`\n\tTargetID      string `json:"target_id,omitempty"`\n\tPolicyGraphID string `json:"policy_graph_id,omitempty"`\n\tPolicyVersion int    `json:"policy_version,omitempty"`\n}''',
    '''type governanceProcessResourceRef struct {\n\tProcessID     string         `json:"process_id"`\n\tResource      string         `json:"resource"`\n\tTargetID      string         `json:"target_id,omitempty"`\n\tPolicyGraphID string         `json:"policy_graph_id,omitempty"`\n\tPolicyVersion int            `json:"policy_version,omitempty"`\n\tAttributes    map[string]any `json:"attributes,omitempty"`\n}''',
    "extend process resource reference",
)
replace_once(
    p,
    '''type governancePreStartRef struct {\n\tWorkflowID          string `json:"workflow_id"`\n\tWorkflowVersion     int    `json:"workflow_version"`\n\tOrganizationGraphID string `json:"organization_graph_id"`\n\tOrganizationVersion int    `json:"organization_version"`\n\tPolicyGraphID       string `json:"policy_graph_id"`\n\tPolicyVersion       int    `json:"policy_version"`\n\tResource            string `json:"resource"`\n}''',
    '''type governancePreStartRef struct {\n\tWorkflowID          string         `json:"workflow_id"`\n\tWorkflowVersion     int            `json:"workflow_version"`\n\tOrganizationGraphID string         `json:"organization_graph_id"`\n\tOrganizationVersion int            `json:"organization_version"`\n\tPolicyGraphID       string         `json:"policy_graph_id"`\n\tPolicyVersion       int            `json:"policy_version"`\n\tResource            string         `json:"resource"`\n\tAttributes          map[string]any `json:"attributes,omitempty"`\n}''',
    "extend workflow-start resource reference",
)
replace_once(
    p,
    '''\t\tPolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion,\n\t\tResource: request.Resource,\n\t}''',
    '''\t\tPolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion,\n\t\tResource: request.Resource, Attributes: request.Attributes,\n\t}''',
    "include workflow-start action attributes",
)
replace_once(
    p,
    '''\tattributes := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.process.graph_id":           pin.WorkflowID,\n\t\t"resource.policy_graph.id":            pin.PolicyGraphID,\n\t\t"resource.policy_graph.version":       pin.PolicyVersion,\n\t\t"resource.organization_graph.id":      pin.OrganizationGraphID,\n\t\t"resource.organization_graph.version": pin.OrganizationVersion,\n\t}\n\tfor _, pattern := range []string{"workflow.*",''',
    '''\tattributes := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.process.graph_id":           pin.WorkflowID,\n\t\t"resource.policy_graph.id":            pin.PolicyGraphID,\n\t\t"resource.policy_graph.version":       pin.PolicyVersion,\n\t\t"resource.organization_graph.id":      pin.OrganizationGraphID,\n\t\t"resource.organization_graph.version": pin.OrganizationVersion,\n\t}\n\taddGovernanceActionAttributes(attributes, pin.Attributes)\n\tfor _, pattern := range []string{"workflow.*",''',
    "expose workflow-start attributes as resource.action facts",
)
replace_once(
    p,
    '''type governanceInteractionRef struct {\n\tOrganizationGraphID string `json:"organization_graph_id"`\n\tOrganizationVersion int    `json:"organization_version"`\n\tPolicyGraphID       string `json:"policy_graph_id"`\n\tPolicyVersion       int    `json:"policy_version"`\n\tResource            string `json:"resource"`\n\tTargetID            string `json:"target_id"`\n}''',
    '''type governanceInteractionRef struct {\n\tOrganizationGraphID string         `json:"organization_graph_id"`\n\tOrganizationVersion int            `json:"organization_version"`\n\tPolicyGraphID       string         `json:"policy_graph_id"`\n\tPolicyVersion       int            `json:"policy_version"`\n\tResource            string         `json:"resource"`\n\tTargetID            string         `json:"target_id"`\n\tAttributes          map[string]any `json:"attributes,omitempty"`\n}''',
    "extend interaction resource reference",
)
replace_once(
    p,
    '''\t\tOrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion,\n\t\tPolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion,\n\t\tResource: request.Resource, TargetID: request.TargetID,\n\t}''',
    '''\t\tOrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion,\n\t\tPolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion,\n\t\tResource: request.Resource, TargetID: request.TargetID, Attributes: request.Attributes,\n\t}''',
    "include interaction action attributes",
)
replace_once(
    p,
    '''\tattrs := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.matches.interaction.*":      true,\n\t\t"resource.policy_graph.id":            ref.PolicyGraphID,\n\t\t"resource.policy_graph.version":       ref.PolicyVersion,\n\t\t"resource.organization_graph.id":      ref.OrganizationGraphID,\n\t\t"resource.organization_graph.version": ref.OrganizationVersion,\n\t\t"resource.target.kind":                targetKind,\n\t}\n\tfor _, role := range org.Roles {''',
    '''\tattrs := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.matches.interaction.*":      true,\n\t\t"resource.policy_graph.id":            ref.PolicyGraphID,\n\t\t"resource.policy_graph.version":       ref.PolicyVersion,\n\t\t"resource.organization_graph.id":      ref.OrganizationGraphID,\n\t\t"resource.organization_graph.version": ref.OrganizationVersion,\n\t\t"resource.target.kind":                targetKind,\n\t}\n\taddGovernanceActionAttributes(attrs, ref.Attributes)\n\tfor _, role := range org.Roles {''',
    "expose interaction action attributes as resource.action facts",
)
replace_once(
    p,
    '''\tattributes := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.process.graph_id":           process.GraphID,\n\t\t"resource.policy_graph.id":            policyGraphID,\n\t\t"resource.policy_graph.version":       policyVersion,\n\t\t"resource.organization_graph.id":      process.OrganizationGraphID,\n\t\t"resource.organization_graph.version": process.OrganizationVersion,\n\t}\n\tif strings.HasPrefix(resourceName, "assignment.") {''',
    '''\tattributes := map[string]any{\n\t\t"resource.matches.*":                  true,\n\t\t"resource.process.graph_id":           process.GraphID,\n\t\t"resource.policy_graph.id":            policyGraphID,\n\t\t"resource.policy_graph.version":       policyVersion,\n\t\t"resource.organization_graph.id":      process.OrganizationGraphID,\n\t\t"resource.organization_graph.version": process.OrganizationVersion,\n\t}\n\taddGovernanceActionAttributes(attributes, resolvedRef.Attributes)\n\tif strings.HasPrefix(resourceName, "assignment.") {''',
    "expose process operation attributes as resource.action facts",
)
# Helper is deliberately simple: values are already server-resolved by the
# Governance caller; namespacing prevents collision with resolver-owned facts.
insert_anchor = '''type governanceProcessResourceRef struct {'''
helper = '''func addGovernanceActionAttributes(destination map[string]any, source map[string]any) {
	// Only this server-derived dispatch marker is currently admitted as an
	// action fact. Other request attributes must be promoted through an
	// explicit trusted fact provider or a separately reviewed allowlist.
	if value, ok := source["dispatch_internal"].(bool); ok {
		destination["resource.action.dispatch_internal"] = value
	}
}

'''
replace_once(p, insert_anchor, helper + insert_anchor, "insert action attribute namespace helper")

# Validate all replacements before writing any file.
for rel, content in staged.items():
    if content == (ROOT / rel).read_text(encoding="utf-8"):
        raise RuntimeError(f"{rel}: no changes staged")

for rel, content in staged.items():
    (ROOT / rel).write_text(content, encoding="utf-8", newline="\n")

print("Stage 6.7 race/context hardening applied to:")
for rel in staged:
    print(f"  {rel}")
print("Next: gofmt -w internal/governance/store.go internal/governance/assignments.go internal/ai/governance_process_authorization.go")
