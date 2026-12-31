package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/ai"
	"github.com/sisflow/learning-module/internal/config"
	learningcontent "github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/courseauthoring"
	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/httpapi"
	"github.com/sisflow/learning-module/internal/iac"
	"github.com/sisflow/learning-module/internal/learningprojection"
	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/internal/photorepo"
	photoanalysis "github.com/sisflow/learning-module/learning/analysis"
	"github.com/sisflow/learning-module/learning/mastery"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
	"github.com/sisflow/learning-module/learning/skilllevel"
	"github.com/sisflow/learning-module/notifications"
)

type learningApp struct {
	db                      *sql.DB
	resources               learningruntime.ResourceStore
	registry                learningruntime.Registry
	materials               learningruntime.MaterialRepository
	policy                  learningruntime.PhotoPolicy
	behaviorPolicy          learningruntime.BehaviorPolicy
	concepts                map[string]mastery.Concept
	stabilityWindowSize     int
	policyOutbox            *notifications.PolicyOutbox
	aiTriggerDispatcher     *ai.EventTriggerDispatcher
	userOperationAuthorizer ai.UserOperationAuthorizer

	mu         sync.Mutex
	sessions   map[string]*learningruntime.Session
	sessionDir string
	journals   map[string][]json.RawMessage
}

type coreAssignmentExecuteRequest struct {
	AssignmentID     string `json:"assignment_id"`
	AssignmentItemID string `json:"assignment_item_id"`
	UserID           string `json:"user_id"`
	SessionID        string `json:"session_id"`
	CourseID         string `json:"course_id"`
	CourseVersion    string `json:"course_version"`
}

// handleAssignmentExecute is the explicit Core -> SisFlow assignment hand-off.
// Execution itself remains owned by the existing LearningRuntime.

func requireLearningResourceAccess(w http.ResponseWriter, r *http.Request, authorizer ai.UserOperationAuthorizer, operation, resourceType, resourceID string) bool {
	if authorizer == nil {
		http.Error(w, "learning resource AuthorizationService is unavailable", http.StatusServiceUnavailable)
		return false
	}
	decision, err := authorizer.AuthorizeUserOperation(r.Context(), operation, resourceType, resourceID)
	if err != nil {
		http.Error(w, "learning resource authorization could not be evaluated", http.StatusServiceUnavailable)
		return false
	}
	if decision.Outcome != "allowed" {
		http.Error(w, "learning resource access is not allowed", http.StatusForbidden)
		return false
	}
	return true
}

func requireMediaLearningAccess(w http.ResponseWriter, r *http.Request, authorizer ai.UserOperationAuthorizer, assetID string) bool {
	return requireLearningResourceAccess(w, r, authorizer, "material.read", "material", assetID)
}

func (a *learningApp) authorizeCurrentLearningUnit(w http.ResponseWriter, r *http.Request, courseID string, rt *learningruntime.LearningRuntime) bool {
	if rt == nil || a.resources == nil {
		http.Error(w, "learning resource resolver is unavailable", http.StatusServiceUnavailable)
		return false
	}
	unit, err := rt.CurrentUnit()
	if err != nil {
		http.Error(w, "current learning unit is unavailable", http.StatusConflict)
		return false
	}
	if unit.Content != "" {
		if _, err := a.resources.LoadContent(courseID, unit.Content); err != nil {
			http.Error(w, "current learning material is unavailable", http.StatusConflict)
			return false
		}
		if !requireLearningResourceAccess(w, r, a.userOperationAuthorizer, "material.read", "material", unit.Content) {
			return false
		}
	}
	if unit.Exercise == nil {
		return true
	}
	exercise, err := a.resources.LoadExercise(courseID, *unit.Exercise)
	if err != nil {
		http.Error(w, "current learning exercise is unavailable", http.StatusConflict)
		return false
	}
	if !requireLearningResourceAccess(w, r, a.userOperationAuthorizer, "exercise.read", "exercise", exercise.ID) {
		return false
	}
	if exercise.ModuleCode != "" && !requireLearningResourceAccess(w, r, a.userOperationAuthorizer, "module.read", "module", exercise.ModuleCode) {
		return false
	}
	return true
}

func (a *learningApp) authorizeAllCourseLearningResources(w http.ResponseWriter, r *http.Request, courseID string) bool {
	if a.resources == nil {
		http.Error(w, "learning resource resolver is unavailable", http.StatusServiceUnavailable)
		return false
	}
	course, err := a.resources.LoadCourse(courseID)
	if err != nil {
		http.Error(w, "learning course is unavailable", http.StatusNotFound)
		return false
	}
	for _, unit := range course.Units {
		if unit.Content != "" {
			if _, loadErr := a.resources.LoadContent(courseID, unit.Content); loadErr != nil {
				http.Error(w, "learning material is unavailable", http.StatusConflict)
				return false
			}
			if !requireLearningResourceAccess(w, r, a.userOperationAuthorizer, "material.read", "material", unit.Content) {
				return false
			}
		}
		if unit.Exercise == nil {
			continue
		}
		exercise, loadErr := a.resources.LoadExercise(courseID, *unit.Exercise)
		if loadErr != nil {
			http.Error(w, "learning exercise is unavailable", http.StatusConflict)
			return false
		}
		if !requireLearningResourceAccess(w, r, a.userOperationAuthorizer, "exercise.read", "exercise", exercise.ID) {
			return false
		}
		if exercise.ModuleCode != "" && !requireLearningResourceAccess(w, r, a.userOperationAuthorizer, "module.read", "module", exercise.ModuleCode) {
			return false
		}
	}
	return true
}

