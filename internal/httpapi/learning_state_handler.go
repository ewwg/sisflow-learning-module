package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/learningprojection"
	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/adaptive"
	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/rotation"
	"github.com/sisflow/learning-module/learning/skilllevel"
	"github.com/sisflow/learning-module/learning/taskinstance"
)

const maxLearningStateBody = 1 << 20 // 1 MiB

// LearningStateRepository is the persistence boundary used by the HTTP API.
// Ownership is resolved by the repository from the supplied activity session.
type learningConceptStateProjector interface {
	ProjectConceptState(
		ctx context.Context,
		sessionID string,
		conceptID string,
		project func([]learningstore.HistoryRecord) (json.RawMessage, time.Time, error),
	) error
}

type LearningStateRepository interface {
	GetConceptState(ctx context.Context, sessionID, conceptID string) (json.RawMessage, error)
	GetMechanicState(ctx context.Context, sessionID, conceptID, mechanicID string) (json.RawMessage, error)
	GetReviewState(ctx context.Context, sessionID, conceptID, evidenceID string) (json.RawMessage, error)
	AppendHistory(ctx context.Context, sessionID string, event learningstore.HistoryEvent) (learningstore.HistoryRecord, error)
	ListHistory(ctx context.Context, sessionID string, afterSequence int64, limit int) ([]learningstore.HistoryRecord, error)
}

// TaskRuntimeLauncher enters a published course exercise in the existing
// LearningRuntime and returns its normal learning response. The implementation
// lives in cmd/server so the HTTP API does not own or duplicate Runtime state.
type TaskRuntimeLauncher interface {
	LaunchTask(ctx context.Context, sessionID, courseID, exerciseID, taskInstanceID string) (json.RawMessage, error)
}

