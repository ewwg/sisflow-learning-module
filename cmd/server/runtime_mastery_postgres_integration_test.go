package main

import (
	"context"
	"database/sql"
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

	"github.com/sisflow/learning-module/internal/ai"
	learningcontent "github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

const runtimeMasteryTestCourseID = "skirt-silhouette-mvp"

func openRuntimeMasteryIntegrationDB(t *testing.T, dsn string) *sql.DB {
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

func newRuntimeMasteryIntegrationApp(t *testing.T, db *sql.DB, sessionDir string) *learningApp {
	t.Helper()
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "../.."))

	registryData, err := os.ReadFile(filepath.Join(root, "learning", "registry.json"))
	if err != nil {
		t.Fatalf("read element registry: %v", err)
	}
	registry, err := learningruntime.LoadRegistry(registryData)
	if err != nil {
		t.Fatalf("load element registry: %v", err)
	}
	index, err := learningruntime.LoadCourseIndex(filepath.Join(root, "learning", "courses.index.json"))
	if err != nil {
		t.Fatalf("load course index: %v", err)
	}
	entry, ok := index.Courses[runtimeMasteryTestCourseID]
	if !ok {
		t.Fatalf("course %q is missing from course index", runtimeMasteryTestCourseID)
	}
	entry.Path = filepath.Join(root, "learning", "courses", runtimeMasteryTestCourseID, "config")
	index.Courses[runtimeMasteryTestCourseID] = entry
	resources := learningruntime.NewFileCourseStore(index)

	concepts, err := learningcontent.LoadMasteryConcepts(filepath.Join(root, "learning", "content"))
	if err != nil {
		t.Fatalf("load Mastery Concepts: %v", err)
	}
	if _, ok := concepts["skirt_silhouette_identification"]; !ok {
		t.Fatal("first Concept skirt_silhouette_identification is missing")
	}

	return &learningApp{
		db: db, resources: resources, registry: registry,
		materials: learningruntime.NewMemoryMaterialRepository(nil),
		policy:    learningruntime.DefaultPhotoPolicy(), concepts: concepts,
		stabilityWindowSize: 3, sessions: make(map[string]*learningruntime.Session),
		userOperationAuthorizer: allowRuntimeUserOperationAuthorizer{},
		sessionDir:              sessionDir, journals: make(map[string][]json.RawMessage),
	}
}

