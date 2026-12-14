package notifications

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestHTTPHandlerListsCurrentUsersNotifications(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT id, COALESCE\\(recipient_key, user_id::text\\), notification_type").
		WithArgs("local-user", 50, 0).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "notification_type", "title", "body", "source_event_id", "created_at", "read_at"}))
	h := &HTTPHandler{Store: NewStore(db)}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
	w := httptest.NewRecorder()
	h.Handle(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"notifications":[]`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPHandlerMarksNotificationRead(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec("UPDATE public\\.notifications").WithArgs(int64(12), "local-user").WillReturnResult(sqlmock.NewResult(0, 1))
	h := &HTTPHandler{Store: NewStore(db)}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/12/read", nil)
	w := httptest.NewRecorder()
	h.Handle(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
