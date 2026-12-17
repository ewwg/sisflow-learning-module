package governance

import (
	"context"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestAssignmentRestartDispatchStatusSeparatesReturnFromResolution(t *testing.T) {
	if got := assignmentRestartDispatchStatus("return"); got != "awaiting_rework" {
		t.Fatalf("return must wait for an explicit rework start, got %q", got)
	}
	for _, reason := range []string{"resolve_blocker", "resolve_clarification", "retry_execution"} {
		if got := assignmentRestartDispatchStatus(reason); got != "awaiting_user" {
			t.Fatalf("%s must preserve the normal start gate, got %q", reason, got)
		}
	}
}

func TestRestartAssignmentDispatchCycleAllocatesFreshExecutionID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT execution_id::text FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid FOR UPDATE`)).
		WithArgs("assignment-1").
		WillReturnRows(sqlmock.NewRows([]string{"execution_id"}).AddRow("old-execution"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE public.governance_assignments
		SET acknowledged_at=NULL,acknowledged_by=NULL,started_at=NULL,started_by=NULL,updated_at=now()
		WHERE id=$1::uuid`)).
		WithArgs("assignment-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`UPDATE public.governance_assignment_dispatch
		SET status=$2, execution_id=gen_random_uuid(), attempts=0, review_attempts=0,
		    available_at=now(), locked_until=NULL, last_error=NULL, updated_at=now()
		WHERE assignment_id=$1::uuid RETURNING execution_id::text`)).
		WithArgs("assignment-1", "awaiting_rework").
		WillReturnRows(sqlmock.NewRows([]string{"execution_id"}).AddRow("new-execution"))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		VALUES($1::uuid,$2::uuid,'dispatch_execution_restarted',$3::jsonb)`)).
		WithArgs("assignment-1", "new-execution", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := restartAssignmentDispatchCycleTx(context.Background(), tx, "assignment-1", "return", "owner"); err != nil {
		t.Fatalf("restart dispatch cycle: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFailedExecutionRetryUsesFreshUserGate(t *testing.T) {
	if got := assignmentRestartDispatchStatus("retry_execution"); got != "awaiting_user" {
		t.Fatalf("retry_execution must require a fresh acknowledgement and Start, got %q", got)
	}
	if _, ok := DefaultCommands().Lookup("assignment.retry_execution"); !ok {
		t.Fatal("assignment.retry_execution must be registered")
	}
}

func TestValidateFailedAssignmentRetryRequiresFailedActiveRunningExecution(t *testing.T) {
	cases := []struct {
		name, assignmentStatus, dispatchStatus, processStatus, node string
		wantErr                                                     bool
	}{
		{"valid execution stage", "assigned", "failed", "running", "execution", false},
		{"valid if stage advance failed", "accepted", "failed", "running", "assignment", false},
		{"not failed", "assigned", "pending", "running", "execution", true},
		{"completed assignment", "completed", "failed", "running", "execution", true},
		{"completed process", "assigned", "failed", "completed", "execution", true},
		{"wrong workflow stage", "assigned", "failed", "running", "report", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateFailedAssignmentRetry(tc.assignmentStatus, tc.dispatchStatus, tc.processStatus, tc.node)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v wantErr=%t", err, tc.wantErr)
			}
		})
	}
}