func (a *learningApp) handleAssignmentExecute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a == nil || a.db == nil {
		http.Error(w, "database is not configured", http.StatusServiceUnavailable)
		return
	}
	var req coreAssignmentExecuteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	for name, value := range map[string]string{
		"assignment_id": req.AssignmentID, "assignment_item_id": req.AssignmentItemID,
		"user_id": req.UserID, "session_id": req.SessionID,
		"course_id": req.CourseID, "course_version": req.CourseVersion,
	} {
		if strings.TrimSpace(value) == "" {
			http.Error(w, name+" is required", http.StatusBadRequest)
			return
		}
	}
	_, err := a.db.Exec(`
		INSERT INTO public.sessions (id, session_type, user_id, status, course_id, metadata)
		VALUES ($1, 'activity', $2, 'in_progress', $5, jsonb_build_object(
			'core_assignment_id', $3::text,
			'core_assignment_item_id', $4::text,
			'governance_assignment_id', $3::text,
			'governance_assignment_item_id', $4::text,
			'governance_course_id', $5::text,
			'governance_course_version', $6::text
		))
		ON CONFLICT (id) DO NOTHING
	`, req.SessionID, req.UserID, req.AssignmentID, req.AssignmentItemID, req.CourseID, req.CourseVersion)
	if err != nil {
		http.Error(w, "create assignment activity session: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// The dispatch execution ID is also the Runtime session ID. Refuse to reuse
	// it for a different assignment/item/course: this is the durable idempotency
	// boundary for retries of one execution cycle.
	var existingUser, existingAssignment, existingItem, existingCourse, existingVersion string
	err = a.db.QueryRow(`
		SELECT user_id,
		       COALESCE(metadata->>'governance_assignment_id',''),
		       COALESCE(NULLIF(metadata->>'governance_assignment_item_id',''), NULLIF(metadata->>'core_assignment_item_id',''), ''),
		       COALESCE(metadata->>'governance_course_id',''),
		       COALESCE(metadata->>'governance_course_version','')
		FROM public.sessions WHERE id=$1
	`, req.SessionID).Scan(&existingUser, &existingAssignment, &existingItem, &existingCourse, &existingVersion)
	if err != nil {
		http.Error(w, "verify assignment activity session: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if existingUser != req.UserID || existingAssignment != req.AssignmentID || existingItem != req.AssignmentItemID ||
		(existingCourse != "" && existingCourse != req.CourseID) ||
		(existingVersion != "" && existingVersion != req.CourseVersion) {
		http.Error(w, "execution_id is already bound to a different assignment payload", http.StatusConflict)
		return
	}
	// Upgrade metadata on a legacy session created before the explicit item
	// hand-off fields were added. The immutable dispatch spec remains source of truth.
	if _, err := a.db.Exec(`UPDATE public.sessions SET course_id=COALESCE(NULLIF(course_id,''),$3), metadata=COALESCE(metadata,'{}'::jsonb) || jsonb_build_object(
		'governance_assignment_item_id',$2::text,
		'governance_course_id',$3::text,
		'governance_course_version',$4::text
	) WHERE id=$1`, req.SessionID, req.AssignmentItemID, req.CourseID, req.CourseVersion); err != nil {
		http.Error(w, "update assignment activity metadata: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// assignment_item_id is the published course's exercise ID. LaunchTask
	// resolves it to exactly one course unit and journals the jump idempotently.
	openedRaw, err := a.LaunchTask(r.Context(), req.SessionID, req.CourseID, req.AssignmentItemID, req.SessionID)
	if err != nil {
		http.Error(w, "start assigned LearningRuntime exercise: "+err.Error(), http.StatusConflict)
		return
	}
	var opened struct {
		Course struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		} `json:"course"`
		TaskExerciseID string `json:"task_exercise_id"`
		TaskUnitID     string `json:"task_unit_id"`
	}
	if err := json.Unmarshal(openedRaw, &opened); err != nil {
		http.Error(w, "decode opened exercise: "+err.Error(), http.StatusBadGateway)
		return
	}
	if opened.Course.ID != req.CourseID || opened.Course.Version != req.CourseVersion || opened.TaskExerciseID != req.AssignmentItemID || strings.TrimSpace(opened.TaskUnitID) == "" {
		http.Error(w, fmt.Sprintf("published assignment target mismatch: requested %s@%s exercise=%s, opened %s@%s exercise=%s", req.CourseID, req.CourseVersion, req.AssignmentItemID, opened.Course.ID, opened.Course.Version, opened.TaskExerciseID), http.StatusConflict)
		return
	}
	// Pin the resolved course Unit as the completion target. The assignment
	// references an exercise ID; Runtime completion events are keyed by UnitID.
	if _, err := a.db.Exec(`UPDATE public.sessions SET metadata=COALESCE(metadata,'{}'::jsonb) || jsonb_build_object('governance_assignment_unit_id',$2::text) WHERE id=$1`, req.SessionID, opened.TaskUnitID); err != nil {
		http.Error(w, "store Governance assignment target unit: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"accepted":           true,
		"assignment_id":      req.AssignmentID,
		"assignment_item_id": req.AssignmentItemID,
		"execution": map[string]string{
			"provider": "sisflow", "session_id": req.SessionID,
			"course_id": opened.Course.ID, "course_version": opened.Course.Version,
			"exercise_id": opened.TaskExerciseID, "unit_id": opened.TaskUnitID,
			"status": "started",
		},
	})
}

type learningRuntimeGovernanceExecutor struct{ app *learningApp }

func (e learningRuntimeGovernanceExecutor) Execute(ctx context.Context, request governance.ExecutionRequest) (governance.ExecutionOutcome, error) {
	if e.app == nil || request.Assignment.Execution == nil {
		return governance.ExecutionOutcome{BlockedReason: "assignment has no Learning Runtime execution specification"}, nil
	}
	spec := request.Assignment.Execution
	payload, err := json.Marshal(coreAssignmentExecuteRequest{
		AssignmentID: request.Assignment.ID, AssignmentItemID: spec.AssignmentItemID,
		UserID: "sissy", SessionID: request.ExecutionID,
		CourseID: spec.CourseID, CourseVersion: spec.CourseVersion,
	})
	if err != nil {
		return governance.ExecutionOutcome{}, err
	}
	recorder := httptest.NewRecorder()
	httpRequest := httptest.NewRequest(http.MethodPost, "/api/v1/assignments/execute", bytes.NewReader(payload)).WithContext(ctx)
	e.app.handleAssignmentExecute(recorder, httpRequest)
	if recorder.Code < 200 || recorder.Code >= 300 {
		return governance.ExecutionOutcome{}, fmt.Errorf("start Learning Runtime returned HTTP %d: %s", recorder.Code, strings.TrimSpace(recorder.Body.String()))
	}
	return governance.ExecutionOutcome{Started: json.RawMessage(recorder.Body.Bytes())}, nil
}

// completeGovernanceAssignmentFromRuntime closes an item-scoped assignment when
// its pinned exercise Unit is successfully completed. Course-wide assignments
// retain the course_completed fallback.
func (a *learningApp) completeGovernanceAssignmentFromRuntime(sessionID, courseID, eventType, eventUnitID string, eventPayload map[string]any) error {
	if a == nil || a.db == nil {
		return nil
	}
	var assignmentID, assignmentItemID, assignmentUnitID, sessionCourseID, sessionCourseVersion, activeExecutionID sql.NullString
	if err := a.db.QueryRow(`
		SELECT NULLIF(s.metadata->>'governance_assignment_id',''),
		       COALESCE(NULLIF(s.metadata->>'governance_assignment_item_id',''), NULLIF(s.metadata->>'core_assignment_item_id','')),
		       NULLIF(s.metadata->>'governance_assignment_unit_id',''),
		       NULLIF(s.metadata->>'governance_course_id',''),
		       NULLIF(s.metadata->>'governance_course_version',''),
		       d.execution_id::text
		FROM public.sessions s
		LEFT JOIN public.governance_assignment_dispatch d
		  ON d.assignment_id = NULLIF(s.metadata->>'governance_assignment_id','')::uuid
		WHERE s.id=$1
	`, sessionID).Scan(&assignmentID, &assignmentItemID, &assignmentUnitID, &sessionCourseID, &sessionCourseVersion, &activeExecutionID); err != nil {
		return err
	}
	if !assignmentID.Valid {
		return nil
	}
	// A return/unblock starts a new execution cycle with a new dispatch ID.
	// Late Runtime events from an older session are ignored.
	if !activeExecutionID.Valid || activeExecutionID.String != sessionID {
		return nil
	}
	store := governance.NewGraphStore(a.db)
	assignment, err := store.GetAssignment(context.Background(), assignmentID.String)
	if err != nil {
		return err
	}
	if assignment.Execution == nil || assignment.Execution.CourseID != courseID ||
		(assignmentItemID.Valid && assignment.Execution.AssignmentItemID != assignmentItemID.String) ||
		(sessionCourseID.Valid && assignment.Execution.CourseID != sessionCourseID.String) ||
		(sessionCourseVersion.Valid && assignment.Execution.CourseVersion != sessionCourseVersion.String) {
		return fmt.Errorf("Runtime completion does not match the active assignment execution specification")
	}

	outcome := "course_completed"
	if assignment.Execution.AssignmentItemID != "" {
		// New sessions pin the Unit when the dispatch launches. For sessions
		// created before that metadata was introduced, recover the target from
		// the immutable exercise ID plus the Runtime completion event. The event
		// must identify the same exercise, a concrete Unit, a correct answer,
		// and a non-skipped completion.
		if !matchesAssignedExerciseCompletion(
			assignment.Execution.AssignmentItemID,
			assignmentUnitID.String,
			eventType,
			eventUnitID,
			eventPayload,
		) {
			return nil
		}
		if !assignmentUnitID.Valid {
			// Backfill the Unit only for this exact active session and immutable
			// assignment item. This makes later replay checks deterministic.
			if _, err := a.db.Exec(`UPDATE public.sessions
				SET metadata=COALESCE(metadata,'{}'::jsonb) || jsonb_build_object('governance_assignment_unit_id',$4::text)
				WHERE id=$1
				  AND metadata->>'governance_assignment_id'=$2
				  AND COALESCE(NULLIF(metadata->>'governance_assignment_item_id',''), NULLIF(metadata->>'core_assignment_item_id',''))=$3
				  AND NULLIF(metadata->>'governance_assignment_unit_id','') IS NULL`,
				sessionID, assignment.ID, assignment.Execution.AssignmentItemID, eventUnitID); err != nil {
				return fmt.Errorf("backfill Governance assignment target Unit: %w", err)
			}
			var pinnedUnitID sql.NullString
			if err := a.db.QueryRow(`SELECT NULLIF(metadata->>'governance_assignment_unit_id','') FROM public.sessions WHERE id=$1`, sessionID).Scan(&pinnedUnitID); err != nil {
				return fmt.Errorf("verify Governance assignment target Unit: %w", err)
			}
			if !pinnedUnitID.Valid || pinnedUnitID.String != eventUnitID {
				return nil
			}
		}
		outcome = "exercise_completed"
	} else if eventType != "course_completed" {
		return nil
	}

	if assignment.Status != "result_submitted" && assignment.Status != "completed" {
		if assignment.Status != "assigned" && assignment.Status != "accepted" {
			return fmt.Errorf("governance assignment %s is %s; cannot record Runtime completion", assignment.ID, assignment.Status)
		}
		result := map[string]any{
			"outcome": outcome, "course_id": courseID,
			"course_version": assignment.Execution.CourseVersion,
			"session_id":     sessionID, "event_type": eventType,
			"unit_id": eventUnitID, "assignment_item_id": assignment.Execution.AssignmentItemID,
			"event": eventPayload,
		}
		if _, err = store.AssignmentAction(context.Background(), assignment.ID, "sissy", "submit", map[string]any{"result": result, "source": "learning_runtime", "execution_id": sessionID}); err != nil {
			latest, readErr := store.GetAssignment(context.Background(), assignment.ID)
			if readErr != nil || (latest.Status != "result_submitted" && latest.Status != "completed") {
				return err
			}
		}
	}
	latest, err := store.GetAssignment(context.Background(), assignment.ID)
	if err != nil {
		return err
	}
	if latest.Status != "result_submitted" {
		return nil
	}
	completionPayload, _ := json.Marshal(map[string]any{"source": "learning_runtime", "outcome": outcome, "course_id": courseID, "unit_id": eventUnitID, "session_id": sessionID})
	_, err = a.db.Exec(`INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		SELECT $1::uuid,$2::uuid,'dispatch_awaiting_review',$3::jsonb
		WHERE EXISTS (
			SELECT 1 FROM public.governance_assignment_dispatch
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='awaiting_review'
		)
		AND NOT EXISTS (
			SELECT 1 FROM public.governance_assignment_dispatch_events
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND event_type='dispatch_awaiting_review'
		)`, assignment.ID, sessionID, string(completionPayload))
	return err
}

func aiProxyForLog(raw string) string {
	proxyURL, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || proxyURL == nil {
		if strings.TrimSpace(raw) == "" {
			return ""
		}
		return "<invalid-proxy-url>"
	}
	if proxyURL.User != nil {
		proxyURL.User = url.UserPassword("***", "***")
	}
	return proxyURL.String()
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if cfg.Logging.File != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.Logging.File), 0o755); err != nil {
			log.Fatalf("create log directory: %v", err)
		}
		logFile, openErr := os.OpenFile(cfg.Logging.File, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if openErr != nil {
			log.Fatalf("open log file: %v", openErr)
		}
		log.SetOutput(io.MultiWriter(os.Stdout, logFile))
	}
	log.Printf("config: addr=%s log_level=%s", cfg.Addr, cfg.Logging.Level)

	concepts, err := learningcontent.LoadMasteryConcepts(cfg.ContentDir)
	if err != nil {
		log.Fatalf("load Mastery Concept catalog: %v", err)
	}
	log.Printf("Mastery Concept catalog: %d concepts", len(concepts))
	log.Printf(
		"registry: %d element types",
		len(cfg.Registry.Elements),
	)

	active := cfg.Index.ActiveCourses()
	log.Printf("courses index: %d active", len(active))
	for id, entry := range active {
		log.Printf("  - %s", id)
		courseConfig := filepath.Join(entry.Path, "default.json")
		if err := learningcontent.ValidateLearningBindings(cfg.ContentDir, courseConfig); err != nil {
			log.Fatalf("validate learning bindings for course %q: %v", id, err)
		}
	}

	// ─── Materials ────────────────────────────────────

	var materials learningruntime.MaterialRepository
	var db *sql.DB
	var iacAuthorizer *iac.GovernanceAuthorizer
	if cfg.DatabaseURL != "" {
		db, err = sql.Open("postgres", cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("open db: %v", err)
		}
		if err := db.Ping(); err != nil {
			log.Fatalf("ping db: %v", err)
		}
		if err := governance.NewGraphStore(db).ValidatePublished(context.Background(), cfg.Governance); err != nil {
			log.Fatalf("validate configured Governance graph selection: %v", err)
		}
		log.Printf("Governance active graphs: organization=%s@v%d policy=%s@v%d workflow=%s@v%d",
			cfg.Governance.Organization.GraphID, cfg.Governance.Organization.Version,
			cfg.Governance.Policy.GraphID, cfg.Governance.Policy.Version,
			cfg.Governance.Workflow.GraphID, cfg.Governance.Workflow.Version)
		var iacErr error
		iacAuthorizer, iacErr = iac.NewPostgresGovernanceAuthorizer(db, cfg.Governance.Organization.GraphID, cfg.Governance.Policy.GraphID)
		if iacErr != nil {
			log.Fatalf("initialize IAC Governance authorizer: %v", iacErr)
		}
		if iacErr = iacAuthorizer.VerifySchema(context.Background(), db); iacErr != nil {
			log.Fatalf("verify IAC schema: %v", iacErr)
		}
		log.Printf("IAC Core: PostgreSQL snapshot, object resolver, AI role allowlist and append-only decision audit initialized")

		db.SetMaxOpenConns(20)
		db.SetMaxIdleConns(10)
		if len(cfg.LLM.Catalog.Providers) > 0 || len(cfg.LLM.Catalog.Models) > 0 || len(cfg.LLM.Catalog.RoleAssignments) > 0 {
			if err := ai.SyncCatalogConfig(context.Background(), db, cfg.LLM.Catalog, nil); err != nil {
				log.Fatalf("sync configured LLM provider/model catalog: %v", err)
			}
			log.Printf("LLM catalog: synchronized %d providers, %d models, %d role assignments from config", len(cfg.LLM.Catalog.Providers), len(cfg.LLM.Catalog.Models), len(cfg.LLM.Catalog.RoleAssignments))
		} else if cfg.LLM.IsEnabled() {
			if err := ai.SyncLegacyLLMConfig(context.Background(), db, cfg.LLM); err != nil {
				log.Fatalf("bootstrap legacy LLM settings into the role/model/provider catalog: %v", err)
			}
		} else if cfg.LLM.Enabled {
			log.Fatal("AI is enabled but no llm.catalog is configured and the legacy LLM provider, API key or model is missing")
		}

		materials = photorepo.New(db, cfg.ExtractedDir, "/media/")
		log.Printf("media: postgres, /media → %s", cfg.ExtractedDir)
	} else {
		materials = learningruntime.NewMemoryMaterialRepository(nil)
		log.Printf("media: in-memory")
	}

	// ─── Notifications ─────────────────────────────────

	if cfg.Notifications.Windows.BaseURL == "" {
		host, port, splitErr := net.SplitHostPort(strings.TrimSpace(cfg.Addr))
		if splitErr != nil {
			log.Fatalf("derive Windows notification base URL from listen address %q: %v", cfg.Addr, splitErr)
		}
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "localhost"
		}
		cfg.Notifications.Windows.BaseURL = "http://" + net.JoinHostPort(host, port)
	}

	notificationService, err := notifications.InitService(context.Background(), cfg.Notifications, db)
	if err != nil {
		log.Fatalf("initialize notification service: %v", err)
	}
	policyEngine, err := notifications.NewPolicyEngine(cfg.Notifications.Policy, notificationService)
	if err != nil {
		log.Fatalf("initialize notification policy engine: %v", err)
	}
	var policyOutbox *notifications.PolicyOutbox
	if db != nil {
		policyOutbox = notifications.NewPolicyOutbox(db)
		policyWorker := notifications.NewPolicyOutboxWorker(policyOutbox, policyEngine, "sisflow-policy-outbox")
		go func() {
			if err := policyWorker.Run(context.Background()); err != nil && err != context.Canceled {
				log.Printf("notification policy outbox worker stopped: %v", err)
			}
		}()
		retryWorker := notificationService.NewRetryWorker("sisflow-notifications")
		go func() {
			if err := retryWorker.Run(context.Background()); err != nil && err != context.Canceled {
				log.Printf("notification retry worker stopped: %v", err)
			}
		}()
	}

	// ─── App ──────────────────────────────────────────

	userOperationAuthorizer := ai.NewUserOperationAccessAuthorizer(db)
	app := &learningApp{
		db:                      db,
		policyOutbox:            policyOutbox,
		resources:               cfg.Store,
		registry:                cfg.Registry,
		materials:               materials,
		policy:                  learningruntime.DefaultPhotoPolicy(),
		concepts:                concepts,
		stabilityWindowSize:     learningprojection.DefaultStabilityWindowSize,
		userOperationAuthorizer: userOperationAuthorizer,
		sessions:                make(map[string]*learningruntime.Session),
		sessionDir:              filepath.Join("data", "sessions"),
		journals:                make(map[string][]json.RawMessage),
	}

	mux := http.NewServeMux()
	mux.Handle("/api/v1/course-authoring/", &courseauthoring.Handler{Dir: filepath.Join("data", "course-authoring"), Token: os.Getenv("SISFLOW_COURSE_AUTHORING_TOKEN"), IndexPath: cfg.CoursesIndex, ContentDir: cfg.ContentDir})
	governanceExecutors := governance.NewExecutorRegistry()
	if err := governanceExecutors.Register("sissy", learningRuntimeGovernanceExecutor{app: app}); err != nil {
		log.Fatalf("register Learning Runtime governance executor: %v", err)
	}
	var aiModelResolver ai.RoleModelResolver
	if db != nil {
		aiModelResolver = ai.NewPostgresModelResolver(db)
	}
	aiService := ai.NewServiceWithModelResolver(cfg.LLM, nil, aiModelResolver)
	aiPrompts := ai.NewPromptStore(filepath.Join("data", "ai", "prompts"))
	var aiRoleResolver ai.RoleResolver
	var aiConnectorResolver ai.ConnectorAssignmentResolver
	var aiConnectorHandlers *ai.ConnectorHandlerRegistry
	if db != nil {
		aiRoleResolver = ai.NewPostgresRoleCatalog(db)
		aiConnectorResolver = ai.NewPostgresConnectorResolver(db)
		// Built-in connectors are dispatched by their dedicated runtime paths.
		aiConnectorHandlers = ai.NewBuiltinConnectorHandlerRegistry()
		if aiConnectorHandlers == nil {
			log.Fatal("register built-in AI connector handlers")
		}
		browserConnector := ai.NewBrowserConnector(
			filepath.Join("data", "ai", "browser-profile"),
			filepath.Join("data", "content-provider", "downloads"),
		)
		if err := aiConnectorHandlers.Register("browser_action", browserConnector.Handler); err != nil {
			log.Fatalf("register Content Provider browser connector: %v", err)
		}
	}
	var aiConversations *ai.ConversationStore
	var governanceRuntime *ai.GovernanceRuntime
	var governanceOrchestrator *ai.Orchestrator
	if db != nil {
		aiConversations = &ai.ConversationStore{DB: db, RoleResolver: aiRoleResolver}
		governanceRuntime = ai.NewGovernanceRuntime(db, cfg.Governance, policyOutbox)
		governanceRuntime.Store.SetIACAuthorizer(iacAuthorizer)
		if err := governanceRuntime.Store.VerifyAuthorizationParitySchema(context.Background()); err != nil {
			// Stage 6.5 is observational; schema absence must be visible but must
			// not silently switch or block the still-authoritative legacy gates.
			log.Printf("[Governance][authorization-parity] %v", err)
		}
		governanceOrchestrator = ai.NewOrchestrator(aiService, nil)
		governanceOrchestrator.Governance = governanceRuntime
		governanceOrchestrator.GovernanceOnly = true
	}
	// Register one universal executor for every active AI participant. The
	// executor reuses the ordinary conversation store and Orchestrator; no role
	// specific executor or model routing is introduced.
	if db != nil {
		governanceExecutorStore := governance.NewGraphStore(db)
		governanceExecutorStore.SetIACAuthorizer(iacAuthorizer)
		governanceExecutorStore.SetRegistryAuthorizer(governanceRuntime.Store.RegistryAuthorizer)
		if err := governanceExecutors.RegisterDefault(governanceAIExecutor{
			graphs: governanceExecutorStore, roles: aiRoleResolver,
			prompts:       aiPrompts,
			conversations: aiConversations, orchestrator: governanceOrchestrator,
			notifications: notificationService,
		}); err != nil {
			log.Fatalf("register universal Governance AI executor: %v", err)
		}
		log.Printf("[Governance][dispatch] universal AI executor registered")
	}

	// Start Dispatch only after all executors have been registered.
	governanceDispatch := governance.NewDispatchEngine(db, governanceExecutors)
	if db != nil {
		governanceDispatch.Store.SetIACAuthorizer(iacAuthorizer)
		governanceDispatch.Store.SetRegistryAuthorizer(governanceRuntime.Store.RegistryAuthorizer)
		governanceDispatch.OnResultSubmitted = func(ctx context.Context, assignment governance.Assignment) error {
			store := governance.NewGraphStore(db)
			store.SetIACAuthorizer(iacAuthorizer)
			store.SetRegistryAuthorizer(governanceRuntime.Store.RegistryAuthorizer)
			if err := runGovernanceAssignmentReview(ctx, store, aiRoleResolver, aiPrompts, governanceOrchestrator, assignment); err != nil {
				return err
			}
			// User-dialogue completion is reported only after the independent
			// Owner review has approved the assignment and the parent process is
			// actually terminal. Notification delivery is separately retried by
			// the notification service; it must not roll back a completed review.
			if assignment.Execution != nil && assignment.Execution.Mode == "user_dialogue" && notificationService != nil {
				current, readErr := store.GetAssignment(ctx, assignment.ID)
				if readErr == nil && current.Status == "completed" {
					process, processErr := store.GetProcess(ctx, assignment.ProcessID)
					if processErr == nil && process.Status == "completed" {
						if notifyErr := notificationService.Send(ctx, notifications.Message{
							UserKey: "local-user", Type: "info",
							SourceEventID: "governance-user-dialogue-completed:" + process.ID,
							Title:         "Беседа с Тренером завершена",
							Body:          "Тренер завершил беседу. Хозяин проверил и принял результат.",
							Metadata: map[string]interface{}{
								"source": "governance_user_dialogue_completed", "process_id": process.ID,
								"assignment_id": current.ID, "url": "/assignments?assignment_id=" + current.ID,
							},
						}); notifyErr != nil {
							log.Printf("[Governance][review] event=user_dialogue_completion_notification_failed process_id=%q assignment_id=%q error=%q", process.ID, current.ID, notifyErr)
						}
					}
				}
			}
			return nil
		}
		log.Printf("[Governance][review] initiator AI review handoff registered")
		go func() {
			if err := governanceDispatch.Run(context.Background(), 2*time.Second); err != nil && err != context.Canceled {
				log.Printf("governance dispatch worker stopped: %v", err)
			}
		}()
	}
	if db != nil {
		interactionWorker := ai.NewGovernanceInteractionWorker(db, governanceRuntime, aiRoleResolver, aiPrompts, aiConversations, governanceOrchestrator)
		go func() {
			if err := interactionWorker.Run(context.Background(), 2*time.Second); err != nil && err != context.Canceled {
				log.Printf("governance interaction worker stopped: %v", err)
			}
		}()
		log.Printf("[Governance][interactions] universal AI interaction worker started")
		deadlineWorker := ai.NewGovernanceInteractionDeadlineWorker(db, governanceRuntime)
		go func() {
			if err := deadlineWorker.Run(context.Background(), time.Minute); err != nil && err != context.Canceled {
				log.Printf("governance interaction deadline worker stopped: %v", err)
			}
		}()
		log.Printf("[Governance][requests] interdepartmental request deadline worker started")
	}
	var governanceRegistryAuthorizer governance.GovernanceRegistryAuthorizer
	if governanceRuntime != nil && governanceRuntime.Store != nil {
		governanceRegistryAuthorizer = governanceRuntime.Store.RegistryAuthorizer
	}
	mux.Handle("/api/v1/governance/", &httpapi.GovernanceHandler{DB: db, Dispatch: governanceDispatch, GraphSelection: cfg.Governance, PolicyOutbox: policyOutbox, IACAuthorizer: iacAuthorizer, RegistryAuthorizer: governanceRegistryAuthorizer})
	aiContextBuilder := &ai.ContextBuilder{DB: db}
	if governanceRuntime != nil {
		governanceRuntime.AuthorizationService = userOperationAuthorizer.AuthorizationService()
	}
	aiHandler := &httpapi.AIChatHandler{
		Service: aiService, DB: db, ContextBuilder: aiContextBuilder,
		DataAccess: &ai.DataAccess{DB: db, KnowledgeAuthorizer: ai.NewKnowledgeBaseAuthorizer(db)}, Prompts: aiPrompts, RoleResolver: aiRoleResolver,
		ConnectorResolver: aiConnectorResolver, ConnectorHandlers: aiConnectorHandlers,
		Governance:              governanceRuntime,
		UserOperationAuthorizer: userOperationAuthorizer,
	}
	var aiTriggerDispatcher *ai.EventTriggerDispatcher
	if db != nil {
		aiHandler.Conversations = aiConversations
		aiHandler.Memories = &ai.MemoryStore{DB: db}
		aiHandler.Interventions = ai.NewInterventionManager(db)
		roleInitiation := ai.NewOwnerInitiationWorker(db, aiService, aiContextBuilder, aiHandler.Conversations, aiHandler.Memories, notificationService, aiPrompts)
		aiTriggerDispatcher = &ai.EventTriggerDispatcher{
			DB:       db,
			Memories: &ai.LearningMemoryWriter{DB: db, Embed: aiService.Embed},
			Initiate: func(ctx context.Context, role ai.Role, triggerContext string) (bool, error) {
				return roleInitiation.RunRoleOnceWithContext(ctx, role, triggerContext)
			},
		}
		app.aiTriggerDispatcher = aiTriggerDispatcher
	}
	mux.Handle("/api/v1/ai/", aiHandler)
	if db != nil {
		mux.Handle("/api/v1/ai/roles", &httpapi.AIRoleCatalogHandler{DB: db})
		mux.Handle("/api/v1/ai/admin/", &httpapi.AIRoleAdminHandler{DB: db})
	}

	aiStatus, aiReason := aiService.Readiness()
	if aiStatus == "misconfigured" {
		log.Printf("[AI][error] event=ai.gateway.not_ready status=%s reason=%s provider=%s model=%s api_key_present=%t proxy=%q timeout=%s", aiStatus, aiReason, aiService.PublicStatus()["provider"], aiService.PublicStatus()["model"], strings.TrimSpace(cfg.LLM.APIKey) != "", aiProxyForLog(cfg.LLM.Proxy), cfg.LLM.EffectiveTimeout())
	} else {
		log.Printf("[AI][info] event=ai.gateway.initialized status=%s reason=%s provider=%s model=%s api_key_present=%t proxy=%q timeout=%s", aiStatus, aiReason, aiService.PublicStatus()["provider"], aiService.PublicStatus()["model"], strings.TrimSpace(cfg.LLM.APIKey) != "", aiProxyForLog(cfg.LLM.Proxy), cfg.LLM.EffectiveTimeout())
	}
	mux.HandleFunc("/api/v1/learning/", app.handleLearning)
	mux.HandleFunc("/api/v1/assignments/execute", app.handleAssignmentExecute)

	courseCatalogHandler := httpapi.NewCourseCatalogHandler(cfg.Index, cfg.Store)
	courseCatalogHandler.UserOperationAuthorizer = userOperationAuthorizer
	mux.Handle("/api/v1/courses", courseCatalogHandler)

	treeHandler := httpapi.NewCourseTreeHandler(cfg.Store)
	treeHandler.UserOperationAuthorizer = userOperationAuthorizer

	mux.HandleFunc("/api/v1/course-tree/", func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		courseID := r.URL.Path[len("/api/v1/course-tree/"):]
		if courseID == "" {
			http.Error(w, "course id is required", http.StatusBadRequest)
			return
		}
		treeHandler.Handle(w, r, courseID)
	})

	// 1. Создаём единый репозиторий для всей работы с фото и БД
	mediaRepo := photorepo.New(db, cfg.ExtractedDir, "/media/")

	// 2. Подключаем практику
	practiceHandler := httpapi.NewPracticeHandler(mediaRepo)
	practiceHandler.UserOperationAuthorizer = userOperationAuthorizer
	mux.HandleFunc("/api/v1/practice", practiceHandler.Handle) // <--- HandleFunc, а не Handle!

	// 3. Дамп фото для фронтенда (если ты его подключал)
	photosDumpHandler := &httpapi.PhotosDumpHandler{Repo: mediaRepo, UserOperationAuthorizer: userOperationAuthorizer}
	mux.HandleFunc("/api/v1/photos/dump", photosDumpHandler.Handle)

	mux.HandleFunc("/api/v1/practice/batch", practiceHandler.HandleBatch)

	activitySessionHandler := &httpapi.ActivitySessionHandler{DB: db}
	mux.HandleFunc("/api/v1/activity-sessions", activitySessionHandler.Handle)

	activityHistoryHandler := &httpapi.ActivityHistoryHandler{DB: db}
	mux.HandleFunc("/api/v1/activity-history", activityHistoryHandler.Handle)

	progressOverviewHandler := &httpapi.ProgressOverviewHandler{DB: db}
	mux.HandleFunc("/api/v1/progress/overview", progressOverviewHandler.Handle)

	telemetryHandler := &httpapi.TelemetryHandler{DB: db}
	if aiTriggerDispatcher != nil {
		telemetryHandler.OnAccepted = func(_ context.Context, events []httpapi.AcceptedTelemetryEvent) {
			for _, event := range events {
				event := event
				if event.EventType != "learning_attempt_completed" {
					continue
				}
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), ai.TriggerContextTimeout)
					defer cancel()
					if err := aiTriggerDispatcher.HandleTelemetryEvent(ctx, event.SessionID, event.EventType, event.Payload); err != nil {
						log.Printf("[AI][warn] event=ai.trigger.dispatch_failed session_id=%q event_type=%q error=%q", event.SessionID, event.EventType, err)
					}
				}()
			}
		}
	}
	mux.HandleFunc("/api/v1/telemetry/batch", telemetryHandler.Handle)
	mux.HandleFunc("/api/v1/telemetry/integrity", telemetryHandler.Integrity)

	notificationHandler := &notifications.HTTPHandler{Store: notifications.NewStore(db)}
	mux.HandleFunc("/api/v1/notifications", notificationHandler.Handle)
	mux.HandleFunc("/api/v1/notifications/", notificationHandler.Handle)

	if db != nil {
		learningStateRepo, repoErr := learningstore.NewPostgres(db)
		if repoErr != nil {
			log.Fatalf("initialize learning state repository: %v", repoErr)
		}
		mappingPath := filepath.Join(filepath.Dir(cfg.ContentDir), "skill-mappings.json")
		mappingFile, readErr := os.Open(mappingPath)
		if readErr != nil {
			log.Fatalf("open Skill mappings %q: %v", mappingPath, readErr)
		}
		mappings, mappingErr := skilllevel.LoadMappings(mappingFile)
		closeErr := mappingFile.Close()
		if mappingErr != nil {
			log.Fatalf("load Skill mappings %q: %v", mappingPath, mappingErr)
		}
		if closeErr != nil {
			log.Fatalf("close Skill mappings %q: %v", mappingPath, closeErr)
		}
		adaptiveBundles, bundleErr := learningcontent.LoadAdaptiveBundles(cfg.ContentDir)
		if bundleErr != nil {
			log.Fatalf("load adaptive learning content: %v", bundleErr)
		}
		// Use the canonical curriculum table for display names. Skill codes in
		// the mapping file are stable identifiers, not user-facing labels.
		skillCatalog := make(map[string]httpapi.SkillCatalogEntry)
		for _, mapping := range mappings.Mappings {
			if _, loaded := skillCatalog[mapping.SkillID]; loaded {
				continue
			}
			var entry httpapi.SkillCatalogEntry
			if err := db.QueryRowContext(context.Background(), `
				SELECT name, COALESCE(description, '')
				FROM public.skills WHERE id::text = $1`, mapping.SkillID,
			).Scan(&entry.Title, &entry.Description); err != nil {
				if err != sql.ErrNoRows {
					log.Printf("load canonical Skill %s for mastery display: %v", mapping.SkillID, err)
				}
				continue
			}
			skillCatalog[mapping.SkillID] = entry
		}
		learningStateHandler := &httpapi.LearningStateHandler{
			Repository: learningStateRepo, TaskLauncher: app, SkillMappings: mappings.Mappings,
			SkillPolicies: mappings.Policies, MappingVersion: mappings.Version,
			ContentBundles: adaptiveBundles, Concepts: concepts, SkillCatalog: skillCatalog,
		}
		mux.Handle("/api/v1/learning-state/", learningStateHandler)
		log.Printf("Skill mappings: %d Concept-to-Skill links", len(mappings.Mappings))
		log.Printf("learning state: PostgreSQL persistence enabled")
	} else {
		log.Printf("learning state: disabled (PostgreSQL is not configured)")
	}

	glossaryHandler := httpapi.NewGlossaryHandler(
		cfg.Glossary,
		db,
		cfg.ExtractedDir,
		"/media/",
	)

	mux.HandleFunc("/api/v1/glossary", func(w http.ResponseWriter, r *http.Request) {
		if !requireLearningResourceAccess(w, r, userOperationAuthorizer, "material.read", "material", "glossary") {
			return
		}
		glossaryHandler.Handle(w, r)
	})

	// База знаний: тонкий CRUD (просмотр, поиск, создание, правка, архив).
	kbHandler := &httpapi.KBHandler{DB: db}
	mux.HandleFunc("/api/v1/kb/meta", kbHandler.HandleMeta)
	mux.HandleFunc("/api/v1/kb/notes", kbHandler.HandleCollection)
	mux.HandleFunc("/api/v1/kb/notes/", kbHandler.HandleItem)

	projectRoot, _ := os.Getwd()
	adminHandler := httpapi.NewAdminHandler(projectRoot)
	mux.HandleFunc("/api/v1/admin/run", adminHandler.HandleRun)

	docsHandler := httpapi.NewDocsHandler(projectRoot, cfg.AdminDocs)
	mux.HandleFunc("/api/v1/admin/docs", docsHandler.Handle)
	mux.HandleFunc("/api/v1/admin/docs/", docsHandler.Handle)
	if cfg.ExtractedDir != "" {
		fs := http.FileServer(http.Dir(cfg.ExtractedDir))
		mediaFiles := http.StripPrefix("/media/", fs)
		mux.Handle("/media/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assetID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/media/"), "/")
			if assetID == "" {
				http.NotFound(w, r)
				return
			}
			if !requireMediaLearningAccess(w, r, userOperationAuthorizer, assetID) {
				return
			}
			mediaFiles.ServeHTTP(w, r)
		}))
		log.Printf("static: /media → %s", cfg.ExtractedDir)
	}

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("listening on %s", cfg.Addr)
	log.Printf("UI: http://localhost%s/", cfg.Addr)

	log.Fatal(server.ListenAndServe())
}

