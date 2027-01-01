package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/iac"
)

// TestGovernanceAuthorizationLifecyclePostgresE2E exercises every participant-
// facing Governance operation in the Stage 6.7 parity acceptance matrix through
// the real PostgreSQL-backed domain methods. It never inserts parity or Policy
// Registry audit rows directly. The only direct state updates below simulate
// Dispatch worker outcomes (failed / processing / review_failed), after which
// the real retry and assignment methods perform the authorized transitions.
func TestGovernanceAuthorizationLifecyclePostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Governance lifecycle authorization PostgreSQL E2E")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(6)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	const policyID = "sisflow-ai-governance-policy"
	var workflowID, organizationID string
	var workflowVersion, organizationVersion, policyVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT graph_id, version FROM public.governance_graph_definitions
		WHERE graph_type='workflow' AND graph_id='management-assignment-lifecycle' AND status='published'
		ORDER BY version DESC LIMIT 1`).Scan(&workflowID, &workflowVersion); err != nil {
		t.Fatalf("published management-assignment-lifecycle Workflow Graph is required: %v", err)
	}
	if workflowVersion < 4 {
		t.Fatalf("Workflow Graph %s@%d is older than required v4", workflowID, workflowVersion)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT graph_id, version FROM public.governance_graph_definitions
		WHERE graph_type='organization' AND graph_id='sisflow-organization' AND status='published'
		ORDER BY version DESC LIMIT 1`).Scan(&organizationID, &organizationVersion); err != nil {
		t.Fatalf("published SisFlow Organization Graph is required: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT version FROM public.governance_graph_definitions
		WHERE graph_type='policy' AND graph_id=$1 AND status='published'
		ORDER BY version DESC LIMIT 1`, policyID).Scan(&policyVersion); err != nil {
		t.Fatalf("published Governance Policy Graph %s is required: %v", policyID, err)
	}

	// The reauthorization scenario deliberately changes the policy pin. Use the
	// immediately preceding published Policy Graph version so the test remains
	// valid as new immutable policy versions are published.
	var previousPolicyVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT version FROM public.governance_graph_definitions
		WHERE graph_type='policy' AND graph_id=$1 AND status='published' AND version < $2
		ORDER BY version DESC LIMIT 1`, policyID, policyVersion).Scan(&previousPolicyVersion); err != nil {
		t.Fatalf("a preceding published Governance Policy Graph is required to exercise a real policy-pin change: %v", err)
	}

	runtime := NewGovernanceRuntime(db, governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: organizationID, Version: organizationVersion},
		Policy:       governance.GraphReference{GraphID: policyID, Version: policyVersion},
		Workflow:     governance.GraphReference{GraphID: workflowID, Version: workflowVersion},
	})
	if runtime == nil || runtime.Store == nil || runtime.ProcessReadAuthorization == nil {
		t.Fatal("Governance runtime and Registry shadow authorizer must initialize")
	}
	if err := runtime.Store.VerifyAuthorizationParitySchema(ctx); err != nil {
		t.Fatalf("verify Stage 6.7 parity schema: %v", err)
	}
	iacAuthorizer, err := iac.NewPostgresGovernanceAuthorizer(db, organizationID, policyID)
	if err != nil {
		t.Fatalf("initialize PostgreSQL IAC authorizer: %v", err)
	}
	if err := iacAuthorizer.VerifySchema(ctx, db); err != nil {
		t.Fatalf("verify IAC audit schema: %v", err)
	}
	runtime.Store.SetIACAuthorizer(iacAuthorizer)

	var suffix string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&suffix); err != nil {
		t.Fatalf("generate isolated E2E suffix: %v", err)
	}

	// Exercise the processless interaction reply authorization path used by
	// GovernanceInteractionWorker.persistReply. The reply is authorized against
	// the published pins and must produce a correlated Registry audit record.
	replyCorrelation := "stage67-e2e-reply:" + suffix
	replyAttrs := map[string]any{
		"interaction_type": "report", "recipient_id": "methodology-head",
		"process_id": "", "related_id": replyCorrelation,
	}
	if err := runtime.authorizeCurrentGovernanceInteraction(ctx, "owner", "methodology-head", "", "governance.report.submit", replyAttrs); err != nil {
		t.Fatalf("authorize processless Governance reply through Registry: %v", err)
	}
	var replyAuditCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM public.governance_authorization_parity_observations p
		JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.operation='governance.report.submit' AND p.actor_id='owner'
		  AND p.target_id='methodology-head' AND p.registry_outcome='allowed'
		  AND p.details->'attributes'->>'related_id'=$1
		  AND a.correlation_id=p.request_id`, replyCorrelation).Scan(&replyAuditCount); err != nil {
		t.Fatalf("verify Registry audit for processless Governance reply: %v", err)
	}
	if replyAuditCount != 1 {
		t.Fatalf("processless Governance reply Registry audit count=%d, want=1", replyAuditCount)
	}

	// Exercise the actual worker persistence path with an interaction pinned to
	// the preceding published Policy Graph while the runtime selects the latest
	// graph. The reply must retain and authorize against the original pin.
	var pinnedReplyParentID string
	if err := db.QueryRowContext(ctx, `SELECT gen_random_uuid()::text`).Scan(&pinnedReplyParentID); err != nil {
		t.Fatalf("generate pinned reply parent ID: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO public.governance_interactions
			(id,interaction_type,status,process_id,related_id,sender_id,recipient_id,title,body,payload,
			 organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES($1::uuid,'request','open',NULL,NULL,'methodology-head','owner',$2,$3,'{}'::jsonb,$4,$5,$6,$7)`,
		pinnedReplyParentID, "Stage 6.7 pinned reply "+suffix, "E2E pinned reply authorization",
		organizationID, organizationVersion, policyID, previousPolicyVersion); err != nil {
		t.Fatalf("insert isolated pinned reply parent interaction: %v", err)
	}
	pinnedReplyOriginal := governanceInteraction{
		ID: pinnedReplyParentID, Type: "request", From: "methodology-head", To: "owner",
		Title: "Stage 6.7 pinned reply " + suffix, OrganizationGraphID: organizationID,
		OrganizationVersion: organizationVersion, PolicyGraphID: policyID, PolicyVersion: previousPolicyVersion,
	}
	worker := &GovernanceInteractionWorker{DB: db, Governance: runtime}
	if err := worker.persistReply(ctx, pinnedReplyOriginal, "E2E response authorized using the original interaction pins."); err != nil {
		t.Fatalf("persist AI Governance reply through its pinned Registry authorization: %v", err)
	}
	var persistedReplyPolicyVersion int
	var persistedReplyOrganizationVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT organization_version,policy_version
		FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id='owner' AND recipient_id='methodology-head'
		  AND interaction_type='report'`, pinnedReplyParentID).
		Scan(&persistedReplyOrganizationVersion, &persistedReplyPolicyVersion); err != nil {
		t.Fatalf("load persisted pinned Governance reply: %v", err)
	}
	if persistedReplyOrganizationVersion != organizationVersion || persistedReplyPolicyVersion != previousPolicyVersion {
		t.Fatalf("reply graph pins org=%d policy=%d; want org=%d policy=%d from original interaction",
			persistedReplyOrganizationVersion, persistedReplyPolicyVersion, organizationVersion, previousPolicyVersion)
	}
	var pinnedReplyAuditCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM public.governance_authorization_parity_observations p
		JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.operation='governance.report.submit' AND p.actor_id='owner'
		  AND p.target_id='methodology-head' AND p.registry_outcome='allowed'
		  AND p.organization_version=$2 AND p.source_policy_version=$3
		  AND p.details->'attributes'->>'related_id'=$1
		  AND a.correlation_id=p.request_id AND a.outcome='allowed'`,
		pinnedReplyParentID, organizationVersion, previousPolicyVersion).Scan(&pinnedReplyAuditCount); err != nil {
		t.Fatalf("verify Registry audit uses original interaction pins: %v", err)
	}
	if pinnedReplyAuditCount != 1 {
		t.Fatalf("pinned Governance reply correlated Registry audits=%d, want=1", pinnedReplyAuditCount)
	}

	// A worker retry must reuse the durable reply. Authorization is re-evaluated,
	// but the append-only interaction table must still contain exactly one reply.
	if err := worker.persistReply(ctx, pinnedReplyOriginal, "E2E response authorized using the original interaction pins."); err != nil {
		t.Fatalf("retry pinned Governance reply: %v", err)
	}
	var pinnedReplyCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id='owner' AND recipient_id='methodology-head'
		  AND interaction_type='report'`, pinnedReplyParentID).Scan(&pinnedReplyCount); err != nil {
		t.Fatalf("count pinned Governance replies after retry: %v", err)
	}
	if pinnedReplyCount != 1 {
		t.Fatalf("pinned Governance replies after retry=%d, want=1", pinnedReplyCount)
	}

	// A participant without the report/message grant must not persist a reply.
	var deniedReplyParentID string
	if err := db.QueryRowContext(ctx, `SELECT gen_random_uuid()::text`).Scan(&deniedReplyParentID); err != nil {
		t.Fatalf("generate denied reply parent ID: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO public.governance_interactions
			(id,interaction_type,status,process_id,related_id,sender_id,recipient_id,title,body,payload,
			 organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES($1::uuid,'message','delivered',NULL,NULL,'trainer','sissy',$2,$3,'{}'::jsonb,$4,$5,$6,$7)`,
		deniedReplyParentID, "Stage 6.7 denied reply "+suffix, "E2E denial fixture",
		organizationID, organizationVersion, policyID, policyVersion); err != nil {
		t.Fatalf("insert isolated denied reply parent interaction: %v", err)
	}
	deniedReplyOriginal := governanceInteraction{
		ID: deniedReplyParentID, Type: "message", From: "trainer", To: "sissy",
		Title: "Stage 6.7 denied reply " + suffix, OrganizationGraphID: organizationID,
		OrganizationVersion: organizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion,
	}
	if err := worker.persistReply(ctx, deniedReplyOriginal, "This reply must be denied."); err == nil ||
		!strings.Contains(err.Error(), "Governance Registry denied operation") {
		t.Fatalf("unauthorized worker reply must be denied by Registry, got %v", err)
	}
	var deniedReplyCount, deniedReplyAuditCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id='sissy' AND recipient_id='trainer'`,
		deniedReplyParentID).Scan(&deniedReplyCount); err != nil {
		t.Fatalf("count denied worker replies: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_authorization_parity_observations p
		JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.operation='governance.message.send' AND p.actor_id='sissy'
		  AND p.target_id='trainer' AND p.registry_outcome='not_allowed'
		  AND p.details->'attributes'->>'related_id'=$1
		  AND a.correlation_id=p.request_id AND a.outcome='not_allowed'`,
		deniedReplyParentID).Scan(&deniedReplyAuditCount); err != nil {
		t.Fatalf("verify correlated Registry denial for worker reply: %v", err)
	}
	if deniedReplyCount != 0 || deniedReplyAuditCount != 1 {
		t.Fatalf("denied worker replies=%d denial audits=%d; want=0/1", deniedReplyCount, deniedReplyAuditCount)
	}

	// Simulate a Registry audit INSERT outage for the reply operation. The
	// worker must fail closed before inserting the immutable reply row.
	var auditFailureParentID string
	if err := db.QueryRowContext(ctx, `SELECT gen_random_uuid()::text`).Scan(&auditFailureParentID); err != nil {
		t.Fatalf("generate audit-failure reply parent ID: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO public.governance_interactions
			(id,interaction_type,status,process_id,related_id,sender_id,recipient_id,title,body,payload,
			 organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES($1::uuid,'request','open',NULL,NULL,'methodology-head','owner',$2,$3,'{}'::jsonb,$4,$5,$6,$7)`,
		auditFailureParentID, "Stage 6.7 audit-failure reply "+suffix, "E2E audit failure fixture",
		organizationID, organizationVersion, policyID, previousPolicyVersion); err != nil {
		t.Fatalf("insert isolated audit-failure reply parent interaction: %v", err)
	}
	auditFunction := "s67raf_" + suffix
	auditTrigger := "s67rat_" + suffix
	auditFunctionSQL := fmt.Sprintf(`CREATE FUNCTION public.%s() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF NEW.operation='governance.report.submit' AND NEW.actor_id='owner'
       AND NEW.resource_id='methodology-head' AND NEW.caller='governance.runtime' THEN
        RAISE EXCEPTION 'Stage 6.7 E2E simulated reply authorization audit outage';
    END IF;
    RETURN NEW;
END;
$fn$`, auditFunction)
	if _, err := db.ExecContext(ctx, auditFunctionSQL); err != nil {
		t.Fatalf("create scoped worker-reply audit failure function: %v", err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON public.policy_authorization_decisions FOR EACH ROW EXECUTE FUNCTION public.%s()`, auditTrigger, auditFunction)); err != nil {
		_, _ = db.ExecContext(ctx, fmt.Sprintf(`DROP FUNCTION IF EXISTS public.%s()`, auditFunction))
		t.Fatalf("create scoped worker-reply audit failure trigger: %v", err)
	}
	cleanupReplyAuditFailure := func() {
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`DROP TRIGGER IF EXISTS %s ON public.policy_authorization_decisions`, auditTrigger))
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`DROP FUNCTION IF EXISTS public.%s()`, auditFunction))
	}
	defer cleanupReplyAuditFailure()
	auditFailureOriginal := governanceInteraction{
		ID: auditFailureParentID, Type: "request", From: "methodology-head", To: "owner",
		Title: "Stage 6.7 audit-failure reply " + suffix, OrganizationGraphID: organizationID,
		OrganizationVersion: organizationVersion, PolicyGraphID: policyID, PolicyVersion: previousPolicyVersion,
	}
	auditFailureErr := worker.persistReply(ctx, auditFailureOriginal, "This reply must not persist without Registry audit.")
	cleanupReplyAuditFailure()
	if auditFailureErr == nil || !strings.Contains(auditFailureErr.Error(), "Stage 6.7 E2E simulated reply authorization audit outage") {
		t.Fatalf("worker reply must fail closed when Registry audit persistence fails, got %v", auditFailureErr)
	}
	var unauditedReplyCount, failedReplyObservationCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id='owner' AND recipient_id='methodology-head'`,
		auditFailureParentID).Scan(&unauditedReplyCount); err != nil {
		t.Fatalf("verify audit-failed worker reply was not inserted: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_authorization_parity_observations
		WHERE operation='governance.report.submit' AND actor_id='owner'
		  AND target_id='methodology-head'
		  AND registry_error LIKE '%Stage 6.7 E2E simulated reply authorization audit outage%'
		  AND details->'attributes'->>'related_id'=$1 AND registry_audit_id IS NULL`,
		auditFailureParentID).Scan(&failedReplyObservationCount); err != nil {
		t.Fatalf("verify failed worker-reply Registry audit observation: %v", err)
	}
	if unauditedReplyCount != 0 || failedReplyObservationCount != 1 {
		t.Fatalf("audit-failed worker replies=%d failed Registry observations=%d; want=0/1",
			unauditedReplyCount, failedReplyObservationCount)
	}
	if _, err := runtime.listInteractions(ctx, "trainer", 30); err != nil {
		t.Fatalf("list interactions through Registry: %v", err)
	}
	if err := runtime.authorizeInteractionRead(ctx, "trainer", "e2e-read-probe"); err != nil {
		t.Fatalf("authorize individual interaction read through Registry: %v", err)
	}
	if err := runtime.authorizeCurrentGovernanceInteraction(ctx, "methodology-head", "regime-control-head", "", "governance.request.close", map[string]any{"request_id": "e2e-close-probe"}); err != nil {
		t.Fatalf("authorize request close through Registry: %v", err)
	}

	var mainProcessID, rejectedProcessID, reauthorizedProcessID, directiveID, assignmentID string
	cleanup := func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanCancel()
		if assignmentID != "" {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, assignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, assignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, assignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_schedule_slots WHERE assignment_id=$1::uuid`, assignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignments WHERE id=$1::uuid`, assignmentID)
		}

		for _, did := range []string{directiveID} {
			if did == "" {
				continue
			}
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directive_events WHERE directive_id=$1::uuid`, did)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directives WHERE id=$1::uuid`, did)
		}
		for _, processID := range []string{mainProcessID, rejectedProcessID, reauthorizedProcessID} {
			if processID == "" {
				continue
			}
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_events WHERE process_id=$1::uuid`, processID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_instances WHERE id=$1::uuid`, processID)
		}
	}
	t.Cleanup(cleanup)

	startProcess := func(label string, pinnedPolicyVersion int) governance.Process {
		t.Helper()
		p, startErr := runtime.Store.StartProcessWithAuthority(ctx, workflowID, workflowVersion,
			organizationID, organizationVersion, policyID, pinnedPolicyVersion, "owner",
			map[string]any{"purpose": "Stage 6.7 authorization lifecycle E2E", "test_suffix": suffix, "scenario": label})
		if startErr != nil {
			t.Fatalf("start %s process through StartProcessWithAuthority: %v", label, startErr)
		}
		if p.ID == "" || p.CurrentNode != "order" || p.Status != "running" {
			t.Fatalf("unexpected %s process start state: %#v", label, p)
		}
		return p
	}

	// local-user is a storage key in legacy rows, not a Governance participant
	// or a trusted API principal. It must not be able to start a new process.
	if _, localErr := runtime.Store.StartProcessWithAuthority(ctx, workflowID, workflowVersion,
		organizationID, organizationVersion, policyID, policyVersion, "local-user",
		map[string]any{"purpose": "Stage 6.7 retired local-user principal denial E2E", "test_suffix": suffix}); localErr == nil {
		t.Fatal("retired local-user identifier unexpectedly started a Governance process")
	}

	// Main approved branch: workflow.start -> workflow.advance -> analysis.decide(true).
	mainProcess := startProcess("approved", policyVersion)
	mainProcessID = mainProcess.ID
	mainProcess, err = runtime.Store.AdvanceProcessWithAuthority(ctx, mainProcess.ID, "owner", "workflow.advance", nil)
	if err != nil {
		t.Fatalf("advance approved process to analysis: %v", err)
	}
	mainProcess, err = runtime.Store.DecideAnalysis(ctx, mainProcess.ID, "owner", true, "E2E authorization parity: approve analysis")
	if err != nil {
		t.Fatalf("record approved Owner analysis decision: %v", err)
	}
	if mainProcess.CurrentNode != "directive" || mainProcess.Status != "running" {
		t.Fatalf("approved analysis must advance to directive, got node=%q status=%q", mainProcess.CurrentNode, mainProcess.Status)
	}

	// Rejection branch: independently exercise analysis.decide(false) and its
	// terminal transition. This process is intentionally separate from the
	// approved branch so neither decision can overwrite the other.
	rejectedProcess := startProcess("rejected", policyVersion)
	rejectedProcessID = rejectedProcess.ID
	rejectedProcess, err = runtime.Store.AdvanceProcessWithAuthority(ctx, rejectedProcess.ID, "owner", "workflow.advance", nil)
	if err != nil {
		t.Fatalf("advance rejected process to analysis: %v", err)
	}
	rejectedProcess, err = runtime.Store.DecideAnalysis(ctx, rejectedProcess.ID, "owner", false, "E2E authorization parity: reject analysis")
	if err != nil {
		t.Fatalf("record rejected Owner analysis decision: %v", err)
	}
	if rejectedProcess.CurrentNode != "finished" || rejectedProcess.Status != "completed" {
		t.Fatalf("rejected analysis must finish the process, got node=%q status=%q", rejectedProcess.CurrentNode, rejectedProcess.Status)
	}

	// Reauthorization gets its own running process so the real policy pin can
	// change from the current published version to the previous published one
	// without changing the policy snapshot used by the assignment lifecycle.
	reauthProcess := startProcess("policy-reauthorization", policyVersion)
	reauthorizedProcessID = reauthProcess.ID
	reauthProcess, err = runtime.Store.ReauthorizeProcessPolicy(ctx, reauthProcess.ID, "owner", policyID, previousPolicyVersion,
		fmt.Sprintf("Stage 6.7 E2E policy pin change %d -> %d", policyVersion, previousPolicyVersion))
	if err != nil {
		t.Fatalf("reauthorize process policy from v%d to v%d: %v", policyVersion, previousPolicyVersion, err)
	}
	if reauthProcess.PolicyVersion != previousPolicyVersion {
		t.Fatalf("reauthorized process policy version=%d, want %d", reauthProcess.PolicyVersion, previousPolicyVersion)
	}

	// A configured specialist must not inherit department-head or Owner
	// authority merely because the role is present in the dynamic staffing
	// catalog. Trainer is an active staffed participant in the pinned Org Graph,
	// but Policy Graph v23 does not grant it directive.issue.
	deniedDirectiveTitle := "Stage 8.4 unauthorized specialist directive " + suffix
	if _, deniedErr := runtime.Store.CreateDirective(ctx, mainProcess.ID, "trainer",
		deniedDirectiveTitle, "This protected operation must be denied."); deniedErr == nil ||
		!strings.Contains(deniedErr.Error(), "Governance Registry denied operation") {
		t.Fatalf("staffed specialist without directive.issue grant must be denied by Registry, got %v", deniedErr)
	}
	var deniedDirectiveRows, deniedDirectiveAudits int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_directives
		WHERE process_id=$1::uuid AND title=$2`, mainProcess.ID, deniedDirectiveTitle).
		Scan(&deniedDirectiveRows); err != nil {
		t.Fatalf("verify denied specialist directive was not persisted: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.policy_authorization_decisions
		WHERE operation='directive.issue' AND subject_id='trainer'
		  AND resource_type='workflow' AND resource_id=$1 AND outcome='not_allowed'`, mainProcess.ID).
		Scan(&deniedDirectiveAudits); err != nil {
		t.Fatalf("verify Registry denial audit for staffed specialist: %v", err)
	}
	if deniedDirectiveRows != 0 || deniedDirectiveAudits != 1 {
		t.Fatalf("denied specialist directives=%d Registry denial audits=%d; want=0/1", deniedDirectiveRows, deniedDirectiveAudits)
	}

	// Directive and assignment creation are performed through their actual
	// transactional GraphStore methods after the approved analysis decision.
	directive, err := runtime.Store.CreateDirective(ctx, mainProcess.ID, "owner",
		"Stage 6.7 E2E directive "+suffix, "Exercise Governance authorization lifecycle commands.")
	if err != nil {
		t.Fatalf("create directive through Governance service: %v", err)
	}
	directiveID = directive.ID
	// Policy v24 explicitly denies Owner -> specialist assignment. Keep this
	// negative assertion in the lifecycle E2E instead of treating the denial as
	// a test failure.
	if _, deniedErr := runtime.Store.CreateAssignmentWithExecution(ctx, directive.ID, "owner", "trainer",
		"Stage 6.7 forbidden direct Owner assignment "+suffix, "Must be delegated through the department head.", nil); deniedErr == nil {
		t.Fatal("Policy v24 must deny direct Owner assignment to Trainer")
	}
	// Stage 7.5: the current Owner assignment.create decision must carry an
	// explicit true/false fact for every current Organization role. The old
	// local-user/owner-superuser path is not a subject or an alias.
	var assignmentCreateSnapshot []byte
	if err := db.QueryRowContext(ctx, `
		SELECT request_snapshot
		FROM public.policy_authorization_decisions
		WHERE caller='governance.runtime' AND operation='assignment.create'
		  AND subject_id='owner' AND resource_type='workflow' AND resource_id=$1
		ORDER BY id DESC LIMIT 1`, mainProcess.ID).Scan(&assignmentCreateSnapshot); err != nil {
		t.Fatalf("read assignment.create AuthorizationService snapshot: %v", err)
	}
	var assignmentCreateAudit map[string]any
	if err := json.Unmarshal(assignmentCreateSnapshot, &assignmentCreateAudit); err != nil {
		t.Fatalf("decode assignment.create AuthorizationService snapshot: %v", err)
	}
	resolvedOwner, ok := assignmentCreateAudit["resolved_subject"].(map[string]any)
	if !ok {
		t.Fatalf("assignment.create snapshot has no server-resolved subject: %s", assignmentCreateSnapshot)
	}
	ownerAttributes, ok := resolvedOwner["Attributes"].(map[string]any)
	if !ok {
		t.Fatalf("assignment.create snapshot has no resolved role attributes: %s", assignmentCreateSnapshot)
	}
	wantRoleFacts := map[string]bool{
		"subject.role.content_provider": false,
		"subject.role.curator":          false,
		"subject.role.learner":          false,
		"subject.role.owner":            true,
		"subject.role.psychologist":     false,
		"subject.role.trainer":          false,
	}
	for fact, want := range wantRoleFacts {
		got, exists := ownerAttributes[fact].(bool)
		if !exists || got != want {
			t.Errorf("assignment.create resolved fact %s=%v (present=%v), want explicit %v; snapshot=%s", fact, got, exists, want, assignmentCreateSnapshot)
		}
	}
	if _, exists := ownerAttributes["subject.role.owner-superuser"]; exists {
		t.Errorf("assignment.create must not restore the retired owner-superuser fact: %s", assignmentCreateSnapshot)
	}
	// Assignment authority follows the organizational chain: Owner delegates
	// the work to the Profile Block Head, who assigns it to the Trainer in the
	// department.
	assignment, err := runtime.Store.CreateAssignmentWithExecution(ctx, directive.ID, "profile-block-head", "trainer",
		"Stage 6.7 E2E assignment "+suffix, "Exercise real department-scoped assignment authorization operations.", nil)
	if err != nil {
		t.Fatalf("create Trainer assignment through Profile Block Head: %v", err)
	}
	assignmentID = assignment.ID
	listedAssignments, listErr := runtime.Store.ListAssignmentsForParticipant(ctx, "trainer", runtime.Selection)
	if listErr != nil {
		t.Fatalf("read participant assignments through Registry: %v", listErr)
	}
	foundListedAssignment := false
	for _, listed := range listedAssignments {
		if listed.ID == assignment.ID {
			foundListedAssignment = true
			break
		}
	}
	if !foundListedAssignment {
		t.Fatalf("Registry-authorized assignment list omitted assignment %s", assignment.ID)
	}
	if _, scheduleErr := runtime.Store.CreateAssignmentScheduleSlot(ctx, assignment.ID, "trainer", "trainer", time.Now().UTC().Add(2*time.Hour), 30, "recommended"); scheduleErr != nil {
		t.Fatalf("create assignment schedule through Registry: %v", scheduleErr)
	}
	if _, deniedScheduleErr := runtime.Store.CreateAssignmentScheduleSlot(ctx, assignment.ID, "trainer", "sissy", time.Now().UTC().Add(3*time.Hour), 30, "recommended"); deniedScheduleErr == nil {
		t.Fatal("Registry must deny scheduling another participant's assignment")
	}
	var scheduleAllowed, scheduleDenied, scheduleBroken int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE p.registry_outcome='allowed' AND p.actor_id='trainer'), count(*) FILTER (WHERE p.registry_outcome='not_allowed' AND p.actor_id='sissy'), count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id) FROM public.governance_authorization_parity_observations p LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id WHERE p.operation='assignment.schedule.create' AND p.process_id=$1::uuid`, assignment.ProcessID).Scan(&scheduleAllowed, &scheduleDenied, &scheduleBroken); err != nil {
		t.Fatalf("audit Registry schedule decisions: %v", err)
	}
	if scheduleAllowed < 1 || scheduleDenied < 1 || scheduleBroken != 0 {
		t.Fatalf("schedule Registry enforcement allowed=%d denied=%d broken_audit_links=%d", scheduleAllowed, scheduleDenied, scheduleBroken)
	}
	for operation, want := range map[string]int{"assignment.read": 1, "governance.interactions.read": 2, "governance.request.close": 1} {
		var observed int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_authorization_parity_observations p JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id WHERE p.operation=$1 AND p.registry_outcome='allowed' AND p.registry_audit_id IS NOT NULL AND a.correlation_id=p.request_id`, operation).Scan(&observed); err != nil {
			t.Fatalf("count processless Registry observations for %s: %v", operation, err)
		}
		if observed < want {
			t.Fatalf("processless Registry observations for %s=%d, want at least %d", operation, observed, want)
		}
	}

	// Read operations use the same public AI Governance runtime entry point as
	// production. Trainer is the actual assignee, not a caller-supplied role.
	trainerCtx := WithGovernanceParticipant(ctx, "trainer")
	readProcessJSON := fmt.Sprintf(`{"operation":"read_process","process_id":%q}`, mainProcess.ID)
	if _, err := runtime.Execute(trainerCtx, RoleTrainer, readProcessJSON); err != nil {
		t.Fatalf("assigned Trainer process.read: %v", err)
	}
	readEventsJSON := fmt.Sprintf(`{"operation":"read_process_events","process_id":%q}`, mainProcess.ID)
	if _, err := runtime.Execute(trainerCtx, RoleTrainer, readEventsJSON); err != nil {
		t.Fatalf("assigned Trainer process.events.read: %v", err)
	}

	// Retry execution: simulate the durable terminal worker failure, then invoke
	// the real Owner retry method. This must emit assignment.retry_execution.
	if _, err := db.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='failed',last_error='E2E simulated terminal execution failure',updated_at=now()
		WHERE assignment_id=$1::uuid`, assignment.ID); err != nil {
		t.Fatalf("seed terminal Dispatch execution failure: %v", err)
	}
	if _, err := runtime.Store.RetryFailedAssignmentExecution(ctx, assignment.ID, "owner"); err != nil {
		t.Fatalf("retry failed assignment execution through Owner method: %v", err)
	}

	acknowledgeAndStart := func(cycle string) {
		t.Helper()
		if _, err := runtime.Store.AcknowledgeAssignment(ctx, assignment.ID, "trainer", "trainer"); err != nil {
			t.Fatalf("acknowledge assignment (%s): %v", cycle, err)
		}
		if _, err := runtime.Store.StartAssignment(ctx, assignment.ID, "trainer", "trainer"); err != nil {
			t.Fatalf("start assignment (%s): %v", cycle, err)
		}
	}

	// Exercise both executor-to-Owner interaction loops. Each resolution starts
	// a fresh execution cycle, so the assigned Trainer explicitly acknowledges
	// and starts again before the next action.
	orgDoc, _, orgErr := runtime.Store.Get(ctx, governance.GraphOrganization, organizationID, organizationVersion)
	if orgErr != nil {
		t.Fatalf("load pinned Organization Graph for Dispatch auto-start: %v", orgErr)
	}
	var pinnedOrg governance.OrganizationGraph
	if err = json.Unmarshal(orgDoc.Definition, &pinnedOrg); err != nil {
		t.Fatalf("decode pinned Organization Graph for Dispatch auto-start: %v", err)
	}
	if _, err = runtime.Store.AutoStartAIAssignment(ctx, assignment.ID, "trainer", pinnedOrg); err != nil {
		t.Fatalf("auto-start AI assignment through Registry: %v", err)
	}
	if _, err := runtime.Store.AssignmentAction(ctx, assignment.ID, "trainer", "block", map[string]any{"comment": "E2E blocker"}); err != nil {
		t.Fatalf("report assignment blocker: %v", err)
	}
	if _, err := runtime.Store.AssignmentAction(ctx, assignment.ID, "owner", "resolve_blocker", map[string]any{"comment": "E2E blocker resolved"}); err != nil {
		t.Fatalf("resolve assignment blocker: %v", err)
	}

	acknowledgeAndStart("after-blocker")
	if _, err := runtime.Store.AssignmentAction(ctx, assignment.ID, "trainer", "clarification", map[string]any{"comment": "E2E clarification request"}); err != nil {
		t.Fatalf("request assignment clarification: %v", err)
	}
	if _, err := runtime.Store.AssignmentAction(ctx, assignment.ID, "owner", "resolve_clarification", map[string]any{"comment": "E2E clarification answered"}); err != nil {
		t.Fatalf("resolve assignment clarification: %v", err)
	}

	acknowledgeAndStart("after-clarification")
	activeAssignment, err := runtime.Store.GetAssignment(ctx, assignment.ID)
	if err != nil {
		t.Fatalf("load started assignment: %v", err)
	}
	if activeAssignment.ExecutionID == "" {
		t.Fatal("started assignment must have a durable execution ID")
	}
	if _, err := db.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='processing',locked_until=NULL,last_error=NULL,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$2::uuid`, assignment.ID, activeAssignment.ExecutionID); err != nil {
		t.Fatalf("simulate Dispatch claim for active execution: %v", err)
	}
	if _, err := runtime.Store.AssignmentAction(ctx, assignment.ID, "trainer", "submit", map[string]any{
		"execution_id": activeAssignment.ExecutionID,
		"result":       map[string]any{"summary": "Stage 6.7 authorization E2E result", "test_suffix": suffix},
	}); err != nil {
		t.Fatalf("submit assignment result through assigned executor: %v", err)
	}

	// Retry review: simulate the terminal Owner-review worker failure, then use
	// the actual Owner retry API. Finally review and approve the submitted result.
	if _, err := db.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='review_failed',last_error='E2E simulated terminal review failure',updated_at=now()
		WHERE assignment_id=$1::uuid`, assignment.ID); err != nil {
		t.Fatalf("seed terminal Dispatch review failure: %v", err)
	}
	if _, err := runtime.Store.RetryFailedAssignmentReview(ctx, assignment.ID, "owner"); err != nil {
		t.Fatalf("retry failed assignment review through Owner method: %v", err)
	}
	if _, err := runtime.Store.AssignmentAction(ctx, assignment.ID, "owner", "approve", map[string]any{"comment": "E2E review approved"}); err != nil {
		t.Fatalf("approve submitted assignment result: %v", err)
	}

	// Verify every expected operation was emitted by these real application
	// paths, both analysis branches were recorded, and every observation has a
	// correlated append-only Registry audit decision.
	expected := []string{
		"workflow.start", "workflow.advance", "process.policy.reauthorize", "analysis.decide",
		"directive.issue", "assignment.create", "assignment.acknowledge", "assignment.start",
		"assignment.report_blocked", "assignment.request_clarification", "assignment.resolve_blocker",
		"assignment.resolve_clarification", "assignment.submit_result", "assignment.review_result",
		"assignment.retry_execution", "assignment.retry_review", "process.read", "process.events.read",
	}
	rows, err := db.QueryContext(ctx, `
		SELECT operation, count(*), count(*) FILTER (WHERE parity_status='match'),
		       count(*) FILTER (WHERE parity_status<>'match')
		FROM public.governance_authorization_parity_observations
		WHERE process_id IN ($1::uuid,$2::uuid,$3::uuid)
		GROUP BY operation ORDER BY operation`, mainProcess.ID, rejectedProcess.ID, reauthProcess.ID)
	if err != nil {
		t.Fatalf("query lifecycle parity observations: %v", err)
	}
	type opCount struct{ total, matches, nonMatches int }
	seen := make(map[string]opCount)
	for rows.Next() {
		var operation string
		var counts opCount
		if err := rows.Scan(&operation, &counts.total, &counts.matches, &counts.nonMatches); err != nil {
			rows.Close()
			t.Fatalf("scan lifecycle parity operation: %v", err)
		}
		seen[operation] = counts
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("iterate lifecycle parity observations: %v", err)
	}
	rows.Close()
	for _, operation := range expected {
		counts, ok := seen[operation]
		if !ok || counts.total == 0 {
			t.Errorf("operation %s emitted no durable parity observation", operation)
			continue
		}
		if operation == "assignment.create" {
			// Policy v24 intentionally replaces the legacy PolicyEngine/IAC
			// assignment gate. Profile Block Head -> Trainer is the one expected
			// cutover divergence; all other assignment observations must match.
			if counts.nonMatches != 1 || counts.matches != counts.total-1 {
				t.Errorf("assignment.create parity total=%d matches=%d non_matches=%d; want exactly one documented v24 cutover divergence", counts.total, counts.matches, counts.nonMatches)
			}
			var expectedCutover, allMismatches int
			if err := db.QueryRowContext(ctx, `
				SELECT
				  count(*) FILTER (WHERE parity_status='mismatch'
				    AND actor_id='profile-block-head' AND target_id='trainer'
				    AND legacy_outcome='not_allowed' AND registry_outcome='allowed'
				    AND legacy_gate='policy_engine_and_iac'),
				  count(*) FILTER (WHERE parity_status<>'match')
				FROM public.governance_authorization_parity_observations
				WHERE operation='assignment.create'
				  AND process_id IN ($1::uuid,$2::uuid,$3::uuid)`,
				mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&expectedCutover, &allMismatches); err != nil {
				t.Fatalf("verify expected assignment.create v24 cutover divergence: %v", err)
			}
			if expectedCutover != 1 || allMismatches != 1 {
				t.Errorf("assignment.create cutover divergences expected=%d all=%d; want exactly one Profile Block Head -> Trainer legacy-deny/Registry-allow", expectedCutover, allMismatches)
			}
			continue
		}
		if counts.nonMatches != 0 || counts.matches != counts.total {
			t.Errorf("operation %s parity total=%d matches=%d non_matches=%d", operation, counts.total, counts.matches, counts.nonMatches)
		}
	}

	// Every successful start must be linked to its created process and to the
	// exact durable AuthorizationService decision audit; no second Registry
	// evaluation is performed to manufacture this observation.
	var startObservations, distinctStartProcesses, brokenStartAuditLinks int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*), count(DISTINCT p.process_id),
		       count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL
		                         OR a.correlation_id IS DISTINCT FROM p.request_id)
		FROM public.governance_authorization_parity_observations p
		LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.operation='workflow.start'
		  AND p.process_id IN ($1::uuid,$2::uuid,$3::uuid)`,
		mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&startObservations, &distinctStartProcesses, &brokenStartAuditLinks); err != nil {
		t.Fatalf("verify workflow.start process correlation and Registry audit links: %v", err)
	}
	if startObservations != 3 || distinctStartProcesses != 3 || brokenStartAuditLinks != 0 {
		t.Fatalf("workflow.start observations=%d want=3 distinct_processes=%d want=3 broken_audit_links=%d want=0",
			startObservations, distinctStartProcesses, brokenStartAuditLinks)
	}

	for _, approved := range []string{"true", "false"} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT count(*) FROM public.governance_authorization_parity_observations
			WHERE operation='analysis.decide' AND process_id IN ($1::uuid,$2::uuid)
			  AND details->'attributes'->>'approved'=$3 AND parity_status='match'`,
			mainProcess.ID, rejectedProcess.ID, approved).Scan(&count); err != nil {
			t.Fatalf("count analysis.decide approved=%s observations: %v", approved, err)
		}
		if count == 0 {
			t.Errorf("analysis.decide approved=%s branch has no matching observation", approved)
		}
	}

	var brokenLinks, duplicateIDs int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_authorization_parity_observations p
		LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.process_id IN ($1::uuid,$2::uuid,$3::uuid)
		  AND (p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id)`,
		mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&brokenLinks); err != nil {
		t.Fatalf("verify Registry audit links: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM (
			SELECT request_id FROM public.governance_authorization_parity_observations
			WHERE process_id IN ($1::uuid,$2::uuid,$3::uuid)
			GROUP BY request_id HAVING count(*)>1
		) duplicates`, mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&duplicateIDs); err != nil {
		t.Fatalf("verify parity request ID uniqueness: %v", err)
	}
	if brokenLinks != 0 || duplicateIDs != 0 {
		t.Fatalf("lifecycle parity integrity broken_audit_links=%d duplicate_request_ids=%d", brokenLinks, duplicateIDs)
	}
}
