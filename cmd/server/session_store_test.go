package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sisflow/learning-module/internal/config"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestSessionJournalSurvivesReload(t *testing.T) {
	dir := t.TempDir()
	app := &learningApp{sessionDir: dir}
	actions := []json.RawMessage{
		json.RawMessage(`{"action":"submit","elementId":"answer","answer":"a"}`),
		json.RawMessage(`{"action":"next"}`),
	}
	if err := app.saveJournal("browser-session", "skirt-silhouette-mvp", actions); err != nil {
		t.Fatalf("save journal: %v", err)
	}

	path := app.journalPath("browser-session", "skirt-silhouette-mvp")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("journal file not created: %v", err)
	}

	reloaded := &learningApp{sessionDir: dir}
	got, err := reloaded.loadJournal("browser-session", "skirt-silhouette-mvp")
	if err != nil {
		t.Fatalf("load journal: %v", err)
	}
	if len(got) != len(actions) {
		t.Fatalf("got %d actions, want %d", len(got), len(actions))
	}
	if string(got[0]) != string(actions[0]) || string(got[1]) != string(actions[1]) {
		t.Fatalf("journal contents changed: got=%v", got)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("journal stored outside session directory: %s", path)
	}
}

func TestJournalPathDoesNotExposeSessionID(t *testing.T) {
	app := &learningApp{sessionDir: t.TempDir()}
	path := app.journalPath("private-browser-id", "course-a")
	if filepath.Base(path) == "private-browser-id.json" {
		t.Fatal("session id must not be used as the journal filename")
	}
}

func TestRestoreFromJournalReplaysCoursePosition(t *testing.T) {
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
		t.Fatalf("load project config: %v", err)
	}
	app := &learningApp{
		resources: cfg.Store,
		registry:  cfg.Registry,
		materials: learningruntime.NewMemoryMaterialRepository(nil),
		policy:    learningruntime.DefaultPhotoPolicy(),
	}
	recordedAt := "2026-11-01T09:15:30Z"
	actions := []json.RawMessage{
		json.RawMessage(`{"action":"jump","answer":"u-q-a-line","_recordedAt":"` + recordedAt + `"}`),
	}
	session, _, err := app.restoreFromJournal("test-session", "skirt-silhouette-mvp", actions)
	if err != nil {
		t.Fatalf("restore session: %v", err)
	}
	unit, err := session.Runtime.CurrentUnit()
	if err != nil {
		t.Fatalf("get restored unit: %v", err)
	}
	if unit.ID != "u-q-a-line" {
		t.Fatalf("restored unit = %q, want %q", unit.ID, "u-q-a-line")
	}
	wantTime, err := time.Parse(time.RFC3339, recordedAt)
	if err != nil {
		t.Fatal(err)
	}
	report := session.Runtime.LearningReport()
	var replayed int
	for _, event := range report.Timeline {
		if event.Type == "learner_action" || event.Type == "screen_opened" && event.UnitID == "u-q-a-line" || event.Type == "unit_context" && event.UnitID == "u-q-a-line" {
			replayed++
			if !event.At.Equal(wantTime) {
				t.Errorf("replayed event %q timestamp = %s, want %s", event.Type, event.At, wantTime)
			}
		}
	}
	if replayed == 0 {
		t.Fatal("no replay-generated events found in report")
	}
}

func TestRestoreFromJournalReplaysReset(t *testing.T) {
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
		t.Fatalf("load project config: %v", err)
	}
	app := &learningApp{
		resources: cfg.Store,
		registry:  cfg.Registry,
		materials: learningruntime.NewMemoryMaterialRepository(nil),
		policy:    learningruntime.DefaultPhotoPolicy(),
	}
	actions := []json.RawMessage{
		json.RawMessage(`{"action":"jump","answer":"u-q-a-line"}`),
		json.RawMessage(`{"action":"reset"}`),
	}
	session, _, err := app.restoreFromJournal("test-session", "skirt-silhouette-mvp", actions)
	if err != nil {
		t.Fatalf("restore session: %v", err)
	}
	unit, err := session.Runtime.CurrentUnit()
	if err != nil {
		t.Fatalf("get restored unit: %v", err)
	}
	if unit.ID != "u-welcome" {
		t.Fatalf("restored unit = %q, want entry %q", unit.ID, "u-welcome")
	}
}

func TestSessionJournalRejectsCorruption(t *testing.T) {
	dir := t.TempDir()
	app := &learningApp{sessionDir: dir}
	actions := []json.RawMessage{json.RawMessage(`{"action":"next"}`)}
	if err := app.saveJournal("session-a", "course-a", actions); err != nil {
		t.Fatal(err)
	}
	path := app.journalPath("session-a", "course-a")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, []byte(" ")...)
	var journal sessionJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		t.Fatal(err)
	}
	journal.Actions[0] = json.RawMessage(`{"action":"reset"}`)
	corrupt, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.loadJournal("session-a", "course-a"); err == nil {
		t.Fatal("expected checksum error")
	}
}

