package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

type learningResponse struct {
	Course         learningCourseResponse              `json:"course"`
	Unit           *learningUnitResponse               `json:"unit,omitempty"`
	Screen         learningScreenResponse              `json:"screen"`
	State          string                              `json:"state"`
	Evaluation     *learningEvaluation                 `json:"evaluation,omitempty"`
	Behavior       map[string]any                      `json:"behavior,omitempty"`
	Feedback       *learningFeedback                   `json:"feedback,omitempty"`
	Attempts       int                                 `json:"attempts,omitempty"`
	AttemptHistory []learningruntime.AttemptRecord     `json:"attemptHistory,omitempty"`
	Assessment     learningruntime.AssessmentSnapshot  `json:"assessment"`
	Progress       learningruntime.ProgressSnapshot    `json:"progress"`
	Mentoring      *learningruntime.MentoringResponse  `json:"mentoring,omitempty"`
	Development    learningruntime.DevelopmentSnapshot `json:"development"`
}

type learningUnitResponse struct {
	ID         string `json:"id"`
	Index      int    `json:"index"`
	Total      int    `json:"total"`
	Title      string `json:"title,omitempty"`
	Type       string `json:"type,omitempty"`
	ExerciseID string `json:"exerciseId,omitempty"`
	ContentID  string `json:"contentId,omitempty"`
	ScreenID   string `json:"screenId,omitempty"`
}

// /////////////////////
type LearningHandler struct {
	runtime *learningruntime.LearningRuntime
}

func NewLearningHandler(rt *learningruntime.LearningRuntime) *LearningHandler {
	return &LearningHandler{runtime: rt}
}

func (h *LearningHandler) Handle(w http.ResponseWriter, r *http.Request) {
	h.handleLearning(w, r)
}

type learningActionRequest struct {
	Action          string    `json:"action"`
	ElementID       string    `json:"elementId"`
	OptionID        string    `json:"optionId"`
	Answer          any       `json:"answer"`
	AttemptID       string    `json:"serverAttemptId"`
	ClientAttemptID string    `json:"clientAttemptId"`
	RequestID       string    `json:"clientRequestId"`
	RecordedAt      time.Time `json:"_recordedAt"`
}

type learningFeedback struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Text     string `json:"text"`
}

type learningCourseResponse struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Entry   string `json:"entry"`
}

type learningScreenResponse struct {
	ID        string                 `json:"id"`
	Version   string                 `json:"version"`
	Layout    learningruntime.Layout `json:"layout"`
	Elements  []learningElement      `json:"elements"`
	Materials []learningMaterial     `json:"materials"`
}

type learningElement struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
}