type SkillCatalogEntry struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type skillStateResponse struct {
	skilllevel.SkillState
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

type LearningStateHandler struct {
	Repository     LearningStateRepository
	TaskLauncher   TaskRuntimeLauncher
	SkillMappings  []skilllevel.Mapping
	SkillPolicies  []skilllevel.SkillPolicy
	MappingVersion string
	ContentBundles map[string]rotation.ContentBundle
	Concepts       map[string]mastery.Concept
	SkillCatalog   map[string]SkillCatalogEntry
}

func (h *LearningStateHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.Repository == nil {
		http.Error(w, "learning state persistence is not configured", http.StatusServiceUnavailable)
		return
	}
	sessionID := strings.TrimSpace(r.Header.Get("X-Session-Id"))
	if sessionID == "" || sessionID == "anonymous" {
		http.Error(w, "X-Session-Id header with an activity session id is required", http.StatusBadRequest)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/learning-state"), "/")
	parts := strings.Split(path, "/")
	if path == "" {
		http.NotFound(w, r)
		return
	}

	switch {
	case len(parts) == 2 && parts[0] == "concepts":
		h.handleConcept(w, r, sessionID, parts[1])
	case len(parts) == 4 && parts[0] == "concepts" && parts[2] == "mechanics":
		h.handleMechanic(w, r, sessionID, parts[1], parts[3])
	case len(parts) == 4 && parts[0] == "concepts" && parts[2] == "reviews":
		h.handleReview(w, r, sessionID, parts[1], parts[3])
	case len(parts) == 3 && parts[0] == "concepts" && parts[2] == "next-evidence":
		h.handleNextEvidence(w, r, sessionID, parts[1])
	case len(parts) == 3 && parts[0] == "concepts" && parts[2] == "next-task":
		h.handleNextTask(w, r, sessionID, parts[1])
	case len(parts) == 1 && parts[0] == "history":
		h.handleHistory(w, r, sessionID)
	case len(parts) == 1 && parts[0] == "skills":
		h.handleSkills(w, r, sessionID)
	case len(parts) == 2 && parts[0] == "skills" && parts[1] == "timeline":
		h.handleSkillTimeline(w, r, sessionID)
	default:
		http.NotFound(w, r)
	}
}

type nextEvidenceRequest struct {
	EventID             string                  `json:"event_id"`
	ProgressionMode     mastery.ProgressionMode `json:"progression_mode"`
	Now                 string                  `json:"now,omitempty"`
	StabilityWindowSize int                     `json:"stability_window_size,omitempty"`
}

func (h *LearningStateHandler) handleNextEvidence(w http.ResponseWriter, r *http.Request, sessionID, conceptID string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	bundle, ok := h.ContentBundles[conceptID]
	if !ok {
		http.NotFound(w, r)
		return
	}
	var req nextEvidenceRequest
	if !decodeLearningJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.EventID) == "" {
		http.Error(w, "event_id is required", http.StatusBadRequest)
		return
	}
	if req.ProgressionMode != mastery.ProgressionReinforce && req.ProgressionMode != mastery.ProgressionAdvance && req.ProgressionMode != mastery.ProgressionChallenge {
		http.Error(w, "progression_mode must be REINFORCE, ADVANCE, or CHALLENGE", http.StatusBadRequest)
		return
	}
	if req.Now == "" {
		req.Now = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}
	result, err := adaptive.SelectNextEvidenceForTraining(r.Context(), adaptive.SelectNextEvidenceRequest{
		Repository: h.Repository, SessionID: sessionID, Bundle: bundle, ConceptID: conceptID,
		ProgressionMode: req.ProgressionMode, Now: req.Now, EventID: req.EventID,
		StabilityWindowSize: req.StabilityWindowSize,
	})
	if err != nil {
		log.Printf("select next Evidence session=%q concept=%q: %v", sessionID, conceptID, err)
		if errors.Is(err, learningstore.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, learningstore.ErrInvalidSession) {
			http.Error(w, "unknown or invalid activity session", http.StatusBadRequest)
			return
		}
		http.Error(w, "select next Evidence", http.StatusInternalServerError)
		return
	}
	writeLearningJSON(w, http.StatusOK, result)
}

type nextTaskRequest struct {
	EventID             string                  `json:"event_id"`
	TaskEventID         string                  `json:"task_event_id"`
	TaskInstanceID      string                  `json:"task_instance_id"`
	Seed                uint64                  `json:"seed"`
	VariantID           string                  `json:"variant_id,omitempty"`
	ProgressionMode     mastery.ProgressionMode `json:"progression_mode"`
	Now                 string                  `json:"now,omitempty"`
	CreatedAt           string                  `json:"created_at,omitempty"`
	StabilityWindowSize int                     `json:"stability_window_size,omitempty"`
}

type taskInstanceHistoryPayload struct {
	SelectionEventID string                    `json:"selection_event_id"`
	CourseID         string                    `json:"course_id"`
	ExerciseID       string                    `json:"exercise_id"`
	TaskInstance     taskinstance.TaskInstance `json:"task_instance"`
}

// handleNextTask completes the selection -> Trainer resolution -> reproducible
// TaskInstance creation path inside the single Go backend.
func (h *LearningStateHandler) handleNextTask(w http.ResponseWriter, r *http.Request, sessionID, conceptID string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	bundle, ok := h.ContentBundles[conceptID]
	if !ok {
		http.NotFound(w, r)
		return
	}
	var req nextTaskRequest
	if !decodeLearningJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.EventID) == "" || strings.TrimSpace(req.TaskEventID) == "" || strings.TrimSpace(req.TaskInstanceID) == "" {
		http.Error(w, "event_id, task_event_id, and task_instance_id are required", http.StatusBadRequest)
		return
	}
	if req.ProgressionMode != mastery.ProgressionReinforce && req.ProgressionMode != mastery.ProgressionAdvance && req.ProgressionMode != mastery.ProgressionChallenge {
		http.Error(w, "progression_mode must be REINFORCE, ADVANCE, or CHALLENGE", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.CreatedAt) == "" {
		http.Error(w, "created_at is required for a reproducible TaskInstance", http.StatusBadRequest)
		return
	}
	if req.Now == "" {
		req.Now = req.CreatedAt
	}
	// Rebuild the authoritative snapshot from immutable History immediately
	// before selection. This makes the adaptive endpoint self-consistent even
	// when an earlier runtime telemetry projection was delayed or retried.
	if projector, ok := h.Repository.(learningConceptStateProjector); ok {
		var concept *mastery.Concept
		for i := range bundle.Concepts {
			if bundle.Concepts[i].ID == conceptID {
				concept = &bundle.Concepts[i]
				break
			}
		}
		if concept == nil {
			log.Printf("adaptive TaskInstance selection: Concept %q missing from its ContentBundle", conceptID)
			http.Error(w, "Concept is missing from adaptive ContentBundle", http.StatusInternalServerError)
			return
		}
		projectionTime, parseErr := time.Parse(time.RFC3339Nano, req.Now)
		if parseErr != nil {
			http.Error(w, "now must be a valid RFC3339 date-time", http.StatusBadRequest)
			return
		}
		if _, projectErr := learningprojection.RebuildConceptStateFromHistory(
			r.Context(), projector, sessionID, *concept, projectionTime, adaptiveStabilityWindowSize(req.StabilityWindowSize),
		); projectErr != nil {
			log.Printf("project ConceptState before adaptive selection session=%q concept=%q: %v", sessionID, conceptID, projectErr)
			http.Error(w, "could not project ConceptState from History", http.StatusInternalServerError)
			return
		}
	}

	selection, err := adaptive.SelectNextEvidenceForTraining(r.Context(), adaptive.SelectNextEvidenceRequest{
		Repository: h.Repository, SessionID: sessionID, Bundle: bundle, ConceptID: conceptID,
		ProgressionMode: req.ProgressionMode, Now: req.Now, EventID: req.EventID,
		StabilityWindowSize: req.StabilityWindowSize,
	})
	if err != nil {
		log.Printf("select next Evidence for TaskInstance session=%q concept=%q: %v", sessionID, conceptID, err)
		writeLearningStoreError(w, err, "select next Evidence for TaskInstance")
		return
	}
	if selection.Selection.Status != "selected" || selection.Selection.Candidate == nil {
		writeLearningJSON(w, http.StatusOK, map[string]any{"status": selection.Selection.Status, "selection": selection.Selection})
		return
	}
	candidate := selection.Selection.Candidate
	plan := candidate.TrainerPlan
	var selected *rotation.Variant
	if plan.Status == "selected" && plan.Variant != nil {
		selected = plan.Variant
		if req.VariantID != "" && req.VariantID != selected.ID {
			http.Error(w, "variant_id does not match the uniquely eligible Variant", http.StatusUnprocessableEntity)
			return
		}
	} else if plan.Status == "selection_required" {
		if req.VariantID == "" {
			writeLearningJSON(w, http.StatusOK, map[string]any{
				"status": "variant_selection_required", "selection": selection.Selection,
				"eligible_variant_ids": candidate.EligibleVariantIDs,
			})
			return
		}
		for i := range bundle.Variants {
			variant := &bundle.Variants[i]
			if variant.ID == req.VariantID {
				for _, eligibleID := range candidate.EligibleVariantIDs {
					if eligibleID == variant.ID {
						selected = variant
						break
					}
				}
				break
			}
		}
		if selected == nil {
			http.Error(w, "variant_id is not eligible for the selected Evidence and target level", http.StatusUnprocessableEntity)
			return
		}
	} else {
		http.Error(w, "selected Evidence has no resolvable Trainer plan", http.StatusConflict)
		return
	}
	if h.TaskLauncher == nil {
		http.Error(w, "LearningRuntime task launcher is not configured", http.StatusServiceUnavailable)
		return
	}
	courseID, _ := selected.Payload["course_id"].(string)
	exerciseID, _ := selected.Payload["exercise_id"].(string)
	if strings.TrimSpace(courseID) == "" || strings.TrimSpace(exerciseID) == "" {
		http.Error(w, "selected Variant payload must identify course_id and exercise_id", http.StatusUnprocessableEntity)
		return
	}
	instance, err := taskinstance.Create(taskinstance.CreateInput{
		ID: req.TaskInstanceID, Variant: *selected, Seed: req.Seed, CreatedAt: req.CreatedAt,
	})
	if err != nil {
		http.Error(w, "create TaskInstance: "+err.Error(), http.StatusBadRequest)
		return
	}
	occurredAt, err := time.Parse(time.RFC3339Nano, req.CreatedAt)
	if err != nil {
		http.Error(w, "created_at must be a valid RFC3339 date-time", http.StatusBadRequest)
		return
	}
	payload, err := json.Marshal(taskInstanceHistoryPayload{
		SelectionEventID: req.EventID, CourseID: courseID, ExerciseID: exerciseID, TaskInstance: instance,
	})
	if err != nil {
		http.Error(w, "encode TaskInstance History", http.StatusInternalServerError)
		return
	}
	record, err := h.Repository.AppendHistory(r.Context(), sessionID, learningstore.HistoryEvent{
		EventID: req.TaskEventID, EventType: "task_instance_created", OccurredAt: occurredAt,
		ConceptID: conceptID, EvidenceID: candidate.EvidenceID, Payload: payload,
	})
	if err != nil {
		writeLearningStoreError(w, err, "persist TaskInstance History")
		return
	}
	if record.EventType != "task_instance_created" || record.ConceptID != conceptID || record.EvidenceID != candidate.EvidenceID {
		http.Error(w, "task_event_id already exists with a different event", http.StatusConflict)
		return
	}
	var persisted taskInstanceHistoryPayload
	if err := json.Unmarshal(record.Payload, &persisted); err != nil || persisted.SelectionEventID != req.EventID || (persisted.CourseID != "" && persisted.CourseID != courseID) || (persisted.ExerciseID != "" && persisted.ExerciseID != exerciseID) || !reflect.DeepEqual(persisted.TaskInstance, instance) {
		http.Error(w, "task_event_id already exists with a different TaskInstance", http.StatusConflict)
		return
	}
	runtimeResponse, err := h.TaskLauncher.LaunchTask(r.Context(), sessionID, courseID, exerciseID, instance.ID)
	if err != nil {
		http.Error(w, "launch selected exercise in LearningRuntime: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if !json.Valid(runtimeResponse) {
		http.Error(w, "LearningRuntime returned an invalid response", http.StatusInternalServerError)
		return
	}
	writeLearningJSON(w, http.StatusCreated, map[string]any{
		"status": "created", "selection": selection.Selection,
		"course_id": courseID, "exercise_id": exerciseID,
		"variant": selected, "task_instance": instance, "history_record": record,
		"runtime": runtimeResponse,
	})
}

func (h *LearningStateHandler) handleSkills(w http.ResponseWriter, r *http.Request, sessionID string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if len(h.SkillMappings) == 0 {
		http.Error(w, "Skill mappings are not configured", http.StatusServiceUnavailable)
		return
	}
	states := make(map[string]mastery.ConceptState)
	for _, mapping := range h.SkillMappings {
		if _, loaded := states[mapping.ConceptID]; loaded {
			continue
		}
		raw, err := h.Repository.GetConceptState(r.Context(), sessionID, mapping.ConceptID)
		if errors.Is(err, learningstore.ErrNotFound) {
			continue
		}
		if err != nil {
			writeLearningStoreError(w, err, "load Skill ConceptState")
			return
		}
		var state mastery.ConceptState
		if err := json.Unmarshal(raw, &state); err != nil {
			http.Error(w, "stored ConceptState is invalid", http.StatusInternalServerError)
			return
		}
		if state.ConceptID != "" && state.ConceptID != mapping.ConceptID {
			http.Error(w, "stored ConceptState belongs to another Concept", http.StatusInternalServerError)
			return
		}
		state.ConceptID = mapping.ConceptID
		states[mapping.ConceptID] = state
	}
	projected, err := skilllevel.ProjectConfigured(skilllevel.MappingFile{Version: h.MappingVersion, Mappings: h.SkillMappings, Policies: h.SkillPolicies}, states)
	if err != nil {
		http.Error(w, "project SkillLevel", http.StatusInternalServerError)
		return
	}
	response := make([]skillStateResponse, 0, len(projected))
	for _, state := range projected {
		entry := h.SkillCatalog[state.SkillID]
		response = append(response, skillStateResponse{
			SkillState: state, Title: entry.Title, Description: entry.Description,
		})
	}
	writeLearningJSON(w, http.StatusOK, map[string]any{"skills": response})
}

// skillTimelinePoint is a server-projected snapshot after one immutable
// Evidence event. Levels are calculated by replaying the canonical Mastery
// rules and applying the configured Concept-to-Skill policies.
type skillTimelinePoint struct {
	Sequence   int64                   `json:"sequence"`
	OccurredAt time.Time               `json:"occurred_at"`
	EventType  string                  `json:"event_type"`
	Skills     []skilllevel.SkillState `json:"skills"`
}

func (h *LearningStateHandler) handleSkillTimeline(w http.ResponseWriter, r *http.Request, sessionID string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if len(h.SkillMappings) == 0 || len(h.SkillPolicies) == 0 || len(h.Concepts) == 0 {
		http.Error(w, "Skill mappings, policies, and Mastery Concepts are required", http.StatusServiceUnavailable)
		return
	}

	const pageSize = 500
	after := int64(0)
	all := make([]learningstore.HistoryRecord, 0)
	for {
		page, err := h.Repository.ListHistory(r.Context(), sessionID, after, pageSize)
		if err != nil {
			writeLearningStoreError(w, err, "load learning history for Skill timeline")
			return
		}
		if len(page) == 0 {
			break
		}
		all = append(all, page...)
		last := page[len(page)-1].Sequence
		if last <= after {
			http.Error(w, "learning history sequence did not advance", http.StatusInternalServerError)
			return
		}
		after = last
		if len(page) < pageSize {
			break
		}
	}

	mappedConcepts := make(map[string]bool)
	for _, mapping := range h.SkillMappings {
		mappedConcepts[mapping.ConceptID] = true
	}
	states := make(map[string]mastery.ConceptState)
	points := make([]skillTimelinePoint, 0)
	seenEventIDs := make(map[string]bool)
	seenObservationIDs := make(map[string]bool)
	var previousSequence int64
	for _, record := range all {
		if record.Sequence <= previousSequence {
			http.Error(w, "learning history sequence is not strictly increasing", http.StatusInternalServerError)
			return
		}
		previousSequence = record.Sequence
		if record.EventType != mastery.HistoryEvidenceObservationRecorded && record.EventType != mastery.HistoryEvidenceReopened {
			continue
		}
		if strings.TrimSpace(record.EventID) == "" || seenEventIDs[record.EventID] || record.OccurredAt.IsZero() {
			http.Error(w, "learning history contains an invalid or duplicate event", http.StatusInternalServerError)
			return
		}
		seenEventIDs[record.EventID] = true
		conceptID := record.ConceptID
		if conceptID == "" && record.EventType == mastery.HistoryEvidenceObservationRecorded {
			var payload struct {
				Observation mastery.EvidenceObservation `json:"observation"`
			}
			if err := json.Unmarshal(record.Payload, &payload); err != nil {
				http.Error(w, "invalid Evidence observation in learning history", http.StatusInternalServerError)
				return
			}
			conceptID = payload.Observation.ConceptID
		}
		if !mappedConcepts[conceptID] {
			continue
		}
		concept, ok := h.Concepts[conceptID]
		if !ok {
			http.Error(w, "Mastery Concept is missing for mapped Concept "+conceptID, http.StatusInternalServerError)
			return
		}
		state, exists := states[conceptID]
		var err error
		if !exists {
			state, err = mastery.CreateInitialConceptState(concept, record.OccurredAt.UTC().Format(time.RFC3339Nano))
			if err != nil {
				http.Error(w, "initialize historical Mastery state: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		switch record.EventType {
		case mastery.HistoryEvidenceObservationRecorded:
			var payload struct {
				Observation mastery.EvidenceObservation `json:"observation"`
			}
			if err := json.Unmarshal(record.Payload, &payload); err != nil {
				http.Error(w, "invalid Evidence observation in learning history", http.StatusInternalServerError)
				return
			}
			observation := payload.Observation
			if strings.TrimSpace(observation.ID) == "" || seenObservationIDs[observation.ID] {
				http.Error(w, "learning history contains an invalid or duplicate EvidenceObservation", http.StatusInternalServerError)
				return
			}
			seenObservationIDs[observation.ID] = true
			if observation.ConceptID != conceptID || (record.ConceptID != "" && record.ConceptID != conceptID) || (record.EvidenceID != "" && record.EvidenceID != observation.EvidenceID) {
				http.Error(w, "Evidence observation belongs to another Concept or Evidence", http.StatusInternalServerError)
				return
			}
			observationAt, observationTimeErr := time.Parse(time.RFC3339Nano, observation.CreatedAt)
			if observationTimeErr != nil {
				http.Error(w, "Evidence observation has an invalid created_at", http.StatusInternalServerError)
				return
			}
			delta := observationAt.Sub(record.OccurredAt)
			if delta < 0 {
				delta = -delta
			}
			if delta >= time.Microsecond {
				http.Error(w, "Evidence observation created_at does not match History occurred_at", http.StatusInternalServerError)
				return
			}
			state, err = mastery.ApplyConceptEvidenceObservation(concept, state, observation, learningprojection.DefaultStabilityWindowSize)
		case mastery.HistoryEvidenceReopened:
			if record.ConceptID != conceptID || strings.TrimSpace(record.EvidenceID) == "" {
				http.Error(w, "Evidence reopen event is missing its Concept or Evidence", http.StatusInternalServerError)
				return
			}
			state, err = mastery.ReopenConceptEvidence(concept, state, record.EvidenceID, record.OccurredAt.UTC().Format(time.RFC3339Nano))
		}
		if err != nil {
			http.Error(w, "replay Mastery history: "+err.Error(), http.StatusInternalServerError)
			return
		}
		states[conceptID] = state
		skills, err := skilllevel.ProjectConfigured(skilllevel.MappingFile{
			Version: h.MappingVersion, Mappings: h.SkillMappings, Policies: h.SkillPolicies,
		}, states)
		if err != nil {
			http.Error(w, "project historical SkillLevel: "+err.Error(), http.StatusInternalServerError)
			return
		}
		points = append(points, skillTimelinePoint{
			Sequence: record.Sequence, OccurredAt: record.OccurredAt.UTC(), EventType: record.EventType, Skills: skills,
		})
	}
	writeLearningJSON(w, http.StatusOK, map[string]any{"timeline": points, "mapping_version": h.MappingVersion})
}

func (h *LearningStateHandler) handleConcept(w http.ResponseWriter, r *http.Request, sessionID, conceptID string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "ConceptState is a derived projection and cannot be written through the API", http.StatusMethodNotAllowed)
		return
	}
	concept, hasDefinition := h.Concepts[conceptID]
	state, err := h.Repository.GetConceptState(r.Context(), sessionID, conceptID)
	if errors.Is(err, learningstore.ErrNotFound) {
		if !hasDefinition {
			http.NotFound(w, r)
			return
		}
		state = json.RawMessage("null")
	} else if err != nil {
		writeLearningStoreError(w, err, "load ConceptState")
		return
	}
	var title any
	var definition any
	if hasDefinition {
		title = concept.Title
		definition = concept.Definition
	}
	writeLearningJSON(w, http.StatusOK, map[string]any{
		"concept_id": conceptID, "title": title, "definition": definition, "state": state,
	})
}

func (h *LearningStateHandler) handleMechanic(w http.ResponseWriter, r *http.Request, sessionID, conceptID, mechanicID string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "ConceptMechanicState is a derived projection and cannot be written through the API", http.StatusMethodNotAllowed)
		return
	}
	state, err := h.Repository.GetMechanicState(r.Context(), sessionID, conceptID, mechanicID)
	if errors.Is(err, learningstore.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeLearningStoreError(w, err, "load ConceptMechanicState")
		return
	}
	writeLearningJSON(w, http.StatusOK, map[string]any{"concept_id": conceptID, "mechanic_id": mechanicID, "state": state})
}

