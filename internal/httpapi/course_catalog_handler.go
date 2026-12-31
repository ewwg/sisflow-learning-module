package httpapi

import (
	"encoding/json"
	"log"
	"net/http"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

type CourseCatalogHandler struct {
	index                   *learningruntime.CourseIndex
	store                   *learningruntime.FileCourseStore
	UserOperationAuthorizer LearningResourceAuthorizer
}

func NewCourseCatalogHandler(
	index *learningruntime.CourseIndex,
	store *learningruntime.FileCourseStore,
) *CourseCatalogHandler {
	return &CourseCatalogHandler{index: index, store: store}
}

type courseSummary struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
	Units       int    `json:"units"`
}

type courseCatalogResponse struct {
	Courses []courseSummary `json:"courses"`
}

func (h *CourseCatalogHandler) ServeHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	active := h.index.ActiveCourses()
	courses := make([]courseSummary, 0, len(active))

	for id := range active {
		cb, err := h.store.LoadCourseBundle(id)
		if err != nil {
			log.Printf(
				"[catalog] skip course %q: %v", id, err,
			)
			continue
		}

		if h.UserOperationAuthorizer == nil {
			http.Error(w, "learning resource AuthorizationService is unavailable", http.StatusServiceUnavailable)
			return
		}
		decision, authErr := h.UserOperationAuthorizer.AuthorizeUserOperation(r.Context(), "course.read", "course", cb.Course.ID)
		if authErr != nil {
			http.Error(w, "learning resource authorization could not be evaluated", http.StatusServiceUnavailable)
			return
		}
		if decision.Outcome != "allowed" {
			continue
		}
		courses = append(courses, courseSummary{
			ID:          cb.Course.ID,
			Title:       cb.Course.Title,
			Description: cb.Course.Description,
			Version:     cb.Course.Version,
			Units:       len(cb.Course.Units),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(courseCatalogResponse{
		Courses: courses,
	})
}
