package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
)

// TestGovernanceAssignmentReviewScopePostgresE2E proves that a review callback
// bound to one assignment cannot act on another persisted assignment. The
// mismatch must be rejected before Registry evaluation or lifecycle mutation.
func TestGovernanceAssignmentReviewScopePostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Governance assignment-review PostgreSQL E2E")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	loadGraph := func(kind governance.GraphType) (string, int) {
		t.Helper()
		var id string
		var version int
		if err := db.QueryRowContext(ctx, `
			SELECT graph_id,version FROM public.governance_graph_definitions
			WHERE graph_type=$1 AND status='published'
			ORDER BY version DESC,graph_id LIMIT 1`, string(kind)).Scan(&id, &version); err != nil {
			t.Skipf("published %s graph is required: %v", kind, err)
		}
		return id, version
	}
	workflowID, workflowVersion := loadGraph(governance.GraphWorkflow)
	organizationID, organizationVersion := loadGraph(governance.GraphOrganization)
	policyID, policyVersion := loadGraph(governance.GraphPolicy)

	var suffix string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text,'-','')`).Scan(&suffix); err != nil {
		t.Fatalf("generate fixture suffix: %v", err)
	}
	var processID, directiveID, targetAssignmentID, boundAssignmentID string
	cleanup := func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		if targetAssignmentID != "" {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, targetAssignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, targetAssignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, targetAssignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_schedule_slots WHERE assignment_id=$1::uuid`, targetAssignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignments WHERE id=$1::uuid`, targetAssignmentID)
		}
		if directiveID != "" {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directive_events WHERE directive_id=$1::uuid`, directiveID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directives WHERE id=$1::uuid`, directiveID)
		}
		if processID != "" {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_events WHERE process_id=$1::uuid`, processID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_instances WHERE id=$1::uuid`, processID)
		}
	}
	t.Cleanup(cleanup)

	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.governance_process_instances
			(graph_id,graph_version,current_node,status,context,created_by,
			 organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES($1,$2,'execution','running','{}'::jsonb,$3,$4,$5,$6,$7)
		RETURNING id::text`, workflowID, workflowVersion, "stage6-review-e2e-"+suffix,
		organizationID, organizationVersion, policyID, policyVersion).Scan(&processID); err != nil {
		t.Fatalf("insert isolated review process: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.governance_directives(process_id,title,body,created_by)
		VALUES($1::uuid,$2,$3,$4) RETURNING id::text`, processID,
		"Stage 6 review E2E "+suffix, "Isolated PostgreSQL review-scope fixture", "stage6-review-e2e").Scan(&directiveID); err != nil {
		t.Fatalf("insert isolated review directive: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.governance_assignments
			(directive_id,process_id,title,instructions,assigned_to,status,created_by,result)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,'result_submitted',$6,$7::jsonb)
		RETURNING id::text`, directiveID, processID, "Stage 6 review target "+suffix,
		"Must remain unchanged when a different assignment is reviewed", "stage6-review-e2e-agent",
		"stage6-review-e2e", `{"fixture":true}`).Scan(&targetAssignmentID); err != nil {
		t.Fatalf("insert submitted review target: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT gen_random_uuid()::text`).Scan(&boundAssignmentID); err != nil {
		t.Fatalf("generate distinct callback assignment ID: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='awaiting_review',locked_until=NULL,available_at=now(),updated_at=now()
		WHERE assignment_id=$1::uuid`, targetAssignmentID); err != nil {
		t.Fatalf("put review target into awaiting_review: %v", err)
	}

	var beforeAssignmentStatus, beforeDispatchStatus string
	var beforeEventCount int
	if err := db.QueryRowContext(ctx, `SELECT status FROM public.governance_assignments WHERE id=$1::uuid`, targetAssignmentID).Scan(&beforeAssignmentStatus); err != nil {
		t.Fatalf("read target assignment before callback: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT status FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, targetAssignmentID).Scan(&beforeDispatchStatus); err != nil {
		t.Fatalf("read target dispatch before callback: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, targetAssignmentID).Scan(&beforeEventCount); err != nil {
		t.Fatalf("count target assignment events before callback: %v", err)
	}

	runtime := NewGovernanceRuntime(db, governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: organizationID, Version: organizationVersion},
		Policy:       governance.GraphReference{GraphID: policyID, Version: policyVersion},
		Workflow:     governance.GraphReference{GraphID: workflowID, Version: workflowVersion},
	})
	if runtime == nil || runtime.Store == nil {
		t.Fatal("PostgreSQL Governance runtime did not initialize")
	}
	command, err := json.Marshal(governanceToolArgs{
		Operation: "assignment_action", AssignmentID: targetAssignmentID, Action: "approve",
	})
	if err != nil {
		t.Fatalf("encode review command: %v", err)
	}
	reviewCtx := WithGovernanceAssignmentReview(ctx, boundAssignmentID)
	if _, err := runtime.Execute(reviewCtx, Role(""), string(command)); err == nil ||
		!strings.Contains(err.Error(), "automated assignment review is scoped to approve or return assignment") {
		t.Fatalf("callback bound to %s must reject target %s before authorization, got %v", boundAssignmentID, targetAssignmentID, err)
	}

	var afterAssignmentStatus, afterDispatchStatus string
	var afterEventCount int
	if err := db.QueryRowContext(ctx, `SELECT status FROM public.governance_assignments WHERE id=$1::uuid`, targetAssignmentID).Scan(&afterAssignmentStatus); err != nil {
		t.Fatalf("read target assignment after callback: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT status FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, targetAssignmentID).Scan(&afterDispatchStatus); err != nil {
		t.Fatalf("read target dispatch after callback: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, targetAssignmentID).Scan(&afterEventCount); err != nil {
		t.Fatalf("count target assignment events after callback: %v", err)
	}
	if afterAssignmentStatus != beforeAssignmentStatus || afterDispatchStatus != beforeDispatchStatus || afterEventCount != beforeEventCount {
		t.Fatalf("out-of-scope callback mutated target: assignment %q->%q dispatch %q->%q events %d->%d",
			beforeAssignmentStatus, afterAssignmentStatus, beforeDispatchStatus, afterDispatchStatus, beforeEventCount, afterEventCount)
	}
	if beforeAssignmentStatus != "result_submitted" || beforeDispatchStatus != "awaiting_review" {
		t.Fatalf("fixture states assignment=%q dispatch=%q; want result_submitted/awaiting_review", beforeAssignmentStatus, beforeDispatchStatus)
	}
}