// ensureLearningSession verifies that the browser activity session already
// exists. Learning requests must never manufacture a second session row or
// silently turn a missing activity session into a learning session.
func (a *learningApp) ensureLearningSession(sessionID string) error {
	if a == nil || a.db == nil {
		return fmt.Errorf("database is not configured")
	}
	if strings.TrimSpace(sessionID) == "" || sessionID == "anonymous" {
		return fmt.Errorf("invalid session id")
	}
	var exists bool
	err := a.db.QueryRow(`
		SELECT EXISTS (
			SELECT 1 FROM public.sessions
			WHERE id = $1 AND session_type = 'activity'
		)
	`, sessionID).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check activity session: %w", err)
	}
	if !exists {
		return fmt.Errorf("activity session %q does not exist; create it before learning", sessionID)
	}
	return nil
}

// runtimeEventType maps internal runtime metrics to stable application-level
// telemetry names. Runtime-only screen bookkeeping is namespaced separately
// from frontend learning_step_opened events.
func runtimeEventType(kind string) string {
	mapping := map[string]string{
		"attempt_started":     "learning_attempt_started",
		"answer_received":     "learning_answer_submitted",
		"answer_submitted":    "learning_answer_evaluated",
		"attempt_completed":   "learning_attempt_completed",
		"hint_used":           "learning_hint_requested",
		"retry_used":          "learning_retry_used",
		"skip_used":           "learning_skip_used",
		"route_decided":       "learning_route_decided",
		"screen_completed":    "learning_step_completed",
		"course_completed":    "course_completed",
		"screen_opened":       "learning_runtime_screen_opened",
		"unit_context":        "learning_unit_context",
		"learner_action":      "learning_action",
		"mentoring_generated": "learning_mentoring_generated",
		"session_reset":       "learning_session_reset",
	}
	if mapped, ok := mapping[kind]; ok {
		return mapped
	}
	return "learning_runtime_" + strings.TrimSpace(kind)
}

