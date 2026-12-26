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
)

// TestGovernanceInterdepartmentalInteractionAuthorizationPostgresE2E exercises
// the four processless inter-participant interaction commands through the real
// GovernanceRuntime, PostgreSQL Registry, and append-only authorization audit.
// Test interactions are deliberately retained: governance_interactions and its
// authorization evidence are append-only records. The test never edits or
// deletes existing interactions, processes, graph versions, or audit rows.
func TestGovernanceInterdepartmentalInteractionAuthorizationPostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Governance interaction authorization PostgreSQL E2E")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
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
	if organizationVersion < 7 {
		t.Fatalf("Organization Graph %s@%d is older than required department-head structure v7", organizationID, organizationVersion)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT version FROM public.governance_graph_definitions
		WHERE graph_type='policy' AND graph_id=$1 AND status='published'
		ORDER BY version DESC LIMIT 1`, policyID).Scan(&policyVersion); err != nil {
		t.Fatalf("published Governance Policy Graph %s is required: %v", policyID, err)
	}
	if policyVersion < 19 {
		t.Fatalf("Governance Policy Graph %s@%d is older than Registry interaction policy v19", policyID, policyVersion)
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
		t.Fatalf("verify Governance Registry parity schema: %v", err)
	}

	var suffix string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&suffix); err != nil {
		t.Fatalf("generate isolated E2E suffix: %v", err)
	}
	startedAt := time.Now().UTC().Add(-2 * time.Second)

	execute := func(actor string, role Role, args governanceToolArgs) (any, error) {
		encoded, marshalErr := json.Marshal(args)
		if marshalErr != nil {
			return nil, marshalErr
		}
		execCtx := WithGovernanceParticipant(WithGovernanceInteractionDepth(ctx, 3), actor)
		return runtime.Execute(execCtx, role, string(encoded))
	}

	// The recipient is a published active AI participant. Depth 3 deliberately
	// skips synchronous response waiting for request/consultation while keeping
	// the real authorization, persistence, and dispatch-enqueue paths intact.
	cases := []struct {
		kind      string
		operation string
	}{
		{kind: "message", operation: "governance.message.send"},
		{kind: "request", operation: "governance.request.send"},
		{kind: "recommendation", operation: "governance.recommendation.send"},
		{kind: "consultation", operation: "governance.consultation.open"},
	}
	for _, tc := range cases {
		t.Run(tc.operation, func(t *testing.T) {
			args := governanceToolArgs{
				RecipientID: "trainer",
				Title:       fmt.Sprintf("Stage 6.8 %s %s", tc.kind, suffix),
				Body:        "PostgreSQL E2E authorization and durable dispatch probe.",
				Payload:     map[string]any{"stage": "6.8", "test_suffix": suffix},
			}
			if _, callErr := execute("owner", Role("owner"), governanceToolArgs{Operation: map[string]string{"message": "send_message", "request": "send_request", "recommendation": "send_recommendation", "consultation": "open_consultation"}[tc.kind], RecipientID: args.RecipientID, Title: args.Title, Body: args.Body, Payload: args.Payload}); callErr != nil {
				t.Fatalf("Owner %s to Trainer through GovernanceRuntime: %v", tc.operation, callErr)
			}
			var correlated int
			if err := db.QueryRowContext(ctx, `
				SELECT count(*)
				FROM public.governance_authorization_parity_observations p
				JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
				WHERE p.created_at >= $1 AND p.operation=$2 AND p.actor_id='owner'
				  AND p.target_id='trainer' AND p.registry_outcome='allowed'
				  AND a.correlation_id=p.request_id AND a.operation=p.operation
				  AND a.actor_id=p.actor_id AND a.outcome='allowed'`, startedAt, tc.operation).Scan(&correlated); err != nil {
				t.Fatalf("query correlated Registry audit for %s: %v", tc.operation, err)
			}
			if correlated != 1 {
				t.Fatalf("%s correlated allow/audit rows=%d, want=1", tc.operation, correlated)
			}
		})
	}

	var created, dispatched int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_interactions
		WHERE sender_id='owner' AND recipient_id='trainer' AND title LIKE $1`, "%"+suffix).Scan(&created); err != nil {
		t.Fatalf("count four authorized interactions: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_interaction_dispatch d
		JOIN public.governance_interactions i ON i.id=d.interaction_id
		WHERE i.sender_id='owner' AND i.recipient_id='trainer' AND i.title LIKE $1`, "%"+suffix).Scan(&dispatched); err != nil {
		t.Fatalf("count durable interaction dispatch rows: %v", err)
	}
	if created != 4 || dispatched != 4 {
		t.Fatalf("authorized interactions=%d dispatch rows=%d; want 4/4", created, dispatched)
	}

	// A participant with no matching send grant must be denied before either
	// the immutable interaction or its dispatch row is inserted.
	deniedTitle := "Stage 6.8 denied " + suffix
	_, deniedErr := execute("sissy", Role("learner"), governanceToolArgs{Operation: "send_message",
		RecipientID: "trainer", Title: deniedTitle, Body: "This send must be denied.",
	})
	if deniedErr == nil || !strings.Contains(deniedErr.Error(), "Governance Registry denied operation:") {
		t.Fatalf("learner message.send must be denied by Registry Enforcement, got %v", deniedErr)
	}
	var deniedRows, deniedAudit int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_interactions WHERE title=$1`, deniedTitle).Scan(&deniedRows); err != nil {
		t.Fatalf("verify denied interaction was not inserted: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_authorization_parity_observations p
		JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.created_at >= $1 AND p.operation='governance.message.send'
		  AND p.actor_id='sissy' AND p.target_id='trainer'
		  AND p.registry_outcome='not_allowed' AND a.correlation_id=p.request_id
		  AND a.outcome='not_allowed'`, startedAt).Scan(&deniedAudit); err != nil {
		t.Fatalf("verify correlated Registry denial audit: %v", err)
	}
	if deniedRows != 0 || deniedAudit != 1 {
		t.Fatalf("denied interaction rows=%d denial audit rows=%d; want 0/1", deniedRows, deniedAudit)
	}

	// A repeated reply is rejected by the existing unique (related_id,sender_id)
	// index. The second attempt still receives its own authorization decision,
	// but cannot create a duplicate immutable interaction record.
	originalResult, err := execute("owner", Role("owner"), governanceToolArgs{Operation: "send_message",
		RecipientID: "trainer", Title: "Stage 6.8 reply root " + suffix,
		Body: "Root interaction for reply replay protection.",
	})
	if err != nil {
		t.Fatalf("create reply root interaction: %v", err)
	}
	originalMap, ok := originalResult.(map[string]any)
	if !ok {
		t.Fatalf("unexpected root interaction result type %T", originalResult)
	}
	original, ok := originalMap["interaction"].(governanceInteraction)
	if !ok || original.ID == "" {
		t.Fatalf("root interaction is missing its durable ID: %#v", originalMap["interaction"])
	}
	replyArgs := governanceToolArgs{
		RecipientID: "owner", RelatedID: original.ID,
		Title: "Stage 6.8 reply " + suffix, Body: "Single durable reply for replay protection.",
	}
	if _, err := execute("trainer", Role("trainer"), governanceToolArgs{Operation: "submit_report", RecipientID: replyArgs.RecipientID, RelatedID: replyArgs.RelatedID, Title: replyArgs.Title, Body: replyArgs.Body}); err != nil {
		t.Fatalf("create first related reply: %v", err)
	}
	if _, replayErr := execute("trainer", Role("trainer"), governanceToolArgs{Operation: "submit_report", RecipientID: replyArgs.RecipientID, RelatedID: replyArgs.RelatedID, Title: replyArgs.Title, Body: replyArgs.Body}); replayErr == nil {
		t.Fatal("replayed reply unexpectedly created a second interaction")
	}
	var replyCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id='trainer'`, original.ID).Scan(&replyCount); err != nil {
		t.Fatalf("count durable replies after replay: %v", err)
	}
	if replyCount != 1 {
		t.Fatalf("durable replies after replay=%d, want=1", replyCount)
	}

	// Force only the Registry audit INSERT for Owner -> Trainer message.send to
	// fail. The authorization path must fail closed and must not persist the
	// corresponding Governance interaction or dispatch row.
	functionName := "s68iaf_" + suffix
	triggerName := "s68iat_" + suffix
	functionSQL := fmt.Sprintf(`CREATE FUNCTION public.%s() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF NEW.operation='governance.message.send' AND NEW.actor_id='owner'
       AND NEW.resource_id='trainer' AND NEW.caller='governance.runtime' THEN
        RAISE EXCEPTION 'Stage 6.8 E2E simulated authorization audit outage';
    END IF;
    RETURN NEW;
END;
$fn$`, functionName)
	if _, err := db.ExecContext(ctx, functionSQL); err != nil {
		t.Fatalf("create scoped Registry audit failure function: %v", err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON public.policy_authorization_decisions FOR EACH ROW EXECUTE FUNCTION public.%s()`, triggerName, functionName)); err != nil {
		_, _ = db.ExecContext(ctx, fmt.Sprintf(`DROP FUNCTION IF EXISTS public.%s()`, functionName))
		t.Fatalf("create scoped Registry audit failure trigger: %v", err)
	}
	triggerCleanup := func() {
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`DROP TRIGGER IF EXISTS %s ON public.policy_authorization_decisions`, triggerName))
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`DROP FUNCTION IF EXISTS public.%s()`, functionName))
	}
	defer triggerCleanup()
	auditFailureTitle := "Stage 6.8 audit failure " + suffix
	_, auditErr := execute("owner", Role("owner"), governanceToolArgs{Operation: "send_message",
		RecipientID: "trainer", Title: auditFailureTitle, Body: "This interaction must not be persisted without audit.",
	})
	triggerCleanup()
	if auditErr == nil || !strings.Contains(auditErr.Error(), "Stage 6.8 E2E simulated authorization audit outage") {
		t.Fatalf("Registry audit outage must fail closed, got %v", auditErr)
	}
	var unauditedInteractions, failedParityRows int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_interactions WHERE title=$1`, auditFailureTitle).Scan(&unauditedInteractions); err != nil {
		t.Fatalf("verify audit-failed interaction was not inserted: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.governance_authorization_parity_observations
		WHERE created_at >= $1 AND operation='governance.message.send'
		  AND actor_id='owner' AND target_id='trainer'
		  AND registry_error LIKE '%Stage 6.8 E2E simulated authorization audit outage%'
		  AND registry_audit_id IS NULL`, startedAt).Scan(&failedParityRows); err != nil {
		t.Fatalf("verify auditable Registry failure observation: %v", err)
	}
	if unauditedInteractions != 0 || failedParityRows != 1 {
		t.Fatalf("unaudited interactions=%d failed parity observations=%d; want 0/1", unauditedInteractions, failedParityRows)
	}
}

func TestGovernanceRegistryIndeterminateEnforcementFailsClosed(t *testing.T) {
	err := governanceRegistryEnforcementError(governance.GovernanceRegistryAuthorizationDecision{
		Outcome:   governance.GovernanceAuthorizationIndeterminate,
		Rationale: "E2E/unit control: required authorization fact is not confirmed",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "Governance Registry decision is indeterminate:") {
		t.Fatalf("indeterminate Registry decision must fail closed, got %v", err)
	}
}