func TestPostgresIntegrationHTTPRuntimeToMasterySurvivesRestart(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL HTTP Runtime integration tests")
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := "sisflow-runtime-e2e-user-" + suffix
	sessionID := "sisflow-runtime-e2e-session-" + suffix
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

	sessionDir := t.TempDir()
	app := newRuntimeMasteryIntegrationApp(t, db, sessionDir)
	request := func(handler *learningApp, method, body string) *httptest.ResponseRecorder {
		t.Helper()
		var requestBody *strings.Reader
		if body == "" {
			requestBody = strings.NewReader("")
		} else {
			requestBody = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, "/api/v1/learning/"+runtimeMasteryTestCourseID, requestBody)
		req.Header.Set("X-Session-Id", sessionID)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		recorder := httptest.NewRecorder()
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/learning/", handler.handleLearning)
		mux.ServeHTTP(recorder, req)
		return recorder
	}
	post := func(handler *learningApp, body string) {
		t.Helper()
		response := request(handler, http.MethodPost, body)
		if response.Code != http.StatusOK {
			t.Fatalf("POST learning action failed: status=%d body=%s", response.Code, response.Body.String())
		}
	}

	initial := request(app, http.MethodGet, "")
	if initial.Code != http.StatusOK {
		t.Fatalf("initial Runtime GET failed: status=%d body=%s", initial.Code, initial.Body.String())
	}
	post(app, `{"action":"next"}`)
	post(app, `{"action":"next"}`)

	var exerciseResponse struct {
		Unit *struct {
			ID string `json:"id"`
		} `json:"unit"`
	}
	exerciseScreen := request(app, http.MethodGet, "")
	if exerciseScreen.Code != http.StatusOK {
		t.Fatalf("exercise Runtime GET failed: status=%d body=%s", exerciseScreen.Code, exerciseScreen.Body.String())
	}
	if err := json.Unmarshal(exerciseScreen.Body.Bytes(), &exerciseResponse); err != nil {
		t.Fatalf("decode exercise Runtime response: %v", err)
	}
	if exerciseResponse.Unit == nil || exerciseResponse.Unit.ID != "u-q-a-line" {
		t.Fatalf("expected real A-line exercise unit, got %+v", exerciseResponse.Unit)
	}

	submission := request(app, http.MethodPost, `{"action":"submit","elementId":"task","answer":"a","clientAttemptId":"runtime-e2e-`+suffix+`"}`)
	if submission.Code != http.StatusOK {
		t.Fatalf("HTTP answer submission failed: status=%d body=%s", submission.Code, submission.Body.String())
	}

	// The HTTP handler must persist the server-generated attempt identity in
	// both the in-memory journal and its durable on-disk representation. If it
	// is absent here, restoreFromJournal will synthesize a legacy-attempt ID
	// and replay the submit as a second, differently identified observation.
	journalKey := sessionID + "::" + runtimeMasteryTestCourseID
	assertSubmitAttemptID := func(label string, actions []json.RawMessage) string {
		t.Helper()
		var found string
		for index, raw := range actions {
			var action struct {
				Action          string `json:"action"`
				AttemptID       string `json:"serverAttemptId"`
				ClientAttemptID string `json:"clientAttemptId"`
			}
			if err := json.Unmarshal(raw, &action); err != nil {
				t.Fatalf("decode %s journal action %d: %v; raw=%s", label, index+1, err, raw)
			}
			if action.Action != "submit" {
				continue
			}
			if found != "" {
				t.Fatalf("%s journal contains more than one submit action", label)
			}
			if strings.TrimSpace(action.AttemptID) == "" {
				t.Fatalf("%s journal submit action %d has no serverAttemptId (clientAttemptId=%q): raw=%s", label, index+1, action.ClientAttemptID, raw)
			}
			found = action.AttemptID
		}
		if found == "" {
			t.Fatalf("%s journal has no submit action: %+v", label, actions)
		}
		return found
	}
	inMemoryAttemptID := assertSubmitAttemptID("in-memory after HTTP submit", app.journals[journalKey])
	durableActions, err := app.loadJournal(sessionID, runtimeMasteryTestCourseID)
	if err != nil {
		t.Fatalf("reload durable journal immediately after HTTP submit: %v", err)
	}
	durableAttemptID := assertSubmitAttemptID("on-disk after HTTP submit", durableActions)
	if durableAttemptID != inMemoryAttemptID {
		t.Fatalf("server attempt identity differs between in-memory and durable journal: memory=%q disk=%q", inMemoryAttemptID, durableAttemptID)
	}
	var evaluated struct {
		Evaluation *struct {
			ExerciseID string `json:"exerciseId"`
			Correct    bool   `json:"correct"`
		} `json:"evaluation"`
	}
	if err := json.Unmarshal(submission.Body.Bytes(), &evaluated); err != nil {
		t.Fatalf("decode evaluated HTTP answer: %v", err)
	}
	if evaluated.Evaluation == nil || !evaluated.Evaluation.Correct || evaluated.Evaluation.ExerciseID != "ex-a-line" {
		t.Fatalf("expected backend-correct ex-a-line evaluation, got %+v", evaluated.Evaluation)
	}

	repo, err := learningstore.NewPostgres(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	history, err := repo.ListHistory(ctx, sessionID, 0, 50)
	if err != nil {
		t.Fatalf("read PostgreSQL History after HTTP submit: %v", err)
	}
	if len(history) != 3 {
		t.Fatalf("expected one EvidenceObservation, one SRS review, and one performance event, got %d records: %+v", len(history), history)
	}
	var observationEvent, reviewEvent, performanceEvent *learningstore.HistoryRecord
	for i := range history {
		event := &history[i]
		if event.ConceptID != "skirt_silhouette_identification" || event.EvidenceID != "identify_a_line_silhouette" {
			t.Fatalf("unexpected HTTP-generated History event scope: %+v", *event)
		}
		switch event.EventType {
		case mastery.HistoryEvidenceObservationRecorded:
			if observationEvent != nil {
				t.Fatalf("duplicate EvidenceObservation events: %+v", history)
			}
			observationEvent = event
		case "srs_review_recorded":
			if reviewEvent != nil {
				t.Fatalf("duplicate SRS review events: %+v", history)
			}
			reviewEvent = event
		case "evidence_performance_recorded":
			if performanceEvent != nil {
				t.Fatalf("duplicate Evidence performance events: %+v", history)
			}
			performanceEvent = event
		default:
			t.Fatalf("unexpected HTTP-generated History event: %+v", *event)
		}
	}
	if observationEvent == nil || reviewEvent == nil || performanceEvent == nil {
		t.Fatalf("expected EvidenceObservation, SRS review, and Evidence performance History events: %+v", history)
	}
	var reviewPayload struct {
		Grade int `json:"grade"`
	}
	if err := json.Unmarshal(reviewEvent.Payload, &reviewPayload); err != nil || reviewPayload.Grade != 3 {
		t.Fatalf("correct answer should persist FSRS Good grade: payload=%s grade=%d err=%v", reviewEvent.Payload, reviewPayload.Grade, err)
	}
	reviewStateRaw, err := repo.GetReviewState(ctx, sessionID, "skirt_silhouette_identification", "identify_a_line_silhouette")
	if err != nil {
		t.Fatalf("read projected EvidenceReviewState: %v", err)
	}
	var reviewState struct {
		Reps  int    `json:"reps"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(reviewStateRaw, &reviewState); err != nil {
		t.Fatalf("decode EvidenceReviewState: %v", err)
	}
	if reviewState.Reps != 1 || reviewState.State == "" {
		t.Fatalf("expected one persisted FSRS review, got %+v", reviewState)
	}
	stateBeforeRestart, err := repo.GetConceptState(ctx, sessionID, "skirt_silhouette_identification")
	if err != nil {
		t.Fatalf("read ConceptState after HTTP submit: %v", err)
	}
	var before mastery.ConceptState
	if err := json.Unmarshal(stateBeforeRestart, &before); err != nil {
		t.Fatalf("decode ConceptState before restart: %v", err)
	}
	if before.Level != 0 || len(before.EvidenceStates) != 2 {
		t.Fatalf("unexpected ConceptState after correct HTTP answer: %+v", before)
	}
	var aLineObservationPersisted bool
	for _, evidence := range before.EvidenceStates {
		if evidence.EvidenceID == "identify_a_line_silhouette" {
			if evidence.Level != 0 || evidence.Status != "unverified" || len(evidence.Observations) != 1 {
				t.Fatalf("one successful observation must not satisfy the 4-of-5 Evidence sufficiency policy: %+v", evidence)
			}
			observation := evidence.Observations[0]
			if !observation.Success || observation.ObservedLevel != 1 || observation.TargetLevel != 1 || observation.VariantID != "ex-a-line" {
				t.Fatalf("HTTP answer was not persisted as a successful level-1 A-line observation: %+v", observation)
			}
			aLineObservationPersisted = true
		}
	}
	if !aLineObservationPersisted {
		t.Fatalf("A-line Evidence observation was not persisted from the real HTTP answer: %+v", before.EvidenceStates)
	}

	// Simulate a process restart: discard the in-memory app/session maps and
	// database pool, then restore the same activity session from its journal.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	dbAfterRestart := openRuntimeMasteryIntegrationDB(t, dsn)
	defer dbAfterRestart.Close()
	appAfterRestart := newRuntimeMasteryIntegrationApp(t, dbAfterRestart, sessionDir)
	restored := request(appAfterRestart, http.MethodGet, "")
	if restored.Code != http.StatusOK {
		t.Fatalf("Runtime GET after restart failed: status=%d body=%s", restored.Code, restored.Body.String())
	}
	restoredAttemptID := assertSubmitAttemptID("restored journal after restart", appAfterRestart.journals[journalKey])
	if restoredAttemptID != durableAttemptID {
		t.Fatalf("server attempt identity changed during journal restore: before=%q after=%q", durableAttemptID, restoredAttemptID)
	}

	repoAfterRestart, err := learningstore.NewPostgres(dbAfterRestart)
	if err != nil {
		t.Fatal(err)
	}
	historyAfterRestart, err := repoAfterRestart.ListHistory(ctx, sessionID, 0, 50)
	if err != nil {
		t.Fatalf("read History after restart: %v", err)
	}
	if len(historyAfterRestart) != len(history) {
		t.Fatalf("restart replay duplicated or dropped History events: before=%+v after=%+v", history, historyAfterRestart)
	}
	for i := range history {
		if historyAfterRestart[i].EventID != history[i].EventID || historyAfterRestart[i].EventType != history[i].EventType {
			t.Fatalf("restart replay changed History at index %d: before=%+v after=%+v", i, history[i], historyAfterRestart[i])
		}
	}
	reviewStateAfterRestart, err := repoAfterRestart.GetReviewState(ctx, sessionID, "skirt_silhouette_identification", "identify_a_line_silhouette")
	if err != nil {
		t.Fatalf("read EvidenceReviewState after restart: %v", err)
	}
	if string(reviewStateAfterRestart) != string(reviewStateRaw) {
		t.Fatalf("EvidenceReviewState changed after restart replay: before=%s after=%s", reviewStateRaw, reviewStateAfterRestart)
	}
	stateAfterRestart, err := repoAfterRestart.GetConceptState(ctx, sessionID, "skirt_silhouette_identification")
	if err != nil {
		t.Fatalf("read ConceptState after restart: %v", err)
	}
	var after mastery.ConceptState
	if err := json.Unmarshal(stateAfterRestart, &after); err != nil {
		t.Fatalf("decode ConceptState after restart: %v", err)
	}
	if after.Level != before.Level || len(after.EvidenceStates) != len(before.EvidenceStates) {
		t.Fatalf("ConceptState changed after restart: before=%+v after=%+v", before, after)
	}
	if string(stateAfterRestart) != string(stateBeforeRestart) {
		t.Fatalf("ConceptState snapshot changed after restart replay: before=%s after=%s", stateBeforeRestart, stateAfterRestart)
	}
}

type allowRuntimeUserOperationAuthorizer struct{}

func (allowRuntimeUserOperationAuthorizer) AuthorizeUserOperation(context.Context, string, string, string) (ai.UserOperationAuthorizationDecision, error) {
	return ai.UserOperationAuthorizationDecision{Outcome: "allowed"}, nil
}

type denyRuntimeUserOperationAuthorizer struct{}

func (denyRuntimeUserOperationAuthorizer) AuthorizeUserOperation(context.Context, string, string, string) (ai.UserOperationAuthorizationDecision, error) {
	return ai.UserOperationAuthorizationDecision{Outcome: "not_allowed"}, nil
}

func TestLearningRuntimeHandlerFailsClosedWhenCourseAccessIsDenied(t *testing.T) {
	app := &learningApp{userOperationAuthorizer: denyRuntimeUserOperationAuthorizer{}}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/learning/course-a", nil)
	app.handleLearning(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected fail-closed 403, got %d: %s", response.Code, response.Body.String())
	}
}
