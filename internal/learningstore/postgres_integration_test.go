package learningstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// These tests use only a dedicated test DSN. They never fall back to the
// application's DATABASE_URL, because the tests insert and delete test rows.
func openIntegrationRepository(t *testing.T) (*sql.DB, *Repository, string, string, func()) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}

	open := func() *sql.DB {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatalf("open PostgreSQL: %v", err)
		}
		db.SetMaxOpenConns(8)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			db.Close()
			t.Fatalf("ping PostgreSQL: %v", err)
		}
		return db
	}

	db := open()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := "sisflow-it-user-" + suffix
	sessionID := "sisflow-it-session-" + suffix
	_, err := db.Exec(`
		INSERT INTO public.sessions
			(id, session_type, version, status, started_at, metadata, user_id)
		VALUES ($1, 'activity', 1, 'in_progress', now(), '{}'::jsonb, $2)
	`, sessionID, userID)
	if err != nil {
		db.Close()
		t.Fatalf("insert isolated activity session (expected existing public.sessions schema): %v", err)
	}
	repo, err := NewPostgres(db)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	cleanup := func() {
		// Use a fresh connection so cleanup also works after the restart test
		// has deliberately closed the original pool.
		cleanDB := open()
		defer cleanDB.Close()
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_concept_states WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_history_events WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_history_counters WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.sessions WHERE id=$1 AND user_id=$2`, sessionID, userID)
	}
	return db, repo, sessionID, userID, cleanup
}

func integrationEvent(id, conceptID string) HistoryEvent {
	return HistoryEvent{
		EventID: id, EventType: "evidence_observation_recorded", OccurredAt: time.Now().UTC(),
		ConceptID: conceptID, EvidenceID: "evidence-it", Payload: json.RawMessage(`{"observation":{"id":"` + id + `"}}`),
	}
}

func TestPostgresIntegrationAppendDuplicateAndRead(t *testing.T) {
	db, repo, sessionID, _, cleanup := openIntegrationRepository(t)
	defer cleanup()
	defer db.Close()
	ctx := context.Background()

	event := integrationEvent("event-1", "concept-it")
	first, err := repo.AppendHistory(ctx, sessionID, event)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := repo.AppendHistory(ctx, sessionID, event)
	if err != nil {
		t.Fatal(err)
	}
	if duplicate.Sequence != first.Sequence || duplicate.EventID != first.EventID {
		t.Fatalf("duplicate append was not idempotent: first=%+v duplicate=%+v", first, duplicate)
	}
	items, err := repo.ListHistory(ctx, sessionID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Sequence != first.Sequence {
		t.Fatalf("expected exactly one history record, got %+v", items)
	}
}

func TestPostgresIntegrationRejectsConflictingEventIDReuse(t *testing.T) {
	db, repo, sessionID, _, cleanup := openIntegrationRepository(t)
	defer cleanup()
	defer db.Close()
	ctx := context.Background()

	event := integrationEvent("event-conflict", "concept-it")
	if _, err := repo.AppendHistory(ctx, sessionID, event); err != nil {
		t.Fatal(err)
	}
	conflict := event
	conflict.Payload = json.RawMessage(`{"observation":{"id":"forged"}}`)
	if _, err := repo.AppendHistory(ctx, sessionID, conflict); !errors.Is(err, ErrHistoryConflict) {
		t.Fatalf("conflicting EventID reuse error = %v, want ErrHistoryConflict", err)
	}
}

func TestPostgresIntegrationProjectionSurvivesPoolRestartAndReplay(t *testing.T) {
	db, repo, sessionID, _, cleanup := openIntegrationRepository(t)
	defer cleanup()
	ctx := context.Background()
	if _, err := repo.AppendHistory(ctx, sessionID, integrationEvent("event-restart", "concept-restart")); err != nil {
		t.Fatal(err)
	}

	project := func(records []HistoryRecord) (json.RawMessage, time.Time, error) {
		state, err := json.Marshal(map[string]int{"history_count": len(records)})
		return state, time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), err
	}
	if err := repo.ProjectConceptState(ctx, sessionID, "concept-restart", project); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen a new database pool to simulate the persistence boundary across
	// process restart; the durable state must remain readable.
	dsn := os.Getenv("SISFLOW_TEST_DATABASE_URL")
	db2, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	repo2, err := NewPostgres(db2)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := repo2.GetConceptState(ctx, sessionID, "concept-restart")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]int
	if err := json.Unmarshal(stored, &got); err != nil {
		t.Fatal(err)
	}
	if got["history_count"] != 1 {
		t.Fatalf("unexpected persisted snapshot after pool restart: %s", stored)
	}
	if err := repo2.ProjectConceptState(ctx, sessionID, "concept-restart", project); err != nil {
		t.Fatal(err)
	}
	again, err := repo2.GetConceptState(ctx, sessionID, "concept-restart")
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(stored) {
		t.Fatalf("repeated projection changed deterministic snapshot: before=%s after=%s", stored, again)
	}
}

func TestPostgresIntegrationAppendWaitsForProjectionSnapshot(t *testing.T) {
	db, repo, sessionID, _, cleanup := openIntegrationRepository(t)
	defer cleanup()
	defer db.Close()
	ctx := context.Background()
	if _, err := repo.AppendHistory(ctx, sessionID, integrationEvent("event-before", "concept-race")); err != nil {
		t.Fatal(err)
	}

	projectStarted := make(chan struct{})
	releaseProjection := make(chan struct{})
	projectDone := make(chan error, 1)
	var once sync.Once
	go func() {
		projectDone <- repo.ProjectConceptState(ctx, sessionID, "concept-race", func(records []HistoryRecord) (json.RawMessage, time.Time, error) {
			once.Do(func() { close(projectStarted) })
			<-releaseProjection
			state, err := json.Marshal(map[string]int{"history_count": len(records)})
			return state, time.Now().UTC(), err
		})
	}()
	<-projectStarted

	appendDone := make(chan error, 1)
	go func() {
		_, err := repo.AppendHistory(ctx, sessionID, integrationEvent("event-after", "concept-race"))
		appendDone <- err
	}()

	select {
	case err := <-appendDone:
		t.Fatalf("AppendHistory passed the projection advisory lock unexpectedly: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(releaseProjection)
	if err := <-projectDone; err != nil {
		t.Fatal(err)
	}
	if err := <-appendDone; err != nil {
		t.Fatal(err)
	}

	stored, err := repo.GetConceptState(ctx, sessionID, "concept-race")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]int
	if err := json.Unmarshal(stored, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot["history_count"] != 1 {
		t.Fatalf("projection snapshot should include only the event committed before its lock: %s", stored)
	}
}
