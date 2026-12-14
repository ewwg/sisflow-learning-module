package learningprojection

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
)

// TestPostgresIntegrationMasteryProjectionSurvivesRestartAndReplay verifies
// the real History -> Mastery -> ConceptState path against PostgreSQL.
func TestPostgresIntegrationMasteryProjectionSurvivesRestartAndReplay(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}

	openDB := func() *sql.DB {
		t.Helper()
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatalf("open PostgreSQL: %v", err)
		}
		db.SetMaxOpenConns(8)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			_ = db.Close()
			t.Fatalf("ping PostgreSQL: %v", err)
		}
		return db
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := "sisflow-mastery-it-user-" + suffix
	sessionID := "sisflow-mastery-it-session-" + suffix
	db := openDB()
	_, err := db.Exec(`
		INSERT INTO public.sessions
			(id, session_type, version, status, started_at, metadata, user_id)
		VALUES ($1, 'activity', 1, 'in_progress', now(), '{}'::jsonb, $2)
	`, sessionID, userID)
	if err != nil {
		_ = db.Close()
		t.Fatalf("insert isolated activity session: %v", err)
	}

	cleanup := func() {
		cleanDB := openDB()
		defer cleanDB.Close()
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_concept_states WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_history_events WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_history_counters WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.sessions WHERE id=$1 AND user_id=$2`, sessionID, userID)
	}
	defer cleanup()

	repo, err := learningstore.NewPostgres(db)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	ctx := context.Background()
	occurredAt := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	observation := mastery.EvidenceObservation{
		ID: "observation:" + suffix, ConceptID: "skirt_silhouette_identification", EvidenceID: "identify_a_line_silhouette",
		VariantID: "variant-a", AttemptID: "attempt-a", TargetLevel: 1,
		ObservedLevel: 1, Success: true, CreatedAt: occurredAt.Format(time.RFC3339Nano),
	}
	payload, err := json.Marshal(map[string]any{"observation": observation})
	if err != nil {
		t.Fatal(err)
	}
	event := learningstore.HistoryEvent{
		EventID: observation.ID, EventType: mastery.HistoryEvidenceObservationRecorded,
		OccurredAt: occurredAt, ConceptID: observation.ConceptID,
		EvidenceID: observation.EvidenceID, Payload: payload,
	}
	first, err := repo.AppendHistory(ctx, sessionID, event)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := repo.AppendHistory(ctx, sessionID, event)
	if err != nil {
		t.Fatal(err)
	}
	if duplicate.Sequence != first.Sequence || duplicate.EventID != first.EventID {
		t.Fatalf("duplicate append changed identity/sequence: first=%+v duplicate=%+v", first, duplicate)
	}
	history, err := repo.ListHistory(ctx, sessionID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 {
		t.Fatalf("idempotent append must leave one History event, got %d", len(history))
	}

	concept := projectionConcept()
	concept.ID = observation.ConceptID
	concept.Definition.Evidence[0].ID = observation.EvidenceID
	concept.Definition.RequiredEvidence[0].EvidenceID = observation.EvidenceID
	projectedAt := occurredAt.Add(time.Hour)
	beforeRestart, err := RebuildConceptStateFromHistory(ctx, repo, sessionID, concept, projectedAt, 2)
	if err != nil {
		t.Fatal(err)
	}
	if beforeRestart.Level != 1 || len(beforeRestart.EvidenceStates) != 1 || len(beforeRestart.EvidenceStates[0].Observations) != 1 {
		t.Fatalf("unexpected Mastery projection before restart: %+v", beforeRestart)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// A new pool models the persistence boundary across a process restart.
	dbAfterRestart := openDB()
	defer dbAfterRestart.Close()
	repoAfterRestart, err := learningstore.NewPostgres(dbAfterRestart)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := repoAfterRestart.GetConceptState(ctx, sessionID, concept.ID)
	if err != nil {
		t.Fatal(err)
	}
	var restored mastery.ConceptState
	if err := json.Unmarshal(stored, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Level != beforeRestart.Level || len(restored.EvidenceStates) != 1 || len(restored.EvidenceStates[0].Observations) != 1 {
		t.Fatalf("restored ConceptState differs from pre-restart projection: %+v", restored)
	}

	afterReplay, err := RebuildConceptStateFromHistory(ctx, repoAfterRestart, sessionID, concept, projectedAt, 2)
	if err != nil {
		t.Fatal(err)
	}
	if afterReplay.Level != beforeRestart.Level || afterReplay.UpdatedAt != beforeRestart.UpdatedAt {
		t.Fatalf("replay changed ConceptState: before=%+v after=%+v", beforeRestart, afterReplay)
	}
	storedAfterReplay, err := repoAfterRestart.GetConceptState(ctx, sessionID, concept.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(storedAfterReplay) != string(stored) {
		t.Fatalf("replay changed persisted snapshot: before=%s after=%s", stored, storedAfterReplay)
	}
}
