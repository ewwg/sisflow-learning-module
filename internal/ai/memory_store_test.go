package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMemoryStoreDirectSearchIsDisabled(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	store := &MemoryStore{DB: db}
	_, _, err = store.SearchWithModel(context.Background(), "local-user", "силуэты", nil, "", 8)
	if err == nil || !strings.Contains(err.Error(), "direct AI Memory search is disabled") {
		t.Fatalf("expected policy-bypass search to be disabled, got %v", err)
	}
	_, _, err = store.Search(context.Background(), "local-user", "силуэты", nil, 8)
	if err == nil || !strings.Contains(err.Error(), "direct AI Memory search is disabled") {
		t.Fatalf("expected legacy search to be disabled, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