type learningMaterial struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Asset       string         `json:"asset"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type learningEvaluation struct {
	AttemptID      string    `json:"attemptId,omitempty"`
	SubmittedAt    time.Time `json:"submittedAt,omitempty"`
	ExerciseID     string    `json:"exerciseId"`
	ElementID      string    `json:"elementId"`
	Operation      string    `json:"operation"`
	Skill          string    `json:"skill"`
	Answer         any       `json:"answer"`
	Correct        bool      `json:"correct"`
	PartialCredit  float64   `json:"partialCredit,omitempty"`
	Result         string    `json:"result"`
	HitHotspotID   string    `json:"hitHotspotId,omitempty"`
	WhyWrong       string    `json:"whyWrong,omitempty"`
	Basis          string    `json:"basis,omitempty"`
	SuccessMessage string    `json:"successMessage,omitempty"`
}

func (h *LearningHandler) handleLearning(
	w http.ResponseWriter,
	r *http.Request,
) {
	log.Printf("[learning] REQUEST method=%s path=%s", r.Method, r.URL.Path)

	if h == nil || h.runtime == nil {
		http.Error(w, "learning runtime is nil", http.StatusInternalServerError)
		return
	}

	courseID := strings.TrimSpace(strings.TrimPrefix(
		r.URL.Path, "/api/v1/learning/",
	))
	if courseID == "" {
		http.Error(w, "course id is empty", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.handleGet(w, courseID)
	case http.MethodPost:
		h.handleAction(w, r, courseID)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *LearningHandler) handleGet(w http.ResponseWriter, courseID string) {
	h.writeResponse(w, http.StatusOK)
}

func (h *LearningHandler) handleAction(
	w http.ResponseWriter,
	r *http.Request,
	courseID string,
) {
	var request learningActionRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
		return
	}

	request.Action = strings.TrimSpace(request.Action)
	request.ElementID = strings.TrimSpace(request.ElementID)
	request.OptionID = strings.TrimSpace(request.OptionID)

	log.Printf(
		"[learning] ACTION course=%q action=%q element=%q option=%q answer=%v",
		courseID, request.Action, request.ElementID, request.OptionID, request.Answer,
	)

	if request.Action == "reset" {
		if err := h.runtime.Reset(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		h.writeResponse(w, http.StatusOK)
		return
	}

	action, err := learningruntime.ParseAction(request.Action)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if action == learningruntime.ActionSubmit {
		if request.ElementID == "" {
			http.Error(w, "submit requires elementId", http.StatusBadRequest)
			return
		}
		if request.Answer == nil && request.OptionID == "" {
			http.Error(w, "submit requires answer", http.StatusBadRequest)
			return
		}
	}

	result, err := h.runtime.HandleAction(
		action,
		learningruntime.ActionInput{
			ElementID:       request.ElementID,
			OptionID:        request.OptionID,
			Answer:          request.Answer,
			AttemptID:       request.AttemptID,
			ClientAttemptID: request.ClientAttemptID,
			SubmittedAt:     request.RecordedAt,
		},
	)
	if err != nil {
		log.Printf(
			"[learning] ERROR HandleAction course=%q action=%q: %v",
			courseID, action, err,
		)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	log.Printf("[learning] ACTION RESULT course=%q action=%q result=%+v",
		courseID, action, result)

	h.writeResponse(w, http.StatusOK)
}

func (h *LearningHandler) writeResponse(w http.ResponseWriter, status int) {
	response := h.buildResponse()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Printf("[learning] ERROR encode response: %v", err)
	}
}

func (h *LearningHandler) buildResponse() learningResponse {
	unit, err := h.runtime.CurrentUnit()
	if err != nil {
		log.Printf("[learning] ERROR buildResponse CurrentUnit: %v", err)
		return learningResponse{}
	}

	screen := h.runtime.CurrentScreen
	evaluation := h.runtime.Evaluation()

	course := h.runtime.CourseDefinition()
	unitIndex, unitTotal := h.runtime.CurrentUnitPosition()

	response := learningResponse{
		Course: learningCourseResponse{
			ID:      course.ID,
			Version: course.Version,
			Title:   course.Title,
			Entry:   course.Entry,
		},
		Unit: &learningUnitResponse{
			ID: unit.ID, Index: unitIndex, Total: unitTotal, Title: unit.Title,
			Type: unit.Type, ExerciseID: derefString(unit.Exercise),
			ContentID: unit.Content, ScreenID: unit.Screen,
		},
		Screen: learningScreenResponse{
			ID:        screen.ScreenID,
			Version:   screen.Version,
			Layout:    screen.Layout,
			Elements:  make([]learningElement, 0, len(screen.Elements)),
			Materials: make([]learningMaterial, 0, len(screen.Materials)),
		},
		State:          string(h.runtimeState()),
		Behavior:       h.runtime.Behavior(),
		Attempts:       h.runtime.Attempts(),
		AttemptHistory: h.runtime.AttemptsHistory(),
		Assessment:     h.runtime.Assessment(),
		Progress:       h.runtime.ProgressSnapshot(),
		Mentoring:      h.runtime.Mentoring(),
		Development:    h.runtime.Development(),
	}
	for _, element := range screen.Elements {
		response.Screen.Elements = append(
			response.Screen.Elements,
			learningElement{
				ID:         element.ID,
				Type:       element.Type,
				Properties: element.Properties,
			},
		)
	}

	for _, material := range screen.Materials {
		response.Screen.Materials = append(
			response.Screen.Materials,
			learningMaterial{
				ID:          material.ID,
				Type:        material.Type,
				Asset:       material.Asset,
				Title:       material.Title,
				Description: material.Description,
				Metadata:    material.Metadata,
			},
		)
	}

	if evaluation != nil {
		response.Evaluation = &learningEvaluation{
			AttemptID:      evaluation.AttemptID,
			SubmittedAt:    evaluation.SubmittedAt,
			ExerciseID:     evaluation.ExerciseID,
			Skill:          evaluation.Skill,
			ElementID:      evaluation.ElementID,
			Operation:      evaluation.Operation,
			Answer:         evaluation.Answer,
			Correct:        evaluation.Correct,
			PartialCredit:  evaluation.PartialCredit,
			Result:         string(evaluation.Result),
			HitHotspotID:   evaluation.HitHotspotID,
			WhyWrong:       evaluation.WhyWrong,
			Basis:          evaluation.Basis,
			SuccessMessage: evaluation.SuccessMessage,
		}
	}

	if fb := h.runtime.ComputeFeedback(); fb != nil {
		response.Feedback = &learningFeedback{
			ID:       fb.ID,
			Severity: fb.Severity,
			Text:     fb.Text,
		}
	}

	return response
}

func (h *LearningHandler) runtimeState() learningruntime.LearningRuntimeState {
	if h.runtime.IsFinished() {
		return learningruntime.LearningStateFinished
	}
	return learningruntime.LearningStateActive
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
