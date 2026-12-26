from pathlib import Path
import hashlib

ROOT = Path.cwd()
WORKER = ROOT / 'internal' / 'ai' / 'governance_interaction_worker.go'
E2E = ROOT / 'internal' / 'ai' / 'governance_authorization_lifecycle_postgres_e2e_test.go'

old_worker = '''\torgDoc, orgStatus, err := w.Governance.Store.Get(ctx, governance.GraphOrganization, original.OrganizationGraphID, original.OrganizationVersion)
\tif err != nil {
\t\treturn err
\t}
\tpolicyDoc, policyStatus, err := w.Governance.Store.Get(ctx, governance.GraphPolicy, original.PolicyGraphID, original.PolicyVersion)
\tif err != nil {
\t\treturn err
\t}
\tif orgStatus != "published" || policyStatus != "published" {
\t\treturn fmt.Errorf("cannot reply: pinned Organization/Policy Graph is not published")
\t}
\tvar org governance.OrganizationGraph
\tvar policy governance.PolicyGraph
\tif err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
\t\treturn err
\t}
\tif err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
\t\treturn err
\t}
\tattrs := map[string]any{"interaction_type": kind, "recipient_id": original.From, "process_id": original.ProcessID, "related_id": original.ID}
\tresource := interactionResource(original.ProcessID)
\tdecision := (governance.AuthorityEngine{}).AuthorizeForRecipient(org, policy, actor, original.From, command, resource, attrs)
\tif !decision.Decision.Allowed {
\t\treturn fmt.Errorf("Governance interaction reply denied: %s", decision.Decision.Reason)
\t}
\tif err := w.Governance.Store.AuthorizeIAC(ctx, governance.IACAccessRequest{
\t\tSubjectID: actor, OperationID: command, ObjectType: "governance_interaction", ObjectID: "runtime",
\t\tResource: resource, TargetSubjectID: original.From, Attributes: attrs,
\t\tOrganizationGraphID: original.OrganizationGraphID, OrganizationVersion: original.OrganizationVersion,
\t\tPolicyGraphID: original.PolicyGraphID, PolicyVersion: original.PolicyVersion,
\t}); err != nil {
\t\treturn err
\t}
'''
new_worker = '''\tattrs := map[string]any{"interaction_type": kind, "recipient_id": original.From, "process_id": original.ProcessID, "related_id": original.ID}
\t// Replies are new Governance operations. Authorize them through the same
\t// process-pinned Registry path as user-created interactions; do not let the
\t// legacy AuthorityEngine/IAC evaluators independently grant or deny them.
\tif err := w.Governance.authorizePinnedGovernanceInteraction(ctx, actor, original.From,
\t\toriginal.OrganizationGraphID, original.OrganizationVersion,
\t\toriginal.PolicyGraphID, original.PolicyVersion, original.ProcessID, command, attrs); err != nil {
\t\treturn fmt.Errorf("authorize Governance interaction reply through Registry: %w", err)
\t}
'''

old_e2e = '''\tvar mainProcessID, rejectedProcessID, reauthorizedProcessID, directiveID, assignmentID string
'''
new_e2e = '''\t// Exercise the processless interaction reply authorization path used by
\t// GovernanceInteractionWorker.persistReply. The reply is authorized against
\t// the published pins and must produce a correlated Registry audit record.
\treplyCorrelation := "stage67-e2e-reply:" + suffix
\treplyAttrs := map[string]any{
\t\t"interaction_type": "report", "recipient_id": "methodology-head",
\t\t"process_id": "", "related_id": replyCorrelation,
\t}
\tif err := runtime.authorizePinnedGovernanceInteraction(ctx, "owner", "methodology-head",
\t\torganizationID, organizationVersion, policyID, policyVersion, "",
\t\t"governance.report.submit", replyAttrs); err != nil {
\t\tt.Fatalf("authorize processless Governance reply through Registry: %v", err)
\t}
\tvar replyAuditCount int
\tif err := db.QueryRowContext(ctx, `
\t\tSELECT count(*)
\t\tFROM public.governance_authorization_parity_observations p
\t\tJOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
\t\tWHERE p.operation='governance.report.submit' AND p.actor_id='owner'
\t\t  AND p.target_id='methodology-head' AND p.registry_outcome='allowed'
\t\t  AND p.details->'attributes'->>'related_id'=$1
\t\t  AND a.correlation_id=p.request_id`, replyCorrelation).Scan(&replyAuditCount); err != nil {
\t\tt.Fatalf("verify Registry audit for processless Governance reply: %v", err)
\t}
\tif replyAuditCount != 1 {
\t\tt.Fatalf("processless Governance reply Registry audit count=%d, want=1", replyAuditCount)
\t}

\tvar mainProcessID, rejectedProcessID, reauthorizedProcessID, directiveID, assignmentID string
'''

worker_text = WORKER.read_text(encoding='utf-8')
e2e_text = E2E.read_text(encoding='utf-8')
if worker_text.count(old_worker) != 1:
    raise SystemExit(f'worker anchor count={worker_text.count(old_worker)}, expected exactly 1; no files changed')
if e2e_text.count(old_e2e) != 1:
    raise SystemExit(f'E2E anchor count={e2e_text.count(old_e2e)}, expected exactly 1; no files changed')

worker_new = worker_text.replace(old_worker, new_worker, 1)
e2e_new = e2e_text.replace(old_e2e, new_e2e, 1)

# All anchors are validated before either source file is written.
WORKER.write_text(worker_new, encoding='utf-8', newline='')
E2E.write_text(e2e_new, encoding='utf-8', newline='')

for path in (WORKER, E2E):
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    print(f'UPDATED {path.relative_to(ROOT)} sha256={digest}')
print('Stage 6.7 interaction reply Registry cutover applied.')
