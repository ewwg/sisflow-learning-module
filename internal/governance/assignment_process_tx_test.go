package governance

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestAdvancePinnedProcessTxCompletesParentWorkflowAtomically(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/workflow.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph WorkflowGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT current_node,status FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`)).
		WithArgs("process-1").
		WillReturnRows(sqlmock.NewRows([]string{"current_node", "status"}).AddRow("execution", "running"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE public.governance_process_instances SET current_node=$2,status=$3,updated_at=now() WHERE id=$1::uuid`)).
		WithArgs("process-1", "finished", "completed").WillReturnResult(sqlmock.NewResult(0, 1))

	transitions := []struct{ from, to, command string }{
		{"execution", "report", "assignment.submit_result"},
		{"report", "evaluation", "workflow.advance"},
		{"evaluation", "finished", "process.complete"},
	}
	for _, tr := range transitions {
		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata)
			VALUES($1::uuid,'transition_resolved',$2,$3,$4,$5,$6::jsonb)`)).
			WithArgs("process-1", "local-user", tr.from, tr.to, tr.command, sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata)
		VALUES($1::uuid,'process_completed',$2,$3,$4,$5,$6::jsonb)`)).
		WithArgs("process-1", "local-user", "execution", "finished", "process.complete", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := advancePinnedProcessTx(context.Background(), tx, "process-1", "local-user", graph, DefaultCommands(),
		[]string{"assignment.submit_result", "workflow.advance", "process.complete"},
		map[string]any{"source": "assignment_review", "review_action": "approve"})
	if err != nil {
		t.Fatalf("advance parent process: %v", err)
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
