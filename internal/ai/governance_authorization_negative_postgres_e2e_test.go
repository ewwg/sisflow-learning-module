package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/iac"
	"github.com/sisflow/learning-module/internal/policy"
)

type governanceNegativeMissingFactProvider struct{}

func (governanceNegativeMissingFactProvider) Name() string {
	return "governance-process-access-fact-provider"
}
func (governanceNegativeMissingFactProvider) FactKeys() []string {
	return []string{"resource.process.access"}
}
func (governanceNegativeMissingFactProvider) LoadAuthorizationFacts(context.Context, policy.AuthorizationFactContext) (map[string]any, string, error) {
	// Successful provider execution with an unconfirmed fact must produce an
	// auditable indeterminate decision, not an allow or a pipeline error.
	return map[string]any{}, "", nil
}

type governanceNegativeAllowedFactProvider struct{}

func (governanceNegativeAllowedFactProvider) Name() string {
	return "governance-process-access-fact-provider"
}
func (governanceNegativeAllowedFactProvider) FactKeys() []string {
	return []string{"resource.process.access"}
}
func (governanceNegativeAllowedFactProvider) LoadAuthorizationFacts(context.Context, policy.AuthorizationFactContext) (map[string]any, string, error) {
	return map[string]any{"resource.process.access": true}, "stage65-negative-test:trusted-allow-control", nil
}

type governanceNegativeFailingFactProvider struct{}

func (governanceNegativeFailingFactProvider) Name() string {
	return "governance-process-access-fact-provider"
}
func (governanceNegativeFailingFactProvider) FactKeys() []string {
	return []string{"resource.process.access"}
}
func (governanceNegativeFailingFactProvider) LoadAuthorizationFacts(context.Context, policy.AuthorizationFactContext) (map[string]any, string, error) {
	return nil, "", errors.New("E2E simulated process-access provider outage")
}

type governanceNegativeRuleSetResolver struct {
	pin policy.AuthorizationRuleSetPin
	err error
}

func (r governanceNegativeRuleSetResolver) ResolveAuthorizationRuleSet(context.Context, policy.AuthorizationRuleSetContext) (policy.AuthorizationRuleSetPin, error) {
	return r.pin, r.err
}

