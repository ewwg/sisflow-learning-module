package governance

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
)

// TestPostgresIntegrationPriorityDispatchAndOwnerReview exercises the actual
// PostgreSQL claim/review queries. It requires a dedicated SisFlow test DB with
// Governance migrations and published Organization/Workflow/Policy graphs.
func TestPostgresIntegrationPriorityDispatchAndOwnerReview(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL priority integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	workflowID, workflowVersion := priorityTestGraph(t, ctx, db, GraphWorkflow)
	organizationID, organizationVersion, participantID := priorityTestOrganization(t, ctx, db)
	policyID, policyVersion := priorityTestGraph(t, ctx, db, GraphPolicy)

	// This test calls the real queue consumers. Require an isolated queue so
	// it cannot claim or review work belonging to the running application.
	var participantQueueCount, reviewQueueCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM public.governance_assignment_dispatch q JOIN public.governance_assignments a ON a.id=q.assignment_id WHERE a.assigned_to=$1 AND q.status IN ('pending','processing') AND q.available_at<=now() AND (q.locked_until IS NULL OR q.locked_until<now())`, participantID).Scan(&participantQueueCount); err != nil {
		t.Fatalf("check participant dispatch queue is isolated: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM public.governance_assignment_dispatch WHERE status='awaiting_review' AND available_at<=now() AND (locked_until IS NULL OR locked_until<now())`).Scan(&reviewQueueCount); err != nil {
		t.Fatalf("check Owner Review queue is isolated: %v", err)
	}
	if participantQueueCount != 0 || reviewQueueCount != 0 {
		t.Fatalf("priority integration test requires an isolated test database/queue: participant dispatch rows=%d, awaiting-review rows=%d", participantQueueCount, reviewQueueCount)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var assignmentIDs []string
	var directiveIDs []string
	var processIDs []string
	cleanup := func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		for _, id := range assignmentIDs {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, id)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, id)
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
	defer cleanup()

	// Deliberately make P2 and legacy work older than P1. Priority must win over
	// FIFO; a legacy process without management_delegation.priority is P2.
	claimCases := []struct {
		name     string
		priority string
		age      time.Duration
	}{
		{name: "p1", priority: "P1", age: 5 * time.Second},
		{name: "p2", priority: "P2", age: 30 * time.Second},
		{name: "legacy", priority: "", age: 60 * time.Second},
	}
	claimIDs := make(map[string]string, len(claimCases))
	for _, tc := range claimCases {
		assignmentID := priorityInsertAssignment(t, ctx, db, workflowID, workflowVersion, organizationID, organizationVersion, policyID, policyVersion, participantID, suffix+"-claim-"+tc.name, tc.priority, "assigned", "pending", tc.age, &assignmentIDs, &directiveIDs, &processIDs)
		claimIDs[tc.name] = assignmentID
	}

	engine := NewDispatchEngine(db, NewExecutorRegistry())
	for index, expected := range []string{"p1", "legacy", "p2"} {
		claim, err := engine.claim(ctx, participantID)
		if err != nil {
			t.Fatalf("claim #%d: %v", index+1, err)
		}
		if claim.AssignmentID != claimIDs[expected] {
			t.Fatalf("claim #%d selected %s, want %s (%s); priority order is wrong", index+1, claim.AssignmentID, claimIDs[expected], expected)
		}
	}

	// Owner Review uses the same priority ordering. The callback marks exactly
	// the selected row out of the review queue, allowing the next call to pick
	// the next priority candidate without invoking an AI model.
	reviewCases := []struct {
		name     string
		priority string
		age      time.Duration
	}{
		{name: "p1", priority: "P1", age: 5 * time.Second},
		{name: "p2", priority: "P2", age: 30 * time.Second},
		{name: "legacy", priority: "", age: 60 * time.Second},
	}
	reviewIDs := make(map[string]string, len(reviewCases))
	for _, tc := range reviewCases {
		assignmentID := priorityInsertAssignment(t, ctx, db, workflowID, workflowVersion, organizationID, organizationVersion, policyID, policyVersion, participantID, suffix+"-review-"+tc.name, tc.priority, "result_submitted", "awaiting_review", tc.age, &assignmentIDs, &directiveIDs, &processIDs)
		reviewIDs[tc.name] = assignmentID
	}

	var reviewed []string
	engine.OnResultSubmitted = func(reviewCtx context.Context, assignment Assignment) error {
		reviewed = append(reviewed, assignment.ID)
		_, err := db.ExecContext(reviewCtx, `UPDATE public.governance_assignment_dispatch SET status='not_dispatchable',locked_until=NULL,updated_at=now() WHERE assignment_id=$1::uuid AND status='awaiting_review'`, assignment.ID)
		return err
	}
	for i := 0; i < 3; i++ {
		processed, err := engine.reviewPendingOnce(ctx)
		if err != nil {
			t.Fatalf("Owner Review iteration %d: %v", i+1, err)
		}
		if !processed {
			t.Fatalf("Owner Review stopped after %d candidates", i)
		}
	}
	wantReview := []string{reviewIDs["p1"], reviewIDs["legacy"], reviewIDs["p2"]}
	if len(reviewed) != len(wantReview) {
		t.Fatalf("review callback count=%d, want %d; got %v", len(reviewed), len(wantReview), reviewed)
	}
	for i := range wantReview {
		if reviewed[i] != wantReview[i] {
			t.Fatalf("Owner Review order[%d]=%s, want %s; got %v", i, reviewed[i], wantReview[i], reviewed)
		}
	}
}

