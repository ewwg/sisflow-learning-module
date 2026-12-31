package ai

import (
	"context"
	"database/sql"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/iac"
)

// TestGovernanceRestrictionLifecyclePostgresE2E proves that the IAC-authorized
// restriction application service changes the real shared AuthorizationService
// decision, that revocation restores the baseline decision, and that the
// database-generated lifecycle events remain append-only.
func TestGovernanceRestrictionLifecyclePostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Governance restriction lifecycle PostgreSQL E2E")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(8)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}
	var databaseName, serverAddress string
	if err := db.QueryRowContext(ctx, `SELECT current_database(), COALESCE(inet_server_addr()::text, '')`).
		Scan(&databaseName, &serverAddress); err != nil {
		t.Fatalf("read PostgreSQL isolation identity: %v", err)
	}
	expectedDatabase := strings.TrimSpace(os.Getenv("SISFLOW_STAGE7_TEST_DATABASE_NAME"))
	if expectedDatabase == "" {
		expectedDatabase = "sisflow"
	}
	if databaseName != expectedDatabase {
		t.Skipf("refusing Governance restriction E2E against database %q; expected %q", databaseName, expectedDatabase)
	}
	serverIP := net.ParseIP(serverAddress)
	if serverIP == nil {
		if parsed, _, parseErr := net.ParseCIDR(serverAddress); parseErr == nil {
			serverIP = parsed
		}
	}
	if serverIP == nil || !serverIP.IsLoopback() {
		t.Skipf("refusing Governance restriction E2E against non-loopback PostgreSQL server %q", serverAddress)
	}

	var organizationID, policyID, workflowID string
	var organizationVersion, policyVersion, workflowVersion int
	for _, graph := range []struct {
		graphType string
		graphID   string
		id        *string
		version   *int
	}{
		{"organization", "sisflow-organization", &organizationID, &organizationVersion},
		{"policy", "sisflow-ai-governance-policy", &policyID, &policyVersion},
		{"workflow", "management-assignment-lifecycle", &workflowID, &workflowVersion},
	} {
		if err := db.QueryRowContext(ctx, `
			SELECT graph_id, version
			FROM public.governance_graph_definitions
			WHERE graph_type=$1 AND graph_id=$2 AND status='published'
			ORDER BY version DESC LIMIT 1`, graph.graphType, graph.graphID).
			Scan(graph.id, graph.version); err != nil {
			t.Fatalf("load published %s graph %s: %v", graph.graphType, graph.graphID, err)
		}
	}
	selection := governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: organizationID, Version: organizationVersion},
		Policy:       governance.GraphReference{GraphID: policyID, Version: policyVersion},
		Workflow:     governance.GraphReference{GraphID: workflowID, Version: workflowVersion},
	}
	runtime := NewGovernanceRuntime(db, selection)
	if runtime == nil || runtime.Store == nil {
		t.Fatal("Governance runtime is unavailable")
	}
	iacAuthorizer, err := iac.NewPostgresGovernanceAuthorizer(db, organizationID, policyID)
	if err != nil {
		t.Fatalf("initialize PostgreSQL IAC authorizer: %v", err)
	}
	if err := iacAuthorizer.VerifySchema(ctx, db); err != nil {
		t.Fatalf("verify IAC append-only audit schema: %v", err)
	}
	runtime.Store.SetIACAuthorizer(iacAuthorizer)

	var nonce string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&nonce); err != nil {
		t.Fatalf("generate restriction E2E nonce: %v", err)
	}
	courseID := "stage7-restriction-e2e-" + nonce
	operationID := "stage7.e2e." + nonce + ".restriction-lifecycle"
	authorizer := NewUserOperationAccessAuthorizer(db)
	assertOutcome := func(want string) {
		t.Helper()
		decision, err := authorizer.AuthorizeUserOperation(ctx, operationID, "course", courseID)
		if err != nil {
			t.Fatalf("authorize %s for %s: %v", operationID, courseID, err)
		}
		if decision.Outcome != want {
			t.Fatalf("authorization outcome=%q, want %q; rationale=%q missing=%v", decision.Outcome, want, decision.Rationale, decision.MissingContext)
		}
		if decision.AuditID <= 0 {
			t.Fatal("AuthorizationService decision has no durable audit ID")
		}
	}
	assertOutcome("allowed")

	validUntil := time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339)
	result, err := runtime.applyAccessRestriction(ctx, "regime-control-head", map[string]any{
		"target_subject_id": "sissy",
		"reason":            "Stage 7.4 PostgreSQL lifecycle E2E " + nonce,
		"valid_until":       validUntil,
		"rules": []any{map[string]any{
			"operation_id": operationID, "resource_type": "course",
			"selector_type": "exact", "selector_value": courseID, "effect": "deny",
		}},
	})
	if err != nil {
		t.Fatalf("apply IAC-authorized restriction: %v", err)
	}
	constraintID, _ := result["constraint_id"].(string)
	if constraintID == "" || result["status"] != "active" || result["subject_id"] != "sissy" {
		t.Fatalf("unexpected restriction application result: %#v", result)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, cleanupErr := db.ExecContext(cleanupCtx, `
			UPDATE public.access_control_constraints
			SET status='revoked', closed_at=now(), closed_by='stage7-restriction-e2e-cleanup',
			    closed_reason='automatic cleanup'
			WHERE id=$1::uuid AND status='active'`, constraintID)
		if cleanupErr != nil {
			t.Errorf("revoke leftover Stage 7.4 E2E constraint %s: %v", constraintID, cleanupErr)
		}
	})
	assertOutcome("not_allowed")

	var subjectKind, subjectID, issuedBy, status string
	if err := db.QueryRowContext(ctx, `
		SELECT subject_kind, subject_id, issued_by, status
		FROM public.access_control_constraints WHERE id=$1::uuid`, constraintID).
		Scan(&subjectKind, &subjectID, &issuedBy, &status); err != nil {
		t.Fatalf("read created restriction: %v", err)
	}
	if subjectKind != "participant" || subjectID != "sissy" || issuedBy != "regime-control-head" || status != "active" {
		t.Fatalf("created restriction identity/lifecycle mismatch: %s:%s issuer=%s status=%s", subjectKind, subjectID, issuedBy, status)
	}

	// A participant without the published IAC permission must be denied before
	// any constraint row or lifecycle event is created.
	var constraintsBefore, eventsBefore int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.access_control_constraints`).Scan(&constraintsBefore); err != nil {
		t.Fatalf("count restrictions before unauthorized attempt: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.access_control_constraint_events`).Scan(&eventsBefore); err != nil {
		t.Fatalf("count restriction events before unauthorized attempt: %v", err)
	}
	_, deniedErr := runtime.applyAccessRestriction(ctx, "administrative-apparatus-head", map[string]any{
		"target_subject_id": "sissy", "reason": "unauthorized E2E attempt",
		"valid_until": time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
		"rules": []any{map[string]any{
			"operation_id": operationID, "resource_type": "course",
			"selector_type": "all", "selector_value": "*", "effect": "deny",
		}},
	})
	if deniedErr == nil || !strings.Contains(deniedErr.Error(), "IAC denied restriction") {
		t.Fatalf("unauthorized actor should be denied by IAC, got %v", deniedErr)
	}
	var constraintsAfter, eventsAfter int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.access_control_constraints`).Scan(&constraintsAfter); err != nil {
		t.Fatalf("count restrictions after unauthorized attempt: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.access_control_constraint_events`).Scan(&eventsAfter); err != nil {
		t.Fatalf("count restriction events after unauthorized attempt: %v", err)
	}
	if constraintsAfter != constraintsBefore || eventsAfter != eventsBefore {
		t.Fatalf("unauthorized attempt changed restriction state/audit: constraints %d->%d events %d->%d",
			constraintsBefore, constraintsAfter, eventsBefore, eventsAfter)
	}

	revokeResult, err := runtime.revokeAccessRestriction(ctx, "owner", map[string]any{
		"constraint_id": constraintID, "reason": "Stage 7.4 E2E revocation " + nonce,
	})
	if err != nil {
		t.Fatalf("revoke restriction through IAC: %v", err)
	}
	if revokeResult["status"] != "revoked" {
		t.Fatalf("unexpected revocation result: %#v", revokeResult)
	}
	assertOutcome("allowed")

	var eventRows int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.access_control_constraint_events
		WHERE constraint_id=$1::uuid
		  AND event_type IN ('constraint_created','rule_added','constraint_activated','constraint_revoked')`,
		constraintID).Scan(&eventRows); err != nil {
		t.Fatalf("count restriction lifecycle audit events: %v", err)
	}
	if eventRows != 4 {
		t.Fatalf("restriction lifecycle event count=%d, want 4 (created, rule_added, activated, revoked)", eventRows)
	}
	var badActors int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.access_control_constraint_events
		WHERE constraint_id=$1::uuid
		  AND event_type IN ('constraint_created','rule_added','constraint_activated','constraint_revoked')
		  AND actor_id NOT IN ('regime-control-head','owner')`, constraintID).Scan(&badActors); err != nil {
		t.Fatalf("verify lifecycle audit actors: %v", err)
	}
	if badActors != 0 {
		t.Fatalf("restriction lifecycle audit has %d unexpected actor IDs", badActors)
	}

	// The append-only trigger must reject mutation of the E2E row itself.
	_, appendOnlyErr := db.ExecContext(ctx, `
		UPDATE public.access_control_constraint_events
		SET details = details || '{"tampered":true}'::jsonb
		WHERE constraint_id=$1::uuid AND event_type='constraint_created'`, constraintID)
	if appendOnlyErr == nil {
		t.Fatal("append-only restriction audit accepted UPDATE")
	}
	var finalStatus string
	if err := db.QueryRowContext(ctx, `SELECT status FROM public.access_control_constraints WHERE id=$1::uuid`, constraintID).Scan(&finalStatus); err != nil {
		t.Fatalf("read final restriction status: %v", err)
	}
	if finalStatus != "revoked" {
		t.Fatalf("final restriction status=%q, want revoked", finalStatus)
	}
	t.Logf("Stage 7.4 PostgreSQL E2E passed; constraint=%s subject=participant/sissy apply_actor=regime-control-head revoke_actor=owner events=%d authorization=allowed->not_allowed->allowed", constraintID, eventRows)
}
