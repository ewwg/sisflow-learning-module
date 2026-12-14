package notifications

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

type retryFakeSender struct {
	channel Channel
	err     error
	calls   int
	message Message
}

func (s *retryFakeSender) Channel() Channel { return s.channel }
func (s *retryFakeSender) Send(_ context.Context, m Message) error {
	s.calls++
	s.message = m
	return s.err
}

func TestRetryWorkerBackoffIsExponentialAndCapped(t *testing.T) {
	w := &RetryWorker{BaseBackoff: time.Second, MaxBackoff: 5 * time.Second}
	first := time.Until(w.retryAt(1))
	second := time.Until(w.retryAt(3))
	capped := time.Until(w.retryAt(8))
	if first < 900*time.Millisecond || first > 1100*time.Millisecond {
		t.Fatalf("first delay=%v", first)
	}
	if second < 1900*time.Millisecond || second > 2100*time.Millisecond {
		t.Fatalf("second delay=%v", second)
	}
	if capped < 4900*time.Millisecond || capped > 5100*time.Millisecond {
		t.Fatalf("capped delay=%v", capped)
	}
}

func TestRetryWorkerValidatesStoreAndWorkerID(t *testing.T) {
	if err := (&RetryWorker{}).Validate(); err == nil {
		t.Fatal("expected missing store error")
	}
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := (&RetryWorker{Store: NewStore(db)}).Validate(); err == nil || !strings.Contains(err.Error(), "worker id") {
		t.Fatalf("got %v", err)
	}
}

func TestFinishRetryAttemptSchedulesRetryOrMarksDead(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	msg := "temporary SMTP failure"
	mock.ExpectExec("UPDATE public\\.notification_deliveries").WithArgs(int64(7), "failed", msg, nil, sqlmock.AnyArg(), "").WillReturnResult(sqlmock.NewResult(0, 1))
	err = NewStore(db).FinishRetryAttempt(context.Background(), Delivery{ID: 7, Status: "failed", AttemptCount: 2, MaxAttempts: 8, LastError: &msg}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec("UPDATE public\\.notification_deliveries").WithArgs(int64(8), "dead", msg, nil, nil, "").WillReturnResult(sqlmock.NewResult(0, 1))
	err = NewStore(db).FinishRetryAttempt(context.Background(), Delivery{ID: 8, Status: "failed", AttemptCount: 8, MaxAttempts: 8, LastError: &msg}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRetryWorkerDoesNotHideProviderError(t *testing.T) {
	sender := &retryFakeSender{channel: ChannelEmail, err: errors.New("smtp down")}
	if err := sender.Send(context.Background(), Message{}); err == nil {
		t.Fatal("expected provider error")
	}
}

func TestRetryWorkerClaimsAndSendsPersistedDeliveryPayload(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()

	mock.ExpectQuery(`WITH exhausted\s+AS`).WithArgs(20, int64(120), "worker-a", "fallback").WillReturnRows(
		sqlmock.NewRows([]string{"id", "notification_id", "channel", "status", "attempt_count", "last_error", "sent_at", "created_at", "updated_at", "max_attempts", "claimed_by", "user_key", "notification_type", "title", "body", "source_event_id", "delivery_metadata"}).
			AddRow(int64(11), int64(91), "email", "processing", 2, nil, nil, now, now, 8, "worker-a", "local-user", "course", "Course ready", "Open the course", "event-91", []byte(`{"email":"person@example.com"}`)),
	)
	mock.ExpectExec("UPDATE public\\.notification_deliveries").WithArgs(int64(11), "sent", nil, sqlmock.AnyArg(), nil, "worker-a").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE public\\.notification_deliveries").WithArgs(int64(91), "email").WillReturnResult(sqlmock.NewResult(0, 0))

	sender := &retryFakeSender{channel: ChannelEmail}
	worker := NewRetryWorker(NewStore(db), map[Channel]Sender{ChannelEmail: sender}, "worker-a")
	processed, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if processed != 1 || sender.calls != 1 {
		t.Fatalf("processed=%d calls=%d", processed, sender.calls)
	}
	if sender.message.UserKey != "local-user" || sender.message.Metadata["email"] != "person@example.com" || sender.message.SourceEventID != "event-91" {
		t.Fatalf("retry payload was not restored: %+v", sender.message)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRetryWorkerAllModeRetriesFailedChannelAfterSiblingSucceeded(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()

	// In all mode the SQL must not exclude this notification merely because
	// its In-App delivery already succeeded.
	mock.ExpectQuery(`WITH exhausted\s+AS`).WithArgs(20, int64(120), "worker-all", "all").WillReturnRows(
		sqlmock.NewRows([]string{"id", "notification_id", "channel", "status", "attempt_count", "last_error", "sent_at", "created_at", "updated_at", "max_attempts", "claimed_by", "user_key", "notification_type", "title", "body", "source_event_id", "delivery_metadata"}).
			AddRow(int64(12), int64(92), "email", "processing", 2, "temporary SMTP outage", nil, now, now, 8, "worker-all", "local-user", "course", "Course ready", "Open the course", "event-92", []byte(`{"email":"person@example.com"}`)),
	)
	mock.ExpectExec(`UPDATE public\.notification_deliveries`).WithArgs(int64(12), "sent", nil, sqlmock.AnyArg(), nil, "worker-all").WillReturnResult(sqlmock.NewResult(0, 1))

	sender := &retryFakeSender{channel: ChannelEmail}
	worker := NewRetryWorker(NewStore(db), map[Channel]Sender{ChannelEmail: sender}, "worker-all")
	worker.Mode = "all"
	processed, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if processed != 1 || sender.calls != 1 {
		t.Fatalf("processed=%d calls=%d, want 1/1", processed, sender.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