func priorityTestGraph(t *testing.T, ctx context.Context, db *sql.DB, kind GraphType) (string, int) {
	t.Helper()
	var id string
	var version int
	err := db.QueryRowContext(ctx, `SELECT graph_id,version FROM public.governance_graph_definitions WHERE graph_type=$1 AND status='published' ORDER BY version DESC LIMIT 1`, string(kind)).Scan(&id, &version)
	if err != nil {
		t.Skipf("priority integration test requires a published %s graph: %v", kind, err)
	}
	return id, version
}

func priorityTestOrganization(t *testing.T, ctx context.Context, db *sql.DB) (string, int, string) {
	t.Helper()
	var sourceID string
	var sourceVersion int
	var raw []byte
	err := db.QueryRowContext(ctx, `SELECT graph_id,version,definition FROM public.governance_graph_definitions WHERE graph_type='organization' AND status='published' ORDER BY version DESC,graph_id LIMIT 1`).Scan(&sourceID, &sourceVersion, &raw)
	if err != nil {
		t.Skipf("priority integration test requires a published Organization Graph: %v", err)
	}
	var org OrganizationGraph
	if err := json.Unmarshal(raw, &org); err != nil {
		t.Fatalf("decode Organization Graph %s@v%d: %v", sourceID, sourceVersion, err)
	}

	// Do not depend on production having an AI participant configured. Create
	// a separate immutable test Organization Graph with one synthetic agent.
	// The graph is deterministic per source version and safely reused on reruns.
	const participantID = "priority-integration-agent"
	const roleID = "priority-integration-role"
	const assignmentID = "priority-integration-role-assignment"
	orgID := fmt.Sprintf("priority-dispatch-integration-v%d", sourceVersion)
	org.ID = orgID
	org.Version = 1
	org.Participants = append(org.Participants, Participant{
		ID: participantID, Kind: "agent", DisplayName: "Priority Dispatch Integration Agent", Status: "active",
	})
	org.Roles = append(org.Roles, Role{ID: roleID, Name: "Priority Dispatch Integration", AuthorityLevel: 0})
	org.RoleAssignments = append(org.RoleAssignments, RoleAssignment{
		ID: assignmentID, ParticipantID: participantID, RoleID: roleID, Status: "active",
	})
	definition, err := json.Marshal(org)
	if err != nil {
		t.Fatalf("marshal priority test Organization Graph: %v", err)
	}
	doc := Document{
		ContractVersion: ContractVersion,
		GraphType:       GraphOrganization,
		ID:              orgID,
		Version:         1,
		Definition:      definition,
	}
	if _, err := NewGraphStore(db).EnsurePublished(ctx, doc, "priority-integration-test"); err != nil {
		t.Fatalf("publish isolated priority test Organization Graph: %v", err)
	}
	return orgID, 1, participantID
}

func priorityInsertAssignment(t *testing.T, ctx context.Context, db *sql.DB, workflowID string, workflowVersion int, organizationID string, organizationVersion int, policyID string, policyVersion int, participantID, title, priority, assignmentStatus, dispatchStatus string, age time.Duration, assignmentIDs, directiveIDs, processIDs *[]string) string {
	t.Helper()
	processContext := map[string]any{}
	if priority != "" {
		processContext["management_delegation"] = map[string]any{"priority": priority}
	}
	raw, err := json.Marshal(processContext)
	if err != nil {
		t.Fatal(err)
	}
	var processID string
	err = db.QueryRowContext(ctx, `INSERT INTO public.governance_process_instances(graph_id,graph_version,current_node,status,context,created_by,organization_graph_id,organization_version,policy_graph_id,policy_version) VALUES($1,$2,'execution','running',$3::jsonb,'priority-integration-test',$4,$5,$6,$7) RETURNING id::text`, workflowID, workflowVersion, string(raw), organizationID, organizationVersion, policyID, policyVersion).Scan(&processID)
	if err != nil {
		t.Fatalf("insert priority test process %s: %v", title, err)
	}
	*processIDs = append(*processIDs, processID)
	var directiveID string
	err = db.QueryRowContext(ctx, `INSERT INTO public.governance_directives(process_id,title,body,created_by) VALUES($1::uuid,$2,'Priority dispatch integration fixture','priority-integration-test') RETURNING id::text`, processID, "Priority test "+title).Scan(&directiveID)
	if err != nil {
		t.Fatalf("insert priority test directive %s: %v", title, err)
	}
	*directiveIDs = append(*directiveIDs, directiveID)
	var assignmentID string
	err = db.QueryRowContext(ctx, `INSERT INTO public.governance_assignments(directive_id,process_id,title,instructions,assigned_to,status,created_by,started_at,started_by) VALUES($1::uuid,$2::uuid,$3,'Priority dispatch integration fixture',$4,$5,'priority-integration-test',now(),'priority-integration-test') RETURNING id::text`, directiveID, processID, "Priority test "+title, participantID, assignmentStatus).Scan(&assignmentID)
	if err != nil {
		t.Fatalf("insert priority test assignment %s: %v", title, err)
	}
	*assignmentIDs = append(*assignmentIDs, assignmentID)
	_, err = db.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch SET status=$2,available_at=now()-($3 * interval '1 second'),locked_until=NULL,updated_at=now() WHERE assignment_id=$1::uuid`, assignmentID, dispatchStatus, int(age.Seconds()))
	if err != nil {
		t.Fatalf("prepare priority test dispatch row %s: %v", title, err)
	}
	return assignmentID
}
