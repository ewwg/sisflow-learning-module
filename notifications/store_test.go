package notifications

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestStoreCreateIsIdempotent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := "runtime-event-123"
	created := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO public\\.notifications").
		WithArgs("local-user", "course", "Course complete", "Done", source, created, `{"url":"/ai?conversation_id=abc\u0026role=trainer"}`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "notification_type", "title", "body", "source_event_id", "created_at", "read_at", "delivery_metadata"}).
			AddRow(int64(11), "local-user", "course", "Course complete", "Done", source, created, nil, `{"url":"/ai?conversation_id=abc\u0026role=trainer"}`))
	item, inserted, err := NewStore(db).Create(context.Background(), Notification{UserID: "local-user", Type: "course", Title: "Course complete", Body: "Done", SourceEventID: &source, CreatedAt: created, Metadata: map[string]interface{}{"url": "/ai?conversation_id=abc&role=trainer"}})
	if err != nil {
		t.Fatal(err)
	}
	if !inserted || item.ID != 11 || item.SourceEventID == nil || *item.SourceEventID != source || item.Metadata["url"] != "/ai?conversation_id=abc&role=trainer" {
		t.Fatalf("unexpected result: %#v inserted=%v", item, inserted)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStoreCreateReturnsExistingOnDuplicate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := "event-duplicate"
	created := time.Now().UTC()
	mock.ExpectQuery("INSERT INTO public\\.notifications").
		WithArgs("local-user", "general", "Title", "Body", source, sqlmock.AnyArg(), "null").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT id, COALESCE\\(recipient_key, user_id::text\\), notification_type").
		WithArgs("local-user", source).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "notification_type", "title", "body", "source_event_id", "created_at", "read_at", "delivery_metadata"}).
			AddRow(int64(5), "local-user", "general", "Title", "Body", source, created, nil, `{}`))
	item, inserted, err := NewStore(db).Create(context.Background(), Notification{UserID: "local-user", Title: "Title", Body: "Body", SourceEventID: &source})
	if err != nil {
		t.Fatal(err)
	}
	if inserted || item.ID != 5 {
		t.Fatalf("duplicate should return existing row: %#v inserted=%v", item, inserted)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStoreMarkReadRequiresOwnership(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec("UPDATE public\\.notifications").WithArgs(int64(9), "local-user").WillReturnResult(sqlmock.NewResult(0, 0))
	err = NewStore(db).MarkRead(context.Background(), "local-user", 9)
	if !errors.Is(err, ErrNotificationNotFound) {
		t.Fatalf("got %v, want ErrNotificationNotFound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