func (h *LearningStateHandler) handleReview(w http.ResponseWriter, r *http.Request, sessionID, conceptID, evidenceID string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "EvidenceReviewState is a derived projection and cannot be written through the API", http.StatusMethodNotAllowed)
		return
	}
	state, err := h.Repository.GetReviewState(r.Context(), sessionID, conceptID, evidenceID)
	if errors.Is(err, learningstore.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeLearningStoreError(w, err, "load EvidenceReviewState")
		return
	}
	writeLearningJSON(w, http.StatusOK, map[string]any{"concept_id": conceptID, "evidence_id": evidenceID, "state": state})
}

func (h *LearningStateHandler) handleHistory(w http.ResponseWriter, r *http.Request, sessionID string) {
	switch r.Method {
	case http.MethodPost:
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "History is append-only and events can only be written by trusted server workflows", http.StatusMethodNotAllowed)
	case http.MethodGet:
		after := int64(0)
		if raw := r.URL.Query().Get("after_sequence"); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed < 0 {
				http.Error(w, "after_sequence must be a non-negative integer", http.StatusBadRequest)
				return
			}
			after = parsed
		}
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 500 {
				http.Error(w, "limit must be between 1 and 500", http.StatusBadRequest)
				return
			}
			limit = parsed
		}
		events, err := h.Repository.ListHistory(r.Context(), sessionID, after, limit)
		if err != nil {
			writeLearningStoreError(w, err, "list learning history")
			return
		}
		writeLearningJSON(w, http.StatusOK, map[string]any{"events": events, "after_sequence": after, "limit": limit})
	default:
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func decodeLearningJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxLearningStateBody)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(dst); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		http.Error(w, "request must contain exactly one JSON value", http.StatusBadRequest)
		return false
	}
	return true
}

func validJSONObject(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}

func writeLearningJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func adaptiveStabilityWindowSize(value int) int {
	if value > 0 {
		return value
	}
	return learningprojection.DefaultStabilityWindowSize
}

func writeLearningStoreError(w http.ResponseWriter, err error, operation string) {
	if errors.Is(err, learningstore.ErrInvalidSession) {
		http.Error(w, "unknown or invalid activity session", http.StatusBadRequest)
		return
	}
	if errors.Is(err, learningstore.ErrHistoryConflict) {
		http.Error(w, "event_id already exists with different event content", http.StatusConflict)
		return
	}
	http.Error(w, operation, http.StatusInternalServerError)
}