func TestSessionJournalRejectsIdentityMismatch(t *testing.T) {
	dir := t.TempDir()
	app := &learningApp{sessionDir: dir}
	if err := app.saveJournal("session-a", "course-a", nil); err != nil {
		t.Fatal(err)
	}

	// Keep the lookup key stable, but corrupt the identity stored in the journal.
	// A different session ID normally resolves to a different hashed path and
	// therefore tests a missing journal, not identity validation.
	path := app.journalPath("session-a", "course-a")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var journal sessionJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		t.Fatal(err)
	}
	journal.SessionID = "session-b"
	data, err = json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.loadJournal("session-a", "course-a"); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Fatalf("expected identity mismatch, got %v", err)
	}
}

func TestLegacySessionJournalRemainsReadable(t *testing.T) {
	dir := t.TempDir()
	app := &learningApp{sessionDir: dir}
	path := app.journalPath("session-a", "course-a")
	legacy := []byte(`[ {"action":"next"} ]`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := app.loadJournal("session-a", "course-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || string(got[0]) != `{"action":"next"}` {
		t.Fatalf("unexpected legacy actions: %s", got)
	}
}

func TestDressesTopic14CTGSessionRestoresProgressAfterReload(t *testing.T) {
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
		t.Fatalf("load project config: %v", err)
	}
	const courseID = "dresses-topic-1-4_NEW"
	const sessionID = "dresses-ctg-reload"
	journalDir := t.TempDir()
	app := &learningApp{
		resources:  cfg.Store,
		registry:   cfg.Registry,
		materials:  learningruntime.NewMemoryMaterialRepository(nil),
		policy:     learningruntime.DefaultPhotoPolicy(),
		sessionDir: journalDir,
	}

	// Four lesson continuations, one failed answer/self-loop, then a correct
	// answer and transition into the next exercise.
	actions := []json.RawMessage{
		json.RawMessage(`{"action":"next"}`),
		json.RawMessage(`{"action":"next"}`),
		json.RawMessage(`{"action":"next"}`),
		json.RawMessage(`{"action":"next"}`),
		json.RawMessage(`{"action":"submit","elementId":"task","answer":"b","serverAttemptId":"attempt-wrong"}`),
		json.RawMessage(`{"action":"next"}`),
		json.RawMessage(`{"action":"submit","elementId":"task","answer":"a","serverAttemptId":"attempt-correct"}`),
		json.RawMessage(`{"action":"next"}`),
	}
	if err := app.saveJournal(sessionID, courseID, actions); err != nil {
		t.Fatalf("save session journal: %v", err)
	}

	// A fresh app instance models a server restart. It has no in-memory Session.
	restarted := &learningApp{
		resources:  cfg.Store,
		registry:   cfg.Registry,
		materials:  learningruntime.NewMemoryMaterialRepository(nil),
		policy:     learningruntime.DefaultPhotoPolicy(),
		sessionDir: journalDir,
	}
	session, replayed, err := restarted.restoreSession(sessionID, courseID)
	if err != nil {
		t.Fatalf("restore session after restart: %v", err)
	}
	if len(replayed) != len(actions) {
		t.Fatalf("replayed actions = %d, want %d", len(replayed), len(actions))
	}
	unit, err := session.Runtime.CurrentUnit()
	if err != nil {
		t.Fatalf("read restored current unit: %v", err)
	}
	if unit.ID != "q-shirt-dress" {
		t.Fatalf("restored current unit = %q, want q-shirt-dress", unit.ID)
	}
	if got := len(session.Runtime.AttemptHistory); got != 2 {
		t.Fatalf("restored attempt history = %d, want 2", got)
	}
	snapshot := session.Runtime.Progress.SnapshotWithFinished(unit.ID, session.Runtime.Course.Course.Units, false)
	var category *learningruntime.UnitProgress
	for i := range snapshot.Units {
		if snapshot.Units[i].UnitID == "q-dress-category" {
			category = &snapshot.Units[i]
			break
		}
	}
	if category == nil {
		t.Fatal("restored progress for q-dress-category is missing")
	}
	if category.Attempts != 2 || category.Correct != 1 || category.Incorrect != 1 {
		t.Fatalf("restored category evidence = attempts:%d correct:%d incorrect:%d, want 2/1/1", category.Attempts, category.Correct, category.Incorrect)
	}
	if category.Status != learningruntime.UnitCompleted {
		t.Fatalf("restored category status = %q, want completed", category.Status)
	}
	if snapshot.Skipped != 0 {
		t.Fatalf("restored skipped count = %d, want 0", snapshot.Skipped)
	}
}
