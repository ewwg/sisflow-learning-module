package governance

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestOwnerReviewRetryDelayIsBoundedExponential(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{1, 30 * time.Second},
		{2, 60 * time.Second},
		{3, 120 * time.Second},
		{4, 240 * time.Second},
		{5, 240 * time.Second},
	}
	for _, tc := range cases {
		if got := ownerReviewRetryDelay(tc.attempt); got != tc.want {
			t.Errorf("attempt %d delay=%s want %s", tc.attempt, got, tc.want)
		}
	}
}

func TestRecordOwnerReviewFailureSchedulesOnlyBeforeLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE public.governance_assignment_dispatch
			SET locked_until=NULL,available_at=now()+($3 * interval '1 second'),last_error=$4,updated_at=now()
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='awaiting_review'`)).
		WithArgs("assignment-1", "execution-1", 240, "review unavailable").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
			VALUES($1::uuid,$2::uuid,'dispatch_review_retry_scheduled',$3::jsonb)`)).
		WithArgs("assignment-1", "execution-1", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := recordOwnerReviewFailure(context.Background(), db, "assignment-1", "execution-1", 4, errors.New("review unavailable")); err != nil {
		t.Fatalf("record review retry: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordOwnerReviewFailureBecomesTerminalAtLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE public.governance_assignment_dispatch
		SET status='review_failed',locked_until=NULL,last_error=$3,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='awaiting_review'`)).
		WithArgs("assignment-1", "execution-1", "review unavailable").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		VALUES($1::uuid,$2::uuid,'dispatch_review_failed',$3::jsonb)`)).
		WithArgs("assignment-1", "execution-1", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := recordOwnerReviewFailure(context.Background(), db, "assignment-1", "execution-1", 5, errors.New("review unavailable")); err != nil {
		t.Fatalf("record terminal review failure: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRetryFailedAssignmentReviewCommandRegistered(t *testing.T) {
	if _, ok := DefaultCommands().Lookup("assignment.retry_review"); !ok {
		t.Fatal("assignment.retry_review must be registered")
	}
}

func TestRestartFailedAssignmentReviewPreservesExecutionID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE public.governance_assignment_dispatch
		SET status='awaiting_review',review_attempts=0,available_at=now(),locked_until=NULL,last_error=NULL,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='review_failed'`)).
		WithArgs("assignment-1", "execution-stable").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		VALUES($1::uuid,$2::uuid,'dispatch_review_restarted',$3::jsonb)`)).
		WithArgs("assignment-1", "execution-stable", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := restartFailedAssignmentReviewTx(context.Background(), tx, "assignment-1", "execution-stable", "owner", 5); err != nil {
		t.Fatalf("restart review: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
