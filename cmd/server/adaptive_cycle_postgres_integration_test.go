package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/httpapi"
	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/rotation"
)

// This integration test starts with replayable History in PostgreSQL, closes
// the original pool, and then exercises the production next-task handler and
// existing LearningRuntime launcher against the reopened database connection.
func TestPostgresIntegrationAdaptiveCycleAdvancesToLevel2AfterRestart(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL adaptive-cycle integration tests")
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := "sisflow-adaptive-e2e-user-" + suffix
	sessionID := "sisflow-adaptive-e2e-session-" + suffix
	db := openRuntimeMasteryIntegrationDB(t, dsn)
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
		cleanDB := openRuntimeMasteryIntegrationDB(t, dsn)
		defer cleanDB.Close()
		_, _ = cleanDB.Exec(`DELETE FROM public.session_skill_results WHERE session_id=$1`, sessionID)
		_, _ = cleanDB.Exec(`DELETE FROM public.telemetry_events WHERE session_id=$1`, sessionID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_concept_states WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_evidence_review_states WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_history_events WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.learning_history_counters WHERE user_id=$1`, userID)
		_, _ = cleanDB.Exec(`DELETE FROM public.sessions WHERE id=$1 AND user_id=$2`, sessionID, userID)
	}
	defer cleanup()
	defer db.Close()

	ctx := context.Background()
	repo, err := learningstore.NewPostgres(db)
	if err != nil {
		t.Fatal(err)
	}
	conceptID := "skirt_silhouette_identification"
	baseTime := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	for _, item := range []struct {
		evidenceID string
		variantID  string
	}{
		{evidenceID: "identify_a_line_silhouette", variantID: "ex-a-line"},
		{evidenceID: "identify_straight_silhouette", variantID: "ex-straight"},
	} {
		for attempt := 1; attempt <= 4; attempt++ {
			createdAt := baseTime.Add(time.Duration(attempt) * time.Minute)
			observation := mastery.EvidenceObservation{
				ID:        fmt.Sprintf("observation:%s:%d", item.evidenceID, attempt),
				ConceptID: conceptID, EvidenceID: item.evidenceID,
				VariantID:   item.variantID,
				AttemptID:   fmt.Sprintf("attempt:%s:%d", item.evidenceID, attempt),
				TargetLevel: 1, ObservedLevel: 1, Success: true,
				CreatedAt: createdAt.Format(time.RFC3339Nano),
			}
			payload, marshalErr := json.Marshal(map[string]any{"observation": observation})
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			_, appendErr := repo.AppendHistory(ctx, sessionID, learningstore.HistoryEvent{
				EventID:    fmt.Sprintf("observation-event:%s:%d", item.evidenceID, attempt),
				EventType:  mastery.HistoryEvidenceObservationRecorded,
				OccurredAt: createdAt, ConceptID: conceptID, EvidenceID: item.evidenceID,
				Payload: payload,
			})
			if appendErr != nil {
				t.Fatalf("append successful Evidence observation %s #%d: %v", item.evidenceID, attempt, appendErr)
			}
		}
	}

	// Both Evidence items now satisfy the real 4-of-5 level-1 policy. Mark the
	// straight-silhouette item as most recently selected so rotation's normal
	// least-recently-selected tie-breaker deterministically chooses A-line.
	selectionPayload := json.RawMessage(`{"requested_mode":"ADVANCE","target_level":1,"bootstrap":false}`)
	_, err = repo.AppendHistory(ctx, sessionID, learningstore.HistoryEvent{
		EventID: "previous-selection-straight", EventType: "evidence_selected",
		OccurredAt: baseTime.Add(10 * time.Minute), ConceptID: conceptID,
		EvidenceID: "identify_straight_silhouette", Payload: selectionPayload,
	})
	if err != nil {
		t.Fatalf("append prior Evidence selection: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close original PostgreSQL pool: %v", err)
	}
	dbAfterRestart := openRuntimeMasteryIntegrationDB(t, dsn)
	defer dbAfterRestart.Close()
	repoAfterRestart, err := learningstore.NewPostgres(dbAfterRestart)
	if err != nil {
		t.Fatal(err)
	}

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "../.."))
	bundles, err := content.LoadAdaptiveBundles(filepath.Join(root, "learning", "content"))
	if err != nil {
		t.Fatalf("load published adaptive ContentBundles: %v", err)
	}
	appAfterRestart := newRuntimeMasteryIntegrationApp(t, dbAfterRestart, t.TempDir())
	handler := &httpapi.LearningStateHandler{
		Repository:     repoAfterRestart,
		TaskLauncher:   appAfterRestart,
		ContentBundles: bundles,
	}
	body := `{"event_id":"select-a-line-level2-` + suffix + `","task_event_id":"create-a-line-level2-` + suffix + `","task_instance_id":"task-a-line-level2-` + suffix + `","seed":90210,"progression_mode":"ADVANCE","now":"2026-11-28T12:00:00Z","created_at":"2026-11-28T12:00:00Z"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/"+conceptID+"/next-task", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Session-Id", sessionID)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("adaptive next-task after PostgreSQL restart: status=%d body=%s", response.Code, response.Body.String())
	}

	var result struct {
		Status     string           `json:"status"`
		ExerciseID string           `json:"exercise_id"`
		Variant    rotation.Variant `json:"variant"`
		Selection  struct {
			Candidate *rotation.RotationCandidate `json:"candidate"`
		} `json:"selection"`
		Runtime struct {
			TaskInstanceID string `json:"task_instance_id"`
			Unit           struct {
				ID         string `json:"id"`
				ExerciseID string `json:"exerciseId"`
			} `json:"unit"`
		} `json:"runtime"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode adaptive next-task response: %v; body=%s", err, response.Body.String())
	}
	if result.Status != "created" || result.ExerciseID != "ex-a-line-level2" || result.Variant.ID != "ex-a-line-level2" || result.Variant.TargetLevel != 2 {
		t.Fatalf("adaptive selection did not choose the published A-line Level 2 Variant: %+v; body=%s", result, response.Body.String())
	}
	if result.Selection.Candidate == nil || result.Selection.Candidate.CurrentLevel != 1 || result.Selection.Candidate.TargetLevel != 2 {
		t.Fatalf("rotation did not advance from persisted Level 1 to Level 2: %+v", result.Selection.Candidate)
	}
	if result.Runtime.TaskInstanceID != "task-a-line-level2-"+suffix || result.Runtime.Unit.ID != "u-a-line-level2" || result.Runtime.Unit.ExerciseID != "ex-a-line-level2" {
		t.Fatalf("existing LearningRuntime did not launch the Level 2 Unit: %+v", result.Runtime)
	}

	stateRaw, err := repoAfterRestart.GetConceptState(ctx, sessionID, conceptID)
	if err != nil {
		t.Fatalf("read PostgreSQL ConceptState after adaptive selection: %v", err)
	}
	var state mastery.ConceptState
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		t.Fatalf("decode persisted ConceptState: %v", err)
	}
	if state.Level != 1 {
		t.Fatalf("persisted ConceptState level=%d, want 1 after both required Evidence reached Level 1", state.Level)
	}

	history, err := repoAfterRestart.ListHistory(ctx, sessionID, 0, 200)
	if err != nil {
		t.Fatalf("read PostgreSQL History after adaptive task creation: %v", err)
	}
	var selected, taskCreated bool
	for _, record := range history {
		if record.EventID == "select-a-line-level2-"+suffix && record.EventType == "evidence_selected" && record.EvidenceID == "identify_a_line_silhouette" {
			selected = true
		}
		if record.EventID == "create-a-line-level2-"+suffix && record.EventType == "task_instance_created" && record.EvidenceID == "identify_a_line_silhouette" {
			taskCreated = true
		}
	}
	if !selected || !taskCreated {
		t.Fatalf("adaptive selection/TaskInstance History missing after restart: selected=%t task_created=%t history=%+v", selected, taskCreated, history)
	}
}
