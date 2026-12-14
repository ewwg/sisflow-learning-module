package httpapi

import (
	"encoding/json"
	"net/http"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

type CourseTreeHandler struct {
	store *learningruntime.FileCourseStore
}

func NewCourseTreeHandler(store *learningruntime.FileCourseStore) *CourseTreeHandler {
	return &CourseTreeHandler{store: store}
}

type courseTreeUnit struct {
	ID         string                                   `json:"id"`
	Type       string                                   `json:"type"`
	Title      string                                   `json:"title"`
	ExerciseID string                                   `json:"exercise_id,omitempty"`
	Learning   *learningruntime.LearningEvidenceBinding `json:"learning,omitempty"`
}

type courseTreeResponse struct {
	CourseID string           `json:"courseId"`
	Title    string           `json:"title"`
	Units    []courseTreeUnit `json:"units"`
}

func (h *CourseTreeHandler) Handle(
	w http.ResponseWriter,
	r *http.Request,
	courseID string,
) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	cb, err := h.store.LoadCourseBundle(courseID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	units := make([]courseTreeUnit, 0, len(cb.Course.Units))

	for _, u := range cb.Course.Units {
		title := u.ID

		// 1. Сначала пробуем поле title самого юнита (новое)
		if u.Title != "" {
			title = truncate(u.Title, 60)
		} else if c, ok := cb.Contents[u.Content]; ok {
			// 2. Потом — из content
			title = extractTitle(c.Data, u.ID)
		}

		unit := courseTreeUnit{
			ID:    u.ID,
			Type:  u.Type,
			Title: title,
		}

		// Expose only explicit, authored Concept/Evidence bindings. Do not
		// infer learning metadata from legacy skill/topic/operation fields.
		if u.Exercise != nil {
			unit.ExerciseID = *u.Exercise
			if exercise, ok := cb.Exercises[*u.Exercise]; ok && exercise.Learning != nil {
				binding := *exercise.Learning
				unit.Learning = &binding
			}
		}

		units = append(units, unit)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(courseTreeResponse{
		CourseID: cb.Course.ID,
		Title:    cb.Course.Title,
		Units:    units,
	})
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// extractTitle поддерживает оба формата:
//
//	"title": "строка"
//	"title": { "text": "строка" }
func extractTitle(data map[string]any, fallback string) string {
	if data == nil {
		return fallback
	}
	if s, ok := data["title"].(string); ok && s != "" {
		return truncate(s, 60)
	}
	if m, ok := data["title"].(map[string]any); ok {
		if s, ok := m["text"].(string); ok && s != "" {
			return truncate(s, 60)
		}
	}
	if s, ok := data["prompt"].(string); ok && s != "" {
		return truncate(s, 60)
	}
	return fallback
}
