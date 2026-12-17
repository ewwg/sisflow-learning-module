package notifications

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

type capturedArg struct{ val driver.Value }

func (c *capturedArg) Match(v driver.Value) bool { c.val = v; return true }

func TestInAppSenderPersistsNotificationAndDelivery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	createdAt := &capturedArg{}
	mock.ExpectQuery("INSERT INTO public\\.notifications").
		WithArgs("local-user", "general", "Напоминание", "Текст уведомления", nil, createdAt, "null").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "notification_type", "title", "body", "source_event_id", "created_at", "read_at", "delivery_metadata"}).
			AddRow(int64(7), "local-user", "general", "Напоминание", "Текст уведомления", nil, time.Now().UTC(), nil, `null`))
	mock.ExpectQuery("INSERT INTO public\\.notification_deliveries").
		WithArgs(int64(7), "inapp", "sent", 1, nil, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "notification_id", "channel", "status", "attempt_count", "last_error", "sent_at", "created_at", "updated_at"}).
			AddRow(int64(3), int64(7), "inapp", "sent", 1, nil, time.Now().UTC(), time.Now().UTC(), time.Now().UTC()))

	err = NewInAppSender(db).Send(context.Background(), Message{UserKey: "local-user", Title: "Напоминание", Body: "Текст уведомления"})
	if err != nil {
		t.Fatal(err)
	}
	if ts, ok := createdAt.val.(time.Time); !ok || ts.Location() != time.UTC {
		t.Fatalf("created_at = %#v, want UTC time", createdAt.val)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInAppSenderReturnsDatabaseError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("INSERT INTO public\\.notifications").
		WithArgs("42", "general", "t", "b", nil, sqlmock.AnyArg(), "null").
		WillReturnError(errors.New("db down"))
	err = NewInAppSender(db).Send(context.Background(), Message{UserID: 42, Title: "t", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("expected wrapped database error, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
