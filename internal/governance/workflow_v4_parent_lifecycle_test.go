package governance

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func loadWorkflowV4ForTest(t *testing.T) WorkflowGraph {
	t.Helper()
	raw, err := os.ReadFile("../../governance/examples/v1/workflow-v4.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph WorkflowGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	if graph.Version != 4 || graph.ID != "management-assignment-lifecycle" {
		t.Fatalf("loaded unexpected workflow %s@v%d", graph.ID, graph.Version)
	}
	if err := validateWorkflow(graph, DefaultCommands()); err != nil {
		t.Fatalf("Workflow v4 is invalid: %v", err)
	}
	return graph
}

func TestWorkflowV4OwnerApprovalCompletesParentProcessInOneTransaction(t *testing.T) {
	graph := loadWorkflowV4ForTest(t)
	runtime := NewWorkflowRuntime(DefaultCommands())

	// AssignmentAction(approve) first resolves report -> evaluation and then
	// evaluation -> finished. The two commands are executed in one DB tx.
	first, err := runtime.Resolve(graph, "report", "workflow.advance", map[string]any{
		"source": "assignment_review", "review_action": "approve",
	})
	if err != nil {
		t.Fatalf("resolve report -> evaluation: %v", err)
	}
	if first.To != "evaluation" {
		t.Fatalf("first approval transition = %q, want evaluation", first.To)
	}
	second, err := runtime.Resolve(graph, first.To, "process.complete", map[string]any{
		"source": "assignment_review", "review_action": "approve",
	})
	if err != nil {
		t.Fatalf("resolve evaluation -> finished: %v", err)
	}
	if second.To != "finished" {
		t.Fatalf("final approval transition = %q, want finished", second.To)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT current_node,status FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`)).
		WithArgs("process-v4").
		WillReturnRows(sqlmock.NewRows([]string{"current_node", "status"}).AddRow("report", "running"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE public.governance_process_instances SET current_node=$2,status=$3,updated_at=now() WHERE id=$1::uuid`)).
		WithArgs("process-v4", "finished", "completed").
		WillReturnResult(sqlmock.NewResult(0, 1))
	for _, tr := range []struct{ from, to, command string }{
		{"report", "evaluation", "workflow.advance"},
		{"evaluation", "finished", "process.complete"},
	} {
		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata)
			VALUES($1::uuid,'transition_resolved',$2,$3,$4,$5,$6::jsonb)`)).
			WithArgs("process-v4", "owner", tr.from, tr.to, tr.command, sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata)
		VALUES($1::uuid,'process_completed',$2,$3,$4,$5,$6::jsonb)`)).
		WithArgs("process-v4", "owner", "report", "finished", "process.complete", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := advancePinnedProcessTx(context.Background(), tx, "process-v4", "owner", graph, DefaultCommands(),
		[]string{"workflow.advance", "process.complete"},
		map[string]any{"source": "assignment_review", "assignment_id": "assignment-v4", "review_action": "approve"})
	if err != nil {
		t.Fatalf("advance parent process after Owner approval: %v", err)
	}
	if got != "finished" {
		t.Fatalf("final process node = %q, want finished", got)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowV4ReturnKeepsParentProcessInExecution(t *testing.T) {
	graph := loadWorkflowV4ForTest(t)
	transition, err := NewWorkflowRuntime(DefaultCommands()).Resolve(graph, "report", "assignment.review_result", map[string]any{
		"source": "assignment_review", "assignment_id": "assignment-v4", "review_action": "return",
	})
	if err != nil {
		t.Fatalf("resolve Owner return transition: %v", err)
	}
	if transition.To != "execution" {
		t.Fatalf("return transition = %q, want execution", transition.To)
	}
}

func TestWorkflowV4AssignmentApprovalAndReturnBranches(t *testing.T) {
	graph := loadWorkflowV4ForTest(t)
	runtime := NewWorkflowRuntime(DefaultCommands())
	cases := []struct {
		name, action, want string
	}{
		{"approve", "approve", "completed"},
		{"return", "return", "assigned"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			transition, err := runtime.Resolve(graph, "result_submitted", "assignment.review_result", map[string]any{"review_action": tc.action})
			if err != nil {
				t.Fatalf("resolve assignment review: %v", err)
			}
			if transition.To != tc.want {
				t.Fatalf("assignment review transition = %q, want %q", transition.To, tc.want)
			}
		})
	}
}