// syncLearningRuntimeEvents mirrors the current deterministic Metrics journal
// into telemetry_events. runtime_event_id makes replay/retry idempotent; the
// source journal remains authoritative for LearningReport.
func (a *learningApp) syncLearningRuntimeEvents(sessionID, courseID string, actions []json.RawMessage, rt *learningruntime.LearningRuntime) error {
	if a == nil || a.db == nil || rt == nil || rt.Metrics == nil {
		return nil
	}
	events := rt.Metrics.Events()
	if len(events) == 0 {
		return nil
	}
	resetEpoch := 0
	for _, raw := range actions {
		var action struct {
			Action string `json:"action"`
		}
		if json.Unmarshal(raw, &action) == nil && strings.TrimSpace(action.Action) == "reset" {
			resetEpoch++
		}
	}
	tx, err := a.db.Begin()
	if err != nil {
		return fmt.Errorf("begin runtime telemetry transaction: %w", err)
	}
	defer tx.Rollback()
	var syncedCount int
	err = tx.QueryRow(`SELECT event_count FROM public.learning_runtime_sync_state WHERE session_id=$1 FOR UPDATE`, sessionID).Scan(&syncedCount)
	if err == sql.ErrNoRows {
		syncedCount = 0
	} else if err != nil {
		return fmt.Errorf("read runtime sync cursor: %w", err)
	}
	if syncedCount > len(events) {
		return fmt.Errorf("runtime sync cursor %d exceeds journal event count %d for session %s", syncedCount, len(events), sessionID)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO public.telemetry_events (session_id, task_id, event_type, payload)
		VALUES ($1, NULL, $2, $3::jsonb)
		ON CONFLICT DO NOTHING
	`)
	if err != nil {
		return fmt.Errorf("prepare runtime telemetry insert: %w", err)
	}
	defer stmt.Close()
	insertedAny := false
	courseCompleted := false
	triggerEvents := make([]httpapi.AcceptedTelemetryEvent, 0)
	for index := syncedCount; index < len(events); index++ {
		event := events[index]
		kind := runtimeEventType(event.Type)
		identity := fmt.Sprintf("%s|%s|%d|%d|%s|%s", sessionID, courseID, resetEpoch, index, event.Type, event.UnitID)
		if eventJSON, marshalErr := json.Marshal(event.Payload); marshalErr == nil {
			identity += "|" + string(eventJSON)
		}
		sum := sha256.Sum256([]byte(identity))
		payload := make(map[string]any, len(event.Payload)+7)
		for key, value := range event.Payload {
			payload[key] = value
		}
		eventID := hex.EncodeToString(sum[:])
		payload["runtime_event_id"] = eventID
		payload["activity_session_id"] = sessionID
		payload["course_id"] = courseID
		payload["unit_id"] = event.UnitID
		payload["runtime_event_type"] = event.Type
		payload["occurred_at"] = event.TS.UTC().Format(time.RFC3339Nano)
		encoded, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return fmt.Errorf("encode runtime event %d: %w", index, marshalErr)
		}
		insertResult, execErr := stmt.Exec(sessionID, kind, string(encoded))
		if execErr != nil {
			return fmt.Errorf("insert runtime event %d (%s): %w", index, kind, execErr)
		}
		inserted, rowsErr := insertResult.RowsAffected()
		if rowsErr != nil {
			return fmt.Errorf("check runtime event %d insertion: %w", index, rowsErr)
		}
		if inserted > 0 {
			insertedAny = true
			if kind == "learning_attempt_completed" {
				triggerEvents = append(triggerEvents, httpapi.AcceptedTelemetryEvent{SessionID: sessionID, EventType: kind, Payload: append(json.RawMessage(nil), encoded...)})
			}
			if a.policyOutbox != nil {
				if err := a.policyOutbox.EnqueueTx(context.Background(), tx, notifications.PolicyEvent{ID: eventID, Type: event.Type, UserKey: "local-user", Payload: payload}); err != nil {
					return fmt.Errorf("enqueue notification policy event %d (%s): %w", index, event.Type, err)
				}
			}
		}
		if event.Type == "course_completed" {
			courseCompleted = true
		}
	}
	if courseCompleted {
		if _, err := tx.Exec(`UPDATE public.sessions SET status='completed', completed_at=COALESCE(completed_at, now()), course_id=COALESCE(NULLIF(course_id,''),$2) WHERE id=$1`, sessionID, courseID); err != nil {
			return fmt.Errorf("close completed Runtime session: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE public.sessions SET course_id=COALESCE(NULLIF(course_id,''),$2) WHERE id=$1`, sessionID, courseID); err != nil {
			return fmt.Errorf("set Runtime session course: %w", err)
		}
	}
	if insertedAny {
		if err := rebuildSessionSkillResultsTx(tx, sessionID); err != nil {
			return fmt.Errorf("rebuild session skill results: %w", err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO public.learning_runtime_sync_state(session_id,event_count,reset_epoch,updated_at)
		VALUES($1,$2,$3,now()) ON CONFLICT(session_id) DO UPDATE SET event_count=EXCLUDED.event_count, reset_epoch=EXCLUDED.reset_epoch, updated_at=now()`, sessionID, len(events), resetEpoch); err != nil {
		return fmt.Errorf("advance runtime sync cursor: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit runtime telemetry: %w", err)
	}
	if a.aiTriggerDispatcher != nil {
		for _, event := range triggerEvents {
			event := event
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), ai.TriggerContextTimeout)
				defer cancel()
				if err := a.aiTriggerDispatcher.HandleTelemetryEvent(ctx, event.SessionID, event.EventType, event.Payload); err != nil {
					log.Printf("[AI][warn] event=ai.trigger.dispatch_failed session_id=%q event_type=%q error=%q", event.SessionID, event.EventType, err)
				}
			}()
		}
	}
	for _, event := range events[syncedCount:] {
		if event.Type == "course_completed" || event.Type == "screen_completed" {
			if err := a.completeGovernanceAssignmentFromRuntime(sessionID, courseID, event.Type, event.UnitID, event.Payload); err != nil {
				log.Printf("complete Governance assignment from Learning Runtime session=%q course=%q event=%q unit=%q: %v", sessionID, courseID, event.Type, event.UnitID, err)
			}
		}
	}
	return nil
}

// rebuildSessionSkillResultsTx derives skill evidence only through the existing
// curriculum map: module_topics -> module_skill_operations -> skills/operations.
// Legacy bundles identify the topic by database topic_id. CPS bundles identify
// it by module_code + topic_code and constrain the mapping with skill_code.
// The canonical skill_id always comes from the database relation, never from
// a course-local CPS identifier.
func rebuildSessionSkillResultsTx(tx *sql.Tx, sessionID string) error {
	_, err := tx.Exec(`
		WITH valid AS (
			SELECT mt.id::text AS section_id,
			       sk.id::text AS skill_id,
			       op.id::text AS operation_id,
			       op.code AS operation_code,
			       COALESCE((te.payload->>'correct')::boolean, false) AS correct,
			       COALESCE(NULLIF(te.payload->>'exerciseId',''), NULLIF(te.payload->>'exercise_id',''), te.task_id, '') AS exercise_id,
			       COALESCE(NULLIF(te.payload->>'course_id',''), '') AS course_id,
			       CASE WHEN jsonb_typeof(te.payload->'required_evidence') = 'array'
			            THEN te.payload->'required_evidence' ELSE '[]'::jsonb END AS required_evidence,
			       te.created_at
			FROM public.telemetry_events te
			JOIN public.module_topics mt
			  ON (NULLIF(te.payload->>'topic_id','') IS NOT NULL AND mt.id::text = te.payload->>'topic_id')
			  OR (NULLIF(te.payload->>'module_code','') IS NOT NULL
			      AND NULLIF(te.payload->>'topic_code','') IS NOT NULL
			      AND mt.code = te.payload->>'topic_code')
			JOIN public.modules m ON m.id = mt.module_id
			 AND (COALESCE(te.payload->>'module_code','') = '' OR m.code = te.payload->>'module_code')
			JOIN public.module_skill_operations mso ON mso.topic_id = mt.id
			JOIN public.skills sk ON sk.id = mso.skill_id
			 AND (COALESCE(te.payload->>'skill_code','') = '' OR sk.code = te.payload->>'skill_code')
			JOIN public.operations op ON op.id = mso.operation_id
			                         AND op.code = te.payload->>'operation'
			WHERE te.session_id = $1
			  AND te.event_type = 'learning_answer_evaluated'
			  AND (COALESCE(te.payload->>'topic_id','') <> '' OR
			       (COALESCE(te.payload->>'module_code','') <> '' AND
			        COALESCE(te.payload->>'topic_code','') <> '' AND
			        COALESCE(te.payload->>'skill_code','') <> ''))
		), evidence_criteria AS (
			SELECT v.section_id, v.skill_id,
			       COALESCE(jsonb_agg(DISTINCT ev.value) FILTER (WHERE ev.value <> ''), '[]'::jsonb) AS required_evidence
			FROM valid v
			CROSS JOIN LATERAL jsonb_array_elements_text(v.required_evidence) AS ev(value)
			GROUP BY v.section_id, v.skill_id
		), totals AS (
			SELECT section_id, skill_id, COUNT(*)::integer AS attempts,
			       COUNT(*) FILTER (WHERE correct)::integer AS correct,
			       COUNT(DISTINCT NULLIF(COALESCE(course_id,'') || ':' || exercise_id, ':'))::integer AS exercise_count,
			       COUNT(DISTINCT (created_at AT TIME ZONE 'UTC')::date)::integer AS active_days,
			       MAX(created_at) AS assessed_at,
			       COALESCE(jsonb_agg(DISTINCT to_jsonb(COALESCE(course_id,'') || ':' || exercise_id)) FILTER (WHERE exercise_id <> ''),'[]'::jsonb) AS exercise_ids,
			       COALESCE(jsonb_agg(DISTINCT to_jsonb(((created_at AT TIME ZONE 'UTC')::date)::text)),'[]'::jsonb) AS active_dates,
			       COALESCE(jsonb_agg(DISTINCT to_jsonb(course_id)) FILTER (WHERE course_id <> ''),'[]'::jsonb) AS course_ids
			FROM valid GROUP BY section_id, skill_id
		), op_totals AS (
			SELECT section_id, skill_id, operation_id, operation_code,
			       COUNT(*)::integer AS attempts,
			       COUNT(*) FILTER (WHERE correct)::integer AS correct,
			       COUNT(DISTINCT NULLIF(COALESCE(course_id,'') || ':' || exercise_id, ':'))::integer AS exercise_count,
			       COUNT(DISTINCT (created_at AT TIME ZONE 'UTC')::date)::integer AS active_days,
			       COALESCE(jsonb_agg(DISTINCT to_jsonb(COALESCE(course_id,'') || ':' || exercise_id)) FILTER (WHERE exercise_id<>''),'[]'::jsonb) AS exercise_ids,
			       COALESCE(jsonb_agg(DISTINCT to_jsonb(((created_at AT TIME ZONE 'UTC')::date)::text)),'[]'::jsonb) AS active_dates
			FROM valid GROUP BY section_id, skill_id, operation_id, operation_code
		), op_json AS (
			SELECT section_id, skill_id,
			       jsonb_agg(jsonb_build_object('operation_id',operation_id,'operation',operation_code,
			         'total_attempts',attempts,'total_correct',correct,
			         'accuracy',CASE WHEN attempts=0 THEN 0 ELSE ROUND(correct::numeric/attempts,4) END,
			         'exercise_count',exercise_count,'active_days',active_days,
			         'exercise_ids',exercise_ids,'active_dates',active_dates)
			         ORDER BY operation_id) AS operations
			FROM op_totals GROUP BY section_id, skill_id
		)
		INSERT INTO public.session_skill_results
			(session_id,section_id,skill_id,level,total_attempts,total_correct,operations,evidence,assessed_at)
		SELECT $1,t.section_id,t.skill_id,
		       CASE WHEN t.attempts>=5 AND t.correct>=4 AND t.correct::numeric/t.attempts>=0.90 AND t.exercise_count>=3 AND t.active_days>=2 THEN 'mastered'
		            WHEN t.attempts>=3 AND t.correct>=2 AND t.correct::numeric/t.attempts>=0.80 AND t.exercise_count>=2 THEN 'proficient'
		            WHEN t.correct>=2 AND t.correct::numeric/t.attempts>=0.50 THEN 'developing'
		            ELSE 'introduced' END,
		       t.attempts,t.correct,COALESCE(o.operations,'[]'::jsonb),
		       jsonb_build_object('exercise_count',t.exercise_count,'active_days',t.active_days,
		         'exercise_ids',t.exercise_ids,'active_dates',t.active_dates,'course_ids',t.course_ids,
		         'required_evidence',COALESCE(ec.required_evidence,'[]'::jsonb)),
		       t.assessed_at
		FROM totals t LEFT JOIN op_json o USING(section_id,skill_id)
		LEFT JOIN evidence_criteria ec USING(section_id,skill_id)
		ON CONFLICT(session_id,section_id,skill_id) DO UPDATE SET
		 level=EXCLUDED.level,total_attempts=EXCLUDED.total_attempts,total_correct=EXCLUDED.total_correct,
		 operations=EXCLUDED.operations,evidence=EXCLUDED.evidence,assessed_at=EXCLUDED.assessed_at
	`, sessionID)
	return err
}

// loadPhotoChoiceTelemetry reads supplemental frontend observations from the
// same activity session used by Learning Runtime. Runtime correctness remains
// authoritative; these events only enrich timing/interaction diagnostics.
// cloneRawMessage detaches a scanned JSON payload from the database driver's reusable row buffer.
// sql.Rows.Scan may overwrite the same destination slice on the next iteration; retaining raw
// directly would make every queued analysis event observe the last scanned payload.
func cloneRawMessage(raw json.RawMessage) json.RawMessage {
	return append(json.RawMessage(nil), raw...)
}

func loadPhotoChoiceTelemetry(ctx context.Context, db *sql.DB, sessionID, courseID string) ([]learningruntime.LearningReportEvent, []map[string]any, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT event_type, COALESCE(payload, '{}'::jsonb), created_at
		FROM public.telemetry_events
		WHERE session_id = $1
		  AND payload->>'course_id' = $2
		  AND (LOWER(event_type) LIKE '%photo_choice_%' OR LOWER(event_type) LIKE 'exercise_%' OR LOWER(event_type) LIKE 'adaptive_task_%' OR LOWER(event_type) IN ('learning_hint_requested','learning_hint_used'))
		ORDER BY created_at ASC
	`, sessionID, courseID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	events := make([]learningruntime.LearningReportEvent, 0)
	analysisEvents := make([]photoanalysis.Event, 0)
	for rows.Next() {
		var eventType string
		var raw json.RawMessage
		var at time.Time
		if err := rows.Scan(&eventType, &raw, &at); err != nil {
			return nil, nil, err
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = map[string]any{"decode_error": err.Error()}
		}
		// An activity session can span several courses. Never attach unscoped or
		// foreign-course component events to this course report.
		if strings.TrimSpace(fmt.Sprint(payload["course_id"])) != courseID {
			continue
		}
		events = append(events, learningruntime.LearningReportEvent{Index: len(events) + 1, At: at, Type: eventType, Payload: payload})
		// The PhotoSingleChoice analyzer has a deliberately narrow event contract.
		// Generic exercise telemetry is exposed in componentTelemetry but must not
		// create empty PhotoSingleChoice attempt groups.
		lowerEventType := strings.ToLower(strings.TrimSpace(eventType))
		if strings.Contains(lowerEventType, "photo_choice_") || lowerEventType == "learning_hint_requested" || lowerEventType == "learning_hint_used" {
			analysisType := eventType
			if lowerEventType == "learning_hint_used" {
				analysisType = "hint_used"
			}
			analysisEvents = append(analysisEvents, photoanalysis.Event{Type: analysisType, Payload: cloneRawMessage(raw)})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	groups := photoanalysis.GroupPhotoChoiceEvents(analysisEvents)
	attempts := make([]map[string]any, 0, len(groups))
	for _, id := range photoanalysis.SortedAttemptIDs(groups) {
		metric := photoanalysis.AnalyzePhotoChoice(groups[id])
		encoded, err := json.Marshal(metric)
		if err != nil {
			return nil, nil, err
		}
		var item map[string]any
		if err := json.Unmarshal(encoded, &item); err != nil {
			return nil, nil, err
		}
		attempts = append(attempts, item)
	}
	return events, attempts, nil
}

func (a *learningApp) handleLearning(w http.ResponseWriter, r *http.Request) {
	const prefix = "/api/v1/learning/"
	if len(r.URL.Path) <= len(prefix) {
		http.Error(w, "course id is required", http.StatusBadRequest)
		return
	}
	route := r.URL.Path[len(prefix):]
	reportRequest := false
	courseID := route
	if strings.HasSuffix(route, "/report") {
		reportRequest = true
		courseID = strings.TrimSuffix(route, "/report")
	}
	if courseID == "" {
		http.Error(w, "course id is required", http.StatusBadRequest)
		return
	}
	operation := "course.read"
	if reportRequest {
		operation = "course.report.read"
	} else if r.Method == http.MethodPost {
		operation = "course.progress.write"
	}
	if !requireLearningResourceAccess(w, r, a.userOperationAuthorizer, operation, "course", courseID) {
		return
	}
	sessionID := strings.TrimSpace(r.Header.Get("X-Session-Id"))
	if sessionID == "" || sessionID == "anonymous" {
		http.Error(w, "valid X-Session-Id header is required", http.StatusBadRequest)
		return
	}
	if err := a.ensureLearningSession(sessionID); err != nil {
		log.Printf("ensure learning session %q: %v", sessionID, err)
		http.Error(w, "could not create learning session: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// One lock protects runtime mutation and journal writes. Learning requests
	// are low-volume; serializing them prevents concurrent actions from being
	// persisted in a different order than they were applied.
	a.mu.Lock()
	defer a.mu.Unlock()

	key := sessionID + "::" + courseID
	session, ok := a.sessions[key]
	if !ok {
		var err error
		session, a.journals[key], err = a.restoreSession(sessionID, courseID)
		if err != nil {
			log.Printf("restore learning session: %v", err)
			http.Error(w, "could not restore learning session: "+err.Error(), http.StatusInternalServerError)
			return
		}
		a.sessions[key] = session
	}
	session.LastSeen = time.Now()
	if !reportRequest && !a.authorizeCurrentLearningUnit(w, r, courseID, session.Runtime) {
		return
	}
	// Reconciliation is performed after a durable action, not before it.
	// This keeps historical telemetry/projection work off the learner response path.

	if reportRequest {
		if !a.authorizeAllCourseLearningResources(w, r, courseID) {
			return
		}
		w.Header().Set("X-PhotoChoice-Analyzer-Version", "psc-telemetry-v5")
		w.Header().Set("X-Exercise-Telemetry-Version", "exercise-telemetry-v1")
		w.Header().Set("X-Exercise-Attempt-Join-Version", "exercise-attempt-join-v1")
		w.Header().Set("X-Behavior-Adaptation-Evidence-Version", "behavior-adaptation-join-v1")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		report := session.Runtime.LearningReport()
		if a.db != nil {
			componentEvents, attempts, err := loadPhotoChoiceTelemetry(r.Context(), a.db, sessionID, courseID)
			if err != nil {
				log.Printf("load PhotoSingleChoice telemetry session=%q: %v", sessionID, err)
				report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
					Code: "component_telemetry_unavailable", Severity: "warning",
					Message: "Не удалось загрузить дополнительную телеметрию PhotoSingleChoice из activity-сессии.",
				})
			} else {
				report.ComponentTelemetry = componentEvents
				analysisEvents := make([]photoanalysis.Event, 0, len(componentEvents))
				for _, event := range componentEvents {
					encoded, marshalErr := json.Marshal(event.Payload)
					if marshalErr == nil {
						analysisEvents = append(analysisEvents, photoanalysis.Event{Type: event.Type, Payload: encoded})
					}
				}
				report.ExerciseMetrics = photoanalysis.ExerciseTelemetryMetrics(analysisEvents)
				report.ExerciseAttemptCorrelations = buildExerciseAttemptCorrelations(report.Timeline, componentEvents)
				report.TaskLifecycle = buildTaskLifecycleTelemetry(componentEvents, report.ExerciseAttemptCorrelations)
				report.Summary.TaskLifecycle = len(report.TaskLifecycle)
				report.BehaviorAdaptations = buildBehaviorAdaptations(report.Timeline, componentEvents)
				report.PhotoChoiceAttempts = attempts
				report.Summary.ComponentEvents = len(componentEvents)
				report.Summary.ExerciseAttemptCorrelations = len(report.ExerciseAttemptCorrelations)
				report.Summary.PhotoChoiceAttempts = len(attempts)
				genericExerciseEvents := 0
				for _, event := range componentEvents {
					if strings.HasPrefix(strings.ToLower(event.Type), "exercise_") {
						genericExerciseEvents++
					}
				}
				report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
					Code: "exercise_telemetry_version", Severity: map[bool]string{true: "info", false: "warning"}[genericExerciseEvents > 0],
					Message: fmt.Sprintf("Generic exercise telemetry exercise-telemetry-v1 for course %s: %d raw interaction events. Events without matching course_id are excluded.", courseID, genericExerciseEvents),
				})
				matchedAttempts, unmatchedClient, unmatchedServer, openClientAttempts := 0, 0, 0, 0
				for _, attempt := range report.ExerciseAttemptCorrelations {
					switch attempt["correlation_status"] {
					case "matched":
						matchedAttempts++
					case "client_only":
						unmatchedClient++
					case "server_only":
						unmatchedServer++
					case "client_open":
						openClientAttempts++
					}
				}
				joinSeverity := "info"
				if unmatchedClient > 0 || unmatchedServer > 0 {
					joinSeverity = "warning"
				}
				report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
					Code: "exercise_attempt_correlation", Severity: joinSeverity,
					Message: fmt.Sprintf("Exercise attempt correlation exercise-attempt-join-v1: %d matched, %d client-only, %d server-only, %d opened-without-submission records. Server result remains authoritative.", matchedAttempts, unmatchedClient, unmatchedServer, openClientAttempts),
				})
				diagnosisCounts := map[string]int{}
				for _, task := range report.TaskLifecycle {
					diagnosisCounts[stringValue(task["diagnosis"])]++
				}
				missingCreation := diagnosisCounts["requested_not_created"]
				missingDelivery := diagnosisCounts["created_not_rendered"]
				noInteraction := diagnosisCounts["rendered_no_interaction"]
				tabForegroundNoInteraction := diagnosisCounts["tab_foreground_no_interaction"]
				renderedTabNotForeground := diagnosisCounts["rendered_tab_not_foreground"]
				visibilityUnobserved := diagnosisCounts["rendered_visibility_unobserved"]
				noSubmission := diagnosisCounts["attempt_started_no_submission"]
				missingEvaluation := diagnosisCounts["submitted_waiting_evaluation"]
				lifecycleSeverity := "info"
				if missingCreation > 0 || missingDelivery > 0 || renderedTabNotForeground > 0 || visibilityUnobserved > 0 || tabForegroundNoInteraction > 0 || noInteraction > 0 || noSubmission > 0 || missingEvaluation > 0 {
					lifecycleSeverity = "warning"
				}
				report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
					Code: "adaptive_task_lifecycle", Severity: lifecycleSeverity,
					Message: fmt.Sprintf("Adaptive task lifecycle task-lifecycle-v2: %d tasks; requested but not created=%d; created but not rendered=%d; rendered while tab not foregrounded=%d; rendered with visibility unobserved=%d; foreground tab without interaction=%d; legacy rendered without interaction=%d; started without submission=%d; submitted but not evaluated=%d; evaluated=%d. Stage latency fields are included per task; rendering is client-observed and evaluation is runtime-authoritative.", len(report.TaskLifecycle), missingCreation, missingDelivery, renderedTabNotForeground, visibilityUnobserved, tabForegroundNoInteraction, noInteraction, noSubmission, missingEvaluation, diagnosisCounts["evaluated"]),
				})
				backendBehaviorUpdates, confirmedBehaviorApplications, unobservedBehaviorUpdates := 0, 0, 0
				for _, adaptation := range report.BehaviorAdaptations {
					switch adaptation["status"] {
					case "applied_confirmed":
						backendBehaviorUpdates++
						confirmedBehaviorApplications++
					case "backend_update_unobserved":
						backendBehaviorUpdates++
						unobservedBehaviorUpdates++
					case "backend_rejected":
						backendBehaviorUpdates++
					}
				}
				report.Summary.BehaviorApplicationsConfirmed = confirmedBehaviorApplications
				behaviorSeverity := "info"
				if unobservedBehaviorUpdates > 0 {
					behaviorSeverity = "warning"
				}
				report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
					Code: "behavior_adaptation_evidence", Severity: behaviorSeverity,
					Message: fmt.Sprintf("Behavior adaptation evidence behavior-adaptation-join-v1: %d backend decisions, %d client-confirmed applications, %d backend updates without matching client application. Client observations do not authorize or alter backend decisions.", backendBehaviorUpdates, confirmedBehaviorApplications, unobservedBehaviorUpdates),
				})
				rawSubmissions := 0
				for _, event := range componentEvents {
					if event.Type == "photo_choice_response_submitted" || strings.HasSuffix(event.Type, ".photo_choice_response_submitted") {
						rawSubmissions++
					}
				}
				aggregatedSubmissions := 0
				for _, attempt := range attempts {
					if submitted, _ := attempt["has_submission"].(bool); submitted {
						aggregatedSubmissions++
					}
				}
				report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
					Code: "photo_choice_analyzer_version", Severity: "info",
					Message: fmt.Sprintf("PhotoSingleChoice analyzer psc-telemetry-v5: %d raw submissions, %d recognized submissions, %d attempt groups.", rawSubmissions, aggregatedSubmissions, len(attempts)),
				})
				if rawSubmissions > aggregatedSubmissions {
					report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
						Code: "photo_choice_aggregation_mismatch", Severity: "warning",
						Message: fmt.Sprintf("В сырой телеметрии %d отправок PhotoSingleChoice, но агрегатор распознал только %d. Сырые события сохранены для диагностики.", rawSubmissions, aggregatedSubmissions),
					})
				}
			}
		}
		if a.db != nil {
			integrity, integrityErr := loadTelemetryIntegrityReport(r.Context(), a.db, sessionID, courseID)
			if integrityErr != nil {
				log.Printf("load telemetry integrity report session=%q course=%q: %v", sessionID, courseID, integrityErr)
				report.Diagnostics = append(report.Diagnostics, learningruntime.ReportDiagnostic{
					Code: "telemetry_integrity_unavailable", Severity: "warning",
					Message: "Не удалось загрузить диагностику целостности телеметрии для этого курса.",
				})
			} else {
				report.TelemetryIntegrity = integrity
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(report); err != nil {
			log.Printf("encode learning report: %v", err)
		}
		return
	}

	var actionBytes []byte
	var actionRecordedAt time.Time
	if r.Method == http.MethodPost {
		actionRecordedAt = time.Now().UTC()
		var err error
		actionBytes, err = io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read action: "+err.Error(), http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(actionBytes))
	}

	var requestMeta struct {
		Action          string `json:"action"`
		ClientRequestID string `json:"clientRequestId"`
		ClientAttemptID string `json:"clientAttemptId"`
	}
	if r.Method == http.MethodPost {
		if err := json.Unmarshal(actionBytes, &requestMeta); err != nil {
			http.Error(w, "invalid action JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		requestMeta.ClientRequestID = strings.TrimSpace(requestMeta.ClientRequestID)
		if requestMeta.ClientRequestID == "" {
			requestMeta.ClientRequestID = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		}
		if requestMeta.ClientRequestID != "" && journalHasRequestID(a.journals[key], requestMeta.ClientRequestID) {
			// A client retry after a lost response must not execute the action twice.
			recorder := httptest.NewRecorder()
			getRequest := httptest.NewRequest(http.MethodGet, r.URL.Path, nil)
			httpapi.NewLearningHandler(session.Runtime).Handle(recorder, getRequest)
			copyRecorderResponse(w, recorder)
			return
		}
		attemptID := ""
		if requestMeta.Action == "submit" {
			var err error
			attemptID, err = newServerID()
			if err != nil {
				http.Error(w, "could not allocate attempt id", http.StatusInternalServerError)
				return
			}
		}
		metadataActionBytes, metadataErr := addActionMetadata(actionBytes, requestMeta.ClientRequestID, requestMeta.ClientAttemptID, attemptID, actionRecordedAt)
		if metadataErr != nil {
			http.Error(w, "could not prepare action metadata: "+metadataErr.Error(), http.StatusInternalServerError)
			return
		}
		actionBytes = metadataActionBytes
		r.Body = io.NopCloser(bytes.NewReader(actionBytes))
	}

	eventStart := 0
	if session.Runtime.Metrics != nil {
		eventStart = session.Runtime.Metrics.EventCount()
	}
	recorder := httptest.NewRecorder()
	httpapi.NewLearningHandler(session.Runtime).Handle(recorder, r)

	if r.Method == http.MethodPost && recorder.Code >= 200 && recorder.Code < 300 {
		if !a.authorizeCurrentLearningUnit(w, r, courseID, session.Runtime) {
			restored, _, restoreErr := a.restoreFromJournal(sessionID, courseID, a.journals[key])
			if restoreErr == nil {
				a.sessions[key] = restored
			}
			return
		}
		journalAction, err := addActionTimestamp(actionBytes, actionRecordedAt)
		if err != nil {
			http.Error(w, "could not prepare learning journal: "+err.Error(), http.StatusInternalServerError)
			return
		}
		updated := append(append([]json.RawMessage(nil), a.journals[key]...), journalAction)
		if session.Runtime.Metrics != nil {
			events := session.Runtime.Metrics.Events()
			if eventStart < len(events) {
				behaviorActions, encodeErr := behaviorUpdateJournalActions(events[eventStart:])
				if encodeErr != nil {
					http.Error(w, "could not journal behavior update: "+encodeErr.Error(), http.StatusInternalServerError)
					return
				}
				updated = append(updated, behaviorActions...)
			}
		}
		if err := a.saveJournal(sessionID, courseID, updated); err != nil {
			// Roll back in-memory state to the last durable point.
			restored, _, restoreErr := a.restoreFromJournal(sessionID, courseID, a.journals[key])
			if restoreErr == nil {
				a.sessions[key] = restored
			}
			http.Error(w, "could not save learning progress: "+err.Error(), http.StatusInternalServerError)
			return
		}
		a.journals[key] = updated
		if err := a.syncLearningRuntimeEvents(sessionID, courseID, a.journals[key], session.Runtime); err != nil {
			log.Printf("sync learning runtime telemetry session=%q course=%q: %v", sessionID, courseID, err)
		}
		// Evidence projections only change when Runtime emits a new authoritative
		// candidate. Navigation and ordinary UI actions must not rebuild every
		// ConceptState/EvidenceReviewState in the catalogue.
		needsEvidenceProjection := false
		if session.Runtime.Metrics != nil {
			newEvents := session.Runtime.Metrics.Events()
			if eventStart < len(newEvents) {
				for _, event := range newEvents[eventStart:] {
					if event.Type == "evidence_observation_candidate" {
						needsEvidenceProjection = true
						break
					}
				}
			}
		}
		if needsEvidenceProjection {
			if err := a.syncLearningEvidenceObservations(r.Context(), sessionID, session.Runtime); err != nil {
				log.Printf("persist learning EvidenceObservations session=%q course=%q: %v", sessionID, courseID, err)
			}
		}
	} else if r.Method == http.MethodPost && recorder.Code >= 400 && session.Runtime.Metrics != nil {
		// Some rejected operations (notably max-attempt enforcement) are
		// important audit evidence even though the learner action itself failed.
		// Persist only the backend-generated rejection event, not the rejected
		// submit command, so replay cannot accidentally accept it.
		events := session.Runtime.Metrics.Events()
		if eventStart < len(events) {
			rejectedActions, encodeErr := rejectedAttemptJournalActions(events[eventStart:])
			if encodeErr == nil && len(rejectedActions) > 0 {
				updated := append(append([]json.RawMessage(nil), a.journals[key]...), rejectedActions...)
				if saveErr := a.saveJournal(sessionID, courseID, updated); saveErr == nil {
					a.journals[key] = updated
					if syncErr := a.syncLearningRuntimeEvents(sessionID, courseID, updated, session.Runtime); syncErr != nil {
						log.Printf("sync rejected runtime event session=%q course=%q: %v", sessionID, courseID, syncErr)
					}
				} else {
					log.Printf("persist rejected runtime event session=%q course=%q: %v", sessionID, courseID, saveErr)
				}
			} else if encodeErr != nil {
				log.Printf("encode rejected runtime event session=%q course=%q: %v", sessionID, courseID, encodeErr)
			}
		}
	}

	for name, values := range recorder.Header() {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	status := recorder.Code
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(recorder.Body.Bytes())
}

// behaviorUpdateJournalActions persists backend policy decisions alongside
// the learner action that triggered them. Replaying these commands preserves
// the exact behavior snapshot without re-running a potentially non-deterministic
// AI/policy decision.
func behaviorUpdateJournalActions(events []learningruntime.Event) ([]json.RawMessage, error) {
	var actions []json.RawMessage
	for _, event := range events {
		if event.Type != "behavior_updated" {
			continue
		}
		patch, _ := event.Payload["patch"].(map[string]any)
		source, _ := event.Payload["source"].(string)
		reason, _ := event.Payload["reason"].(string)
		expectedVersion, _ := event.Payload["previousVersion"].(string)
		encoded, err := json.Marshal(map[string]any{
			"action": "behavior_update", "patch": patch, "source": source,
			"reason": reason, "expectedVersion": expectedVersion,
			"_recordedAt": event.TS,
		})
		if err != nil {
			return nil, err
		}
		actions = append(actions, encoded)
	}
	return actions, nil
}

// rejectedAttemptJournalActions persists backend rejections as evidence without
// replaying them as learner submissions. A rejected attempt must never become
// an accepted AttemptRecord during recovery.
func rejectedAttemptJournalActions(events []learningruntime.Event) ([]json.RawMessage, error) {
	var actions []json.RawMessage
	for _, event := range events {
		if event.Type != "attempt_rejected" {
			continue
		}
		encoded, err := json.Marshal(map[string]any{
			"action": "runtime_event", "eventType": event.Type,
			"unitId": event.UnitID, "payload": event.Payload,
			"_recordedAt": event.TS,
		})
		if err != nil {
			return nil, err
		}
		actions = append(actions, encoded)
	}
	return actions, nil
}

func newServerID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[0:4]) + "-" + hex.EncodeToString(b[4:6]) + "-" + hex.EncodeToString(b[6:8]) + "-" + hex.EncodeToString(b[8:10]) + "-" + hex.EncodeToString(b[10:16]), nil
}

func addActionMetadata(raw json.RawMessage, requestID, clientAttemptID, attemptID string, submittedAt time.Time) (json.RawMessage, error) {
	var action map[string]json.RawMessage
	if err := json.Unmarshal(raw, &action); err != nil {
		return nil, err
	}
	if requestID != "" {
		v, err := json.Marshal(requestID)
		if err != nil {
			return nil, err
		}
		action["clientRequestId"] = v
	}
	if clientAttemptID != "" {
		v, err := json.Marshal(clientAttemptID)
		if err != nil {
			return nil, err
		}
		action["clientAttemptId"] = v
	}
	if attemptID != "" {
		v, err := json.Marshal(attemptID)
		if err != nil {
			return nil, err
		}
		action["serverAttemptId"] = v
	}
	if !submittedAt.IsZero() {
		v, err := json.Marshal(submittedAt)
		if err != nil {
			return nil, err
		}
		action["_recordedAt"] = v
	}
	return json.Marshal(action)
}

func journalHasRequestID(actions []json.RawMessage, requestID string) bool {
	if requestID == "" {
		return false
	}
	for _, raw := range actions {
		var action struct {
			ClientRequestID string `json:"clientRequestId"`
		}
		if json.Unmarshal(raw, &action) == nil && action.ClientRequestID == requestID {
			return true
		}
	}
	return false
}

func copyRecorderResponse(w http.ResponseWriter, recorder *httptest.ResponseRecorder) {
	for name, values := range recorder.Header() {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	status := recorder.Code
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(recorder.Body.Bytes())
}

func addActionTimestamp(raw json.RawMessage, at time.Time) (json.RawMessage, error) {
	var action map[string]json.RawMessage
	if err := json.Unmarshal(raw, &action); err != nil {
		return nil, err
	}
	timestamp, err := json.Marshal(at)
	if err != nil {
		return nil, err
	}
	action["_recordedAt"] = timestamp
	return json.Marshal(action)
}

func (a *learningApp) journalPath(sessionID, courseID string) string {
	sum := sha256.Sum256([]byte(sessionID + "::" + courseID))
	return filepath.Join(a.sessionDir, hex.EncodeToString(sum[:])+".json")
}

const sessionJournalVersion = 1

type sessionJournal struct {
	Version   int               `json:"version"`
	SessionID string            `json:"sessionId"`
	CourseID  string            `json:"courseId"`
	UpdatedAt time.Time         `json:"updatedAt"`
	Checksum  string            `json:"checksum"`
	Actions   []json.RawMessage `json:"actions"`
}

func journalChecksum(actions []json.RawMessage) (string, error) {
	payload, err := json.Marshal(actions)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func (a *learningApp) saveJournal(sessionID, courseID string, actions []json.RawMessage) error {
	if err := os.MkdirAll(a.sessionDir, 0700); err != nil {
		return err
	}
	checksum, err := journalChecksum(actions)
	if err != nil {
		return err
	}
	journal := sessionJournal{
		Version: sessionJournalVersion, SessionID: sessionID, CourseID: courseID,
		UpdatedAt: time.Now().UTC(), Checksum: checksum, Actions: actions,
	}
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return err
	}
	path := a.journalPath(sessionID, courseID)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (a *learningApp) loadJournal(sessionID, courseID string) ([]json.RawMessage, error) {
	data, err := os.ReadFile(a.journalPath(sessionID, courseID))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var legacy []json.RawMessage
		if err := json.Unmarshal(trimmed, &legacy); err != nil {
			return nil, fmt.Errorf("decode legacy session journal: %w", err)
		}
		return legacy, nil
	}
	var journal sessionJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return nil, fmt.Errorf("decode session journal: %w", err)
	}
	if journal.Version != sessionJournalVersion {
		return nil, fmt.Errorf("unsupported session journal version %d", journal.Version)
	}
	if journal.SessionID != sessionID || journal.CourseID != courseID {
		return nil, fmt.Errorf("session journal identity mismatch")
	}
	checksum, err := journalChecksum(journal.Actions)
	if err != nil {
		return nil, err
	}
	if checksum != journal.Checksum {
		return nil, fmt.Errorf("session journal checksum mismatch")
	}
	// MarshalIndent formats embedded RawMessage values on disk. Return compact
	// action JSON so callers see stable payloads regardless of journal formatting.
	actions := make([]json.RawMessage, len(journal.Actions))
	for i, action := range journal.Actions {
		var compact bytes.Buffer
		if err := json.Compact(&compact, action); err != nil {
			return nil, fmt.Errorf("compact session journal action %d: %w", i+1, err)
		}
		actions[i] = append(json.RawMessage(nil), compact.Bytes()...)
	}
	return actions, nil
}

func (a *learningApp) restoreSession(sessionID, courseID string) (*learningruntime.Session, []json.RawMessage, error) {
	actions, err := a.loadJournal(sessionID, courseID)
	if err != nil {
		return nil, nil, err
	}
	session, _, err := a.restoreFromJournal(sessionID, courseID, actions)
	return session, actions, err
}

func (a *learningApp) restoreFromJournal(sessionID, courseID string, actions []json.RawMessage) (*learningruntime.Session, []json.RawMessage, error) {
	photos := learningruntime.NewPhotoState(a.policy, a.materials)
	rt, err := learningruntime.NewLearningRuntime(a.resources, a.registry, a.materials, photos, courseID)
	if err != nil {
		return nil, nil, err
	}
	// Replay persisted decisions only. Never execute an adaptive policy while
	// reconstructing history; it would duplicate or diverge from journaled updates.
	rt.BehaviorPolicy = nil
	for i, raw := range actions {
		var action struct {
			Action          string         `json:"action"`
			ElementID       string         `json:"elementId"`
			OptionID        string         `json:"optionId"`
			Answer          any            `json:"answer"`
			RecordedAt      time.Time      `json:"_recordedAt"`
			AttemptID       string         `json:"serverAttemptId"`
			ClientAttemptID string         `json:"clientAttemptId"`
			Patch           map[string]any `json:"patch"`
			Source          string         `json:"source"`
			Reason          string         `json:"reason"`
			ExpectedVersion string         `json:"expectedVersion"`
		}
		if err := json.Unmarshal(raw, &action); err != nil {
			return nil, nil, fmt.Errorf("decode saved action %d: %w", i+1, err)
		}
		if action.Action == "behavior_update" {
			eventStart := 0
			if rt.Metrics != nil {
				eventStart = rt.Metrics.EventCount()
			}
			if _, err := rt.ApplyBehaviorUpdate(learningruntime.BehaviorUpdate{
				Patch: action.Patch, Source: action.Source, Reason: action.Reason,
				ExpectedVersion: action.ExpectedVersion,
			}); err != nil {
				return nil, nil, fmt.Errorf("replay behavior update %d: %w", i+1, err)
			}
			if !action.RecordedAt.IsZero() && rt.Metrics != nil {
				rt.Metrics.StampEventsSince(eventStart, action.RecordedAt)
			}
			continue
		}
		if action.Action == "runtime_event" {
			var event struct {
				EventType  string         `json:"eventType"`
				UnitID     string         `json:"unitId"`
				Payload    map[string]any `json:"payload"`
				RecordedAt time.Time      `json:"_recordedAt"`
			}
			if err := json.Unmarshal(raw, &event); err != nil {
				return nil, nil, fmt.Errorf("decode runtime event %d: %w", i+1, err)
			}
			if event.EventType == "" || rt.Metrics == nil {
				return nil, nil, fmt.Errorf("runtime event %d is incomplete", i+1)
			}
			start := rt.Metrics.EventCount()
			rt.Metrics.LogEvent(event.EventType, event.UnitID, event.Payload)
			if !event.RecordedAt.IsZero() {
				rt.Metrics.StampEventsSince(start, event.RecordedAt)
			}
			continue
		}
		if action.Action == "reset" {
			if err := rt.Reset(); err != nil {
				return nil, nil, fmt.Errorf("replay reset %d: %w", i+1, err)
			}
			// Reset replaces Metrics, so all events in the new journal epoch
			// belong to this reset action and receive its durable timestamp.
			if !action.RecordedAt.IsZero() && rt.Metrics != nil {
				rt.Metrics.StampEventsSince(0, action.RecordedAt)
			}
			continue
		}
		token, err := learningruntime.ParseAction(action.Action)
		if err != nil {
			return nil, nil, fmt.Errorf("replay action %d: %w", i+1, err)
		}
		eventStart := 0
		if rt.Metrics != nil {
			eventStart = rt.Metrics.EventCount()
		}
		if token == learningruntime.ActionSubmit && action.AttemptID == "" {
			// Backward compatibility for v1 journal entries created before attempt IDs.
			action.AttemptID = fmt.Sprintf("legacy-attempt-%d", i+1)
		}
		if _, err := rt.HandleAction(token, learningruntime.ActionInput{
			ElementID:       action.ElementID,
			OptionID:        action.OptionID,
			Answer:          action.Answer,
			AttemptID:       action.AttemptID,
			ClientAttemptID: action.ClientAttemptID,
			SubmittedAt:     action.RecordedAt,
		}); err != nil {
			return nil, nil, fmt.Errorf("replay action %d (%s): %w", i+1, action.Action, err)
		}
		// Journal v1 entries created before timestamp support remain valid:
		// their zero timestamp leaves replay-generated event times untouched.
		if !action.RecordedAt.IsZero() && rt.Metrics != nil {
			rt.Metrics.StampEventsSince(eventStart, action.RecordedAt)
		}
	}
	// Attach the policy only after replay. Historical policy decisions are
	// restored from behavior_update journal entries, never recomputed.
	if a.behaviorPolicy != nil {
		rt.BehaviorPolicy = a.behaviorPolicy
	} else if rt.Course.Course.BehaviorAdaptation.Enabled {
		rt.BehaviorPolicy = learningruntime.NewConfiguredBehaviorPolicy(rt.Course.Course.BehaviorAdaptation)
	}
	return learningruntime.NewSession(sessionID, courseID, rt, photos), actions, nil
}