// TestGovernanceAuthorizationNegativePostgresE2E exercises negative Governance
// authorization paths through real PostgreSQL-backed domain methods and the
// real AuthorizationService/Registry. It verifies explicit denial, missing
// fact => indeterminate, and fail-closed provider/Registry/audit failures.
// Enforcement Mode is active for participant-facing Governance operations:
// Registry denial is authoritative, while parity observations retain the
// independently evaluated legacy outcome for comparison.
func TestGovernanceAuthorizationNegativePostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Governance negative authorization PostgreSQL E2E")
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

	runtime := NewGovernanceRuntime(db, governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: organizationID, Version: organizationVersion},
		Policy:       governance.GraphReference{GraphID: policyID, Version: policyVersion},
		Workflow:     governance.GraphReference{GraphID: workflowID, Version: workflowVersion},
	})
	if runtime == nil || runtime.Store == nil || runtime.ProcessReadAuthorization == nil {
		t.Fatal("Governance runtime and Registry AuthorizationService must initialize")
	}
	if err := runtime.Store.VerifyAuthorizationParitySchema(ctx); err != nil {
		t.Fatalf("verify Governance parity schema: %v", err)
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

	var processID string
	t.Cleanup(func() {
		if processID == "" {
			return
		}
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanCancel()
		// Parity observations and Registry decisions are immutable audit records;
		// only the disposable process and its events are removed.
		_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_events WHERE process_id=$1::uuid`, processID)
		_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_instances WHERE id=$1::uuid`, processID)
	})

	process, err := runtime.Store.StartProcessWithAuthority(ctx, workflowID, workflowVersion,
		organizationID, organizationVersion, policyID, policyVersion, "owner",
		map[string]any{"purpose": "Stage 6.5.4 negative authorization E2E", "test_suffix": suffix})
	if err != nil {
		t.Fatalf("start isolated process through Governance service: %v", err)
	}
	processID = process.ID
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
	process, err = runtime.Store.AdvanceProcessWithAuthority(ctx, process.ID, "owner", "workflow.advance", nil)
	if err != nil {
		t.Fatalf("advance isolated process to analysis: %v", err)
	}
	if process.CurrentNode != "analysis" || process.Status != "running" {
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

	// Negative scenario 1: a valid active participant without Owner authority
	// attempts analysis.decide. Both the legacy Policy Engine and Registry must
	// deny; no decision or process event may be persisted.
	_, deniedErr := runtime.Store.DecideAnalysis(ctx, process.ID, "trainer", true,
		"Stage 6.5.4 negative test: Trainer must not decide Owner analysis.")
	if deniedErr == nil || !strings.Contains(deniedErr.Error(), "Governance Registry denied operation:") {
		t.Fatalf("Trainer analysis.decide must be denied by Governance Registry Enforcement, got %v", deniedErr)
	}
	var currentNode, status string
	var contextHasAnalysis bool
	if err := db.QueryRowContext(ctx, `
		SELECT current_node,status,(context ? 'analysis')
		FROM public.governance_process_instances WHERE id=$1::uuid`, process.ID).
		Scan(&currentNode, &status, &contextHasAnalysis); err != nil {
		t.Fatalf("verify process after denied analysis decision: %v", err)
	}
	if currentNode != "analysis" || status != "running" || contextHasAnalysis {
		t.Fatalf("denied analysis decision changed process state: node=%q status=%q analysis_context=%v", currentNode, status, contextHasAnalysis)
	}
	var decisionEvents int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_process_events
		WHERE process_id=$1::uuid AND command='analysis.decide'`, process.ID).Scan(&decisionEvents); err != nil {
		t.Fatalf("count denied analysis decision events: %v", err)
	}
	if decisionEvents != 0 {
		t.Fatalf("denied analysis decision wrote %d process events; want 0", decisionEvents)
	}
	var legacyOutcome, registryOutcome, parityStatus string
	var requestID string
	var registryAuditID sql.NullInt64
	if err := db.QueryRowContext(ctx, `
		SELECT request_id,legacy_outcome,registry_outcome,parity_status,registry_audit_id
		FROM public.governance_authorization_parity_observations
		WHERE process_id=$1::uuid AND operation='analysis.decide'
		ORDER BY id DESC LIMIT 1`, process.ID).
		Scan(&requestID, &legacyOutcome, &registryOutcome, &parityStatus, &registryAuditID); err != nil {
		t.Fatalf("load denied analysis parity observation: %v", err)
	}
	if legacyOutcome != governance.GovernanceAuthorizationNotAllowed ||
		registryOutcome != governance.GovernanceAuthorizationNotAllowed || parityStatus != governance.GovernanceParityMatch || !registryAuditID.Valid {
		t.Fatalf("analysis.decide negative parity legacy=%q registry=%q status=%q audit_id=%v; want not_allowed/not_allowed/match/audited", legacyOutcome, registryOutcome, parityStatus, registryAuditID)
	}
	var auditCorrelation, auditOutcome string
	if err := db.QueryRowContext(ctx, `SELECT correlation_id,outcome FROM public.policy_authorization_decisions WHERE id=$1`, registryAuditID.Int64).
		Scan(&auditCorrelation, &auditOutcome); err != nil {
		t.Fatalf("load Registry audit for denied analysis decision: %v", err)
	}
	if auditCorrelation != requestID || auditOutcome != policy.AuthorizationNotAllowed {
		t.Fatalf("denied analysis Registry audit correlation=%q outcome=%q; want request_id=%q outcome=not_allowed", auditCorrelation, auditOutcome, requestID)
	}

	authorizer := runtime.ProcessReadAuthorization
	process, err = runtime.Store.GetProcess(ctx, process.ID)
	if err != nil {
		t.Fatalf("reload process for direct negative AuthorizationService checks: %v", err)
	}

	// Negative scenario 2: the trusted provider executes but cannot confirm the
	// registered process-access fact. The real Registry must persist an
	// indeterminate decision with the missing fact, never an allow.
	authorizer.service.FactProviders = []policy.AuthorizationFactProvider{governanceNegativeMissingFactProvider{}}
	missingRequestID := "stage65-negative-missing-fact:" + suffix
	missingDecision, missingResult, missingErr := authorizer.authorizeOperationResult(ctx, "trainer", process,
		"process.read", "workflow."+process.GraphID, "", missingRequestID)
	if missingErr != nil {
		t.Fatalf("missing process-access fact should produce an auditable indeterminate decision: %v", missingErr)
	}
	if missingDecision.Outcome != policy.AuthorizationIndeterminate || missingResult.AuditID <= 0 {
		t.Fatalf("missing process-access fact outcome=%q audit_id=%d; want indeterminate with durable audit", missingDecision.Outcome, missingResult.AuditID)
	}
	if !containsAuthorizationContext(missingDecision.MissingContext, "resource.process.access") {
		t.Fatalf("missing process-access fact was not reported in MissingContext: %#v", missingDecision.MissingContext)
	}
	var missingAuditOutcome string
	var missingContextRaw []byte
	if err := db.QueryRowContext(ctx, `
		SELECT outcome,missing_context FROM public.policy_authorization_decisions WHERE id=$1`, missingResult.AuditID).
		Scan(&missingAuditOutcome, &missingContextRaw); err != nil {
		t.Fatalf("read indeterminate Registry audit: %v", err)
	}
	if missingAuditOutcome != policy.AuthorizationIndeterminate || !strings.Contains(string(missingContextRaw), "resource.process.access") {
		t.Fatalf("persisted missing-fact audit outcome=%q missing_context=%s", missingAuditOutcome, string(missingContextRaw))
	}

	// Negative scenario 3: a real PostgreSQL-backed fact provider outage must
	// abort authorization before a decision/audit can be returned.
	authorizer.service.FactProviders = []policy.AuthorizationFactProvider{governanceNegativeFailingFactProvider{}}
	providerRequestID := "stage65-negative-provider-error:" + suffix
	_, providerResult, providerErr := authorizer.authorizeOperationResult(ctx, "trainer", process,
		"process.read", "workflow."+process.GraphID, "", providerRequestID)
	if providerErr == nil || !strings.Contains(providerErr.Error(), "E2E simulated process-access provider outage") {
		t.Fatalf("fact provider outage must fail closed, result=%#v error=%v", providerResult, providerErr)
	}
	if providerResult.AuditID != 0 || providerResult.Decision.Outcome != "" {
		t.Fatalf("provider failure returned a decision or audit id: %#v", providerResult)
	}
	assertNoAuthorizationAudit(t, ctx, db, providerRequestID)

	// Negative scenario 4: a Registry pin-resolution outage must fail closed.
	authorizer.service.FactProviders = []policy.AuthorizationFactProvider{governanceNegativeMissingFactProvider{}}
	authorizer.service.RuleSetResolver = governanceNegativeRuleSetResolver{err: errors.New("E2E simulated Registry pin resolver outage")}
	resolverRequestID := "stage65-negative-registry-error:" + suffix
	_, resolverResult, resolverErr := authorizer.authorizeOperationResult(ctx, "trainer", process,
		"process.read", "workflow."+process.GraphID, "", resolverRequestID)
	if resolverErr == nil || !strings.Contains(resolverErr.Error(), "E2E simulated Registry pin resolver outage") {
		t.Fatalf("Registry resolver outage must fail closed, result=%#v error=%v", resolverResult, resolverErr)
	}
	if resolverResult.AuditID != 0 || resolverResult.Decision.Outcome != "" {
		t.Fatalf("Registry resolver failure returned a decision or audit id: %#v", resolverResult)
	}
	assertNoAuthorizationAudit(t, ctx, db, resolverRequestID)

	// Negative scenario 5: an exact but nonexistent immutable Rule Set pin must
	// fail during the real normalized Registry load, with no audit decision.
	authorizer.service.RuleSetResolver = governanceNegativeRuleSetResolver{
		pin: policy.AuthorizationRuleSetPin{RuleSetID: "sisflow-governance-access.default", Version: 2147483000},
	}
	loadRequestID := "stage65-negative-ruleset-load:" + suffix
	_, loadResult, loadErr := authorizer.authorizeOperationResult(ctx, "trainer", process,
		"process.read", "workflow."+process.GraphID, "", loadRequestID)
	if loadErr == nil || !strings.Contains(loadErr.Error(), "not found") {
		t.Fatalf("missing exact Rule Set version must fail closed, result=%#v error=%v", loadResult, loadErr)
	}
	if loadResult.AuditID != 0 || loadResult.Decision.Outcome != "" {
		t.Fatalf("Rule Set load failure returned a decision or audit id: %#v", loadResult)
	}
	assertNoAuthorizationAudit(t, ctx, db, loadRequestID)

	// Negative scenario 6: force the real audit INSERT to fail for one unique
	// correlation id. AuthorizationService must not return its computed allow.
	// The trigger is narrowly scoped to this request and removed immediately.
	authorizer.service.RuleSetResolver = governanceProcessRuleSetResolver{db: db}
	authorizer.service.FactProviders = []policy.AuthorizationFactProvider{governanceNegativeAllowedFactProvider{}}
	allowControlRequestID := "stage65-negative-audit-allow-control:" + suffix
	allowControlDecision, allowControlResult, allowControlErr := authorizer.authorizeOperationResult(ctx, "trainer", process,
		"process.read", "workflow."+process.GraphID, "", allowControlRequestID)
	if allowControlErr != nil || allowControlDecision.Outcome != policy.AuthorizationAllowed || allowControlResult.AuditID <= 0 {
		t.Fatalf("audit-failure control did not reach a durable allow: decision=%#v result=%#v error=%v", allowControlDecision, allowControlResult, allowControlErr)
	}
	auditRequestID := "stage65-negative-audit-failure:" + suffix
	functionName := "stage65_reject_auth_audit_" + suffix
	triggerName := "stage65_reject_auth_audit_" + suffix
	functionSQL := fmt.Sprintf(`CREATE FUNCTION public.%s() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
  IF NEW.correlation_id = '%s' THEN
    RAISE EXCEPTION 'E2E simulated authorization audit outage';
  END IF;
  RETURN NEW;
END;
$fn$`, functionName, auditRequestID)
	if _, err := db.ExecContext(ctx, functionSQL); err != nil {
		t.Fatalf("create narrowly scoped audit-failure trigger function: %v", err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON public.policy_authorization_decisions FOR EACH ROW EXECUTE FUNCTION public.%s()`, triggerName, functionName)); err != nil {
		_, _ = db.ExecContext(ctx, fmt.Sprintf(`DROP FUNCTION IF EXISTS public.%s()`, functionName))
		t.Fatalf("create narrowly scoped audit-failure trigger: %v", err)
	}
	triggerCleanup := func() {
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`DROP TRIGGER IF EXISTS %s ON public.policy_authorization_decisions`, triggerName))
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`DROP FUNCTION IF EXISTS public.%s()`, functionName))
	}
	t.Cleanup(triggerCleanup)
	_, auditResult, auditErr := authorizer.authorizeOperationResult(ctx, "trainer", process,
		"process.read", "workflow."+process.GraphID, "", auditRequestID)
	triggerCleanup()
	if auditErr == nil || !strings.Contains(auditErr.Error(), "E2E simulated authorization audit outage") {
		t.Fatalf("audit persistence outage must fail closed, result=%#v error=%v", auditResult, auditErr)
	}
	if auditResult.AuditID != 0 || auditResult.Decision.Outcome != "" {
		t.Fatalf("audit persistence failure returned a decision or audit id: %#v", auditResult)
	}
	assertNoAuthorizationAudit(t, ctx, db, auditRequestID)
}

func containsAuthorizationContext(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func assertNoAuthorizationAudit(t *testing.T, ctx context.Context, db *sql.DB, requestID string) {
	t.Helper()
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.policy_authorization_decisions WHERE correlation_id=$1`, requestID).Scan(&count); err != nil {
		t.Fatalf("check absence of Registry audit for %s: %v", requestID, err)
	}
	if count != 0 {
		t.Fatalf("failed authorization request %s wrote %d audit decisions; want 0", requestID, count)
	}
}
