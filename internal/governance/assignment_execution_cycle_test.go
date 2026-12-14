package governance

import (
	"context"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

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
		SET status='awaiting_user', execution_id=gen_random_uuid(), attempts=0,
		    available_at=now(), locked_until=NULL, last_error=NULL, updated_at=now()
		WHERE assignment_id=$1::uuid RETURNING execution_id::text`)).
		WithArgs("assignment-1").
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
	if err := restartAssignmentDispatchCycleTx(context.Background(), tx, "assignment-1", "return"); err != nil {
		t.Fatalf("restart dispatch cycle: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
