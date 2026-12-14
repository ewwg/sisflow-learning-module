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
	"github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
)

// This test exercises the real History -> Mastery replay -> ConceptState
// persistence path against PostgreSQL. It uses only an explicitly supplied
// test DSN and creates/deletes rows owned by a unique test user.
func TestPostgresIntegrationRebuildConceptStateFromHistory(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}

	openDB := func() *sql.DB {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatalf("open PostgreSQL: %v", err)
		}
		db.SetMaxOpenConns(4)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			db.Close()
			t.Fatalf("ping PostgreSQL: %v", err)
		}
		return db
	}

	db := openDB()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := "sisflow-d2-user-" + suffix
	sessionID := "sisflow-d2-session-" + suffix
	concepts, err := content.LoadMasteryConcepts("../../learning/content")
	if err != nil {
		db.Close()
		t.Fatalf("load real Concept definitions: %v", err)
	}
	concept, ok := concepts["skirt_silhouette_identification"]
	if !ok {
		db.Close()
		t.Fatal("real Concept skirt_silhouette_identification was not found")
	}
	if len(concept.Definition.RequiredEvidence) == 0 {
		db.Close()
		t.Fatal("real Concept has no RequiredEvidence")
	}
	evidenceID := concept.Definition.RequiredEvidence[0].EvidenceID
	var evidence mastery.EvidenceDefinition
	for _, candidate := range concept.Definition.Evidence {
		if candidate.ID == evidenceID {
			evidence = candidate
			break
		}
	}
	if evidence.ID == "" {
		db.Close()
		t.Fatalf("required Evidence %q was not found in the real Concept", evidenceID)
	}

	_, err = db.Exec(`
		INSERT INTO public.sessions
			(id, session_type, version, status, started_at, metadata, user_id)
		VALUES ($1, 'activity', 1, 'in_progress', now(), '{}'::jsonb, $2)
	`, sessionID, userID)
	if err != nil {
		db.Close()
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
	defer db.Close()

	repo, err := learningstore.NewPostgres(db)
	if err != nil {
		t.Fatal(err)
	}

	baseTime := time.Date(2026, 11, 20, 20, 0, 0, 0, time.UTC)
	for i := 0; i < evidence.Sufficiency.MinSuccesses; i++ {
		occurredAt := baseTime.Add(time.Duration(i) * time.Minute)
		observation := mastery.EvidenceObservation{
			ID:            fmt.Sprintf("observation-%s-%d", suffix, i),
			ConceptID:     concept.ID,
			EvidenceID:    evidenceID,
			VariantID:     fmt.Sprintf("variant-d2-%d", i),
			AttemptID:     fmt.Sprintf("attempt-d2-%d", i),
			TargetLevel:   1,
			ObservedLevel: 1,
			Success:       true,
			CreatedAt:     occurredAt.Format(time.RFC3339Nano),
		}
		payload, marshalErr := json.Marshal(map[string]any{"observation": observation})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		_, appendErr := repo.AppendHistory(context.Background(), sessionID, learningstore.HistoryEvent{
			EventID:    fmt.Sprintf("event-%s-%d", suffix, i),
			EventType:  mastery.HistoryEvidenceObservationRecorded,
			OccurredAt: occurredAt,
			ConceptID:  concept.ID,
			EvidenceID: evidenceID,
			Payload:    payload,
		})
		if appendErr != nil {
			t.Fatalf("append Evidence observation %d to History: %v", i, appendErr)
		}
	}

	now := baseTime.Add(time.Hour)
	first, err := RebuildConceptStateFromHistory(context.Background(), repo, sessionID, concept, now, 2)
	if err != nil {
		t.Fatalf("rebuild ConceptState from PostgreSQL History: %v", err)
	}
	if first.ConceptID != concept.ID || first.Level != 0 || len(first.EvidenceStates) != len(concept.Definition.Evidence) {
		t.Fatalf("unexpected replayed ConceptState: %+v", first)
	}
	var replayedEvidence *mastery.EvidenceState
	for i := range first.EvidenceStates {
		if first.EvidenceStates[i].EvidenceID == evidenceID {
			replayedEvidence = &first.EvidenceStates[i]
			break
		}
	}
	if replayedEvidence == nil || replayedEvidence.Status != "verified" || replayedEvidence.Level != 1 {
		t.Fatalf("required Evidence was not mastered by replay: %+v", replayedEvidence)
	}
	if len(replayedEvidence.Observations) != evidence.Sufficiency.MinSuccesses {
		t.Fatalf("replay did not retain all qualifying observations: %+v", replayedEvidence.Observations)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close first PostgreSQL pool: %v", err)
	}

	// A new pool simulates a process restart. Read the durable snapshot first,
	// then replay the same immutable History and require byte-stable JSON.
	db2 := openDB()
	defer db2.Close()
	repo2, err := learningstore.NewPostgres(db2)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := repo2.GetConceptState(context.Background(), sessionID, concept.ID)
	if err != nil {
		t.Fatalf("read ConceptState after pool restart: %v", err)
	}
	var persisted mastery.ConceptState
	if err := json.Unmarshal(stored, &persisted); err != nil {
		t.Fatalf("decode persisted ConceptState: %v", err)
	}
	if persisted.ConceptID != first.ConceptID || persisted.Level != first.Level || persisted.UpdatedAt != first.UpdatedAt {
		t.Fatalf("persisted ConceptState differs from replay result: persisted=%+v replay=%+v", persisted, first)
	}

	second, err := RebuildConceptStateFromHistory(context.Background(), repo2, sessionID, concept, now, 2)
	if err != nil {
		t.Fatalf("repeat ConceptState replay after pool restart: %v", err)
	}
	if second.Level != first.Level || second.UpdatedAt != first.UpdatedAt {
		t.Fatalf("replay is not deterministic: first=%+v second=%+v", first, second)
	}
	storedAgain, err := repo2.GetConceptState(context.Background(), sessionID, concept.ID)
	if err != nil {
		t.Fatalf("read ConceptState after repeated replay: %v", err)
	}
	var before, after any
	if err := json.Unmarshal(stored, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(storedAgain, &after); err != nil {
		t.Fatal(err)
	}
	beforeJSON, _ := json.Marshal(before)
	afterJSON, _ := json.Marshal(after)
	if string(beforeJSON) != string(afterJSON) {
		t.Fatalf("persisted snapshot changed after deterministic replay: before=%s after=%s", beforeJSON, afterJSON)
	}
}
