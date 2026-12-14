package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/sisflow/learning-module/internal/config"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestNewServerIDIsUUIDAndUnique(t *testing.T) {
	id1, err := newServerID()
	if err != nil {
		t.Fatal(err)
	}
	id2, err := newServerID()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(id1) {
		t.Fatalf("not a UUIDv4: %q", id1)
	}
	if id1 == id2 {
		t.Fatal("generated duplicate IDs")
	}
}

func TestJournalIdempotencyByClientRequestID(t *testing.T) {
	actions := []json.RawMessage{
		json.RawMessage(`{"action":"submit","clientRequestId":"req-1","serverAttemptId":"attempt-1"}`),
	}
	if !journalHasRequestID(actions, "req-1") {
		t.Fatal("request ID not found")
	}
	if journalHasRequestID(actions, "req-2") {
		t.Fatal("unexpected request ID match")
	}
}

func TestAddActionMetadataPersistsAttemptAndTimestamp(t *testing.T) {
	at := time.Date(2026, 11, 4, 20, 0, 0, 0, time.UTC)
	got, err := addActionMetadata(json.RawMessage(`{"action":"submit","elementId":"q1","optionId":"a"}`), "request-1", "client-attempt-1", "attempt-1", at)
	if err != nil {
		t.Fatal(err)
	}
	var action map[string]any
	if err := json.Unmarshal(got, &action); err != nil {
		t.Fatal(err)
	}
	if action["clientRequestId"] != "request-1" || action["clientAttemptId"] != "client-attempt-1" || action["serverAttemptId"] != "attempt-1" {
		t.Fatalf("metadata missing: %s", got)
	}
	if action["_recordedAt"] == nil {
		t.Fatalf("recorded timestamp missing: %s", got)
	}
}

func TestRestoreFromJournalRebuildsServerAttemptHistory(t *testing.T) {
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		t.Fatalf("change to project root: %v", err)
	}
	defer os.Chdir(oldDir)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	app := &learningApp{
		resources: cfg.Store,
		registry:  cfg.Registry,
		materials: learningruntime.NewMemoryMaterialRepository(nil),
		policy:    learningruntime.DefaultPhotoPolicy(),
	}
	at := "2026-11-04T20:25:44Z"
	actions := []json.RawMessage{
		json.RawMessage(`{"action":"jump","answer":"u-q-a-line"}`),
		json.RawMessage(`{"action":"submit","elementId":"task","answer":"a","serverAttemptId":"attempt-uuid-1","clientRequestId":"request-1","clientAttemptId":"client-attempt-1","clientAttemptId":"client-attempt-1","_recordedAt":"` + at + `"}`),
	}
	session, _, err := app.restoreFromJournal("attempt-test", "skirt-silhouette-mvp", actions)
	if err != nil {
		t.Fatalf("restore journal: %v", err)
	}
	history := session.Runtime.AttemptsHistory()
	if len(history) != 1 {
		t.Fatalf("attempt history length=%d, want 1", len(history))
	}
	got := history[0]
	if got.ID != "attempt-uuid-1" || got.ClientAttemptID != "client-attempt-1" || got.UnitID != "u-q-a-line" || got.ExerciseID != "ex-a-line" || !got.Correct {
		t.Fatalf("unexpected attempt record: %+v", got)
	}
	want, _ := time.Parse(time.RFC3339, at)
	if !got.SubmittedAt.Equal(want) {
		t.Fatalf("submittedAt=%s, want %s", got.SubmittedAt, want)
	}
}
