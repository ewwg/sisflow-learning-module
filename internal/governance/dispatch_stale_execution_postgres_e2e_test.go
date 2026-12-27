package governance

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

type staleClaimCountingExecutor struct{ calls int }

func (e *staleClaimCountingExecutor) Execute(context.Context, ExecutionRequest) (ExecutionOutcome, error) {
	e.calls++
	return ExecutionOutcome{Result: []byte(`{"unexpected":true}`)}, nil
}

// TestDispatchStaleExecutionClaimPostgresE2E proves that a claim from an old
// execution cycle cannot invoke an executor or mark the currently active cycle
// failed. The assignment and dispatch row are isolated PostgreSQL fixtures.
func TestDispatchStaleExecutionClaimPostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run stale Dispatch claim PostgreSQL E2E")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(6)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	workflowID, workflowVersion := priorityTestGraph(t, ctx, db, GraphWorkflow)
	organizationID, organizationVersion, participantID := priorityTestOrganization(t, ctx, db)
	policyID, policyVersion := priorityTestGraph(t, ctx, db, GraphPolicy)

	suffix := fmt.Sprintf("stage6-stale-%d", time.Now().UnixNano())
	var assignmentIDs, directiveIDs, processIDs []string
	cleanup := func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		for _, id := range assignmentIDs {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_schedule_slots WHERE assignment_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignments WHERE id=$1::uuid`, id)
		}
		for _, id := range directiveIDs {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directive_events WHERE directive_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directives WHERE id=$1::uuid`, id)
		}
		for _, id := range processIDs {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_events WHERE process_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_instances WHERE id=$1::uuid`, id)
		}
	}
	t.Cleanup(cleanup)

	assignmentID := priorityInsertAssignment(t, ctx, db,
		workflowID, workflowVersion, organizationID, organizationVersion,
		policyID, policyVersion, participantID, suffix, "P2", "assigned", "processing", 0,
		&assignmentIDs, &directiveIDs, &processIDs)

	// Keep the fixture leased so a concurrently running application worker
	// cannot claim it; this test invokes executeClaim directly with a stale ID.
	if _, err := db.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET locked_until=now()+interval '10 minutes' WHERE assignment_id=$1::uuid`, assignmentID); err != nil {
		t.Fatalf("lease isolated stale-claim fixture: %v", err)
	}

	var currentExecutionID string
	if err := db.QueryRowContext(ctx, `SELECT execution_id::text FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, assignmentID).Scan(&currentExecutionID); err != nil {
		t.Fatalf("read active execution ID: %v", err)
	}
	var beforeEventCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, assignmentID).Scan(&beforeEventCount); err != nil {
		t.Fatalf("count dispatch events before stale claim: %v", err)
	}

	executor := &staleClaimCountingExecutor{}
	registry := NewExecutorRegistry()
	if err := registry.Register(participantID, executor); err != nil {
		t.Fatalf("register counting executor: %v", err)
	}
	engine := NewDispatchEngine(db, registry)
	staleClaim := dispatchClaim{
		AssignmentID:  assignmentID,
		ParticipantID: participantID,
		ExecutionID:   "00000000-0000-0000-0000-000000000001",
		Attempts:      1,
	}
	if staleClaim.ExecutionID == currentExecutionID {
		t.Fatal("test fixture unexpectedly generated the stale claim execution ID")
	}
	if err := engine.executeClaim(ctx, staleClaim); err == nil ||
		!strings.Contains(err.Error(), "execution id no longer matches the active assignment cycle") {
		t.Fatalf("stale Dispatch claim must be rejected before execution, got %v", err)
	}
	if executor.calls != 0 {
		t.Fatalf("stale Dispatch claim invoked executor %d times; want 0", executor.calls)
	}

	var afterStatus, afterExecutionID string
	var afterEventCount int
	if err := db.QueryRowContext(ctx, `SELECT status,execution_id::text FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, assignmentID).Scan(&afterStatus, &afterExecutionID); err != nil {
		t.Fatalf("read active dispatch cycle after stale claim: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, assignmentID).Scan(&afterEventCount); err != nil {
		t.Fatalf("count dispatch events after stale claim: %v", err)
	}
	if afterStatus != "processing" || afterExecutionID != currentExecutionID || afterEventCount != beforeEventCount {
		t.Fatalf("stale claim changed active cycle: status=%q execution_id=%q events=%d; want processing/%q/%d",
			afterStatus, afterExecutionID, afterEventCount, currentExecutionID, beforeEventCount)
	}
}
