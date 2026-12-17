package governance

import (
	"context"
	"errors"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestRetryClaimMakesExecutionFailureTerminal(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE public.governance_assignment_dispatch
		SET status=$2,last_error=NULLIF($3,''),locked_until=NULL,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$4::uuid
		  AND (status='processing' OR status=$2)`)).
		WithArgs("assignment-1", "failed", "executor unavailable", "execution-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		SELECT $1::uuid,$2::uuid,$3,$4::jsonb
		WHERE NOT EXISTS (
			SELECT 1 FROM public.governance_assignment_dispatch_events
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND event_type=$3
		)`)).
		WithArgs("assignment-1", "execution-1", "dispatch_failed", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	engine := &DispatchEngine{DB: db}
	claim := dispatchClaim{AssignmentID: "assignment-1", ExecutionID: "execution-1", Attempts: 1}
	if err := engine.retryClaim(context.Background(), claim, errors.New("executor unavailable")); err != nil {
		t.Fatalf("retryClaim: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
