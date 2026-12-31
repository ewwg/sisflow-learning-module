package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sisflow/learning-module/internal/photorepo"
)

type PhotosDumpHandler struct {
	Repo                    *photorepo.Repo
	UserOperationAuthorizer LearningResourceAuthorizer
}

func (h *PhotosDumpHandler) Handle(w http.ResponseWriter, r *http.Request) {
	photos, err := h.Repo.GetAllForClient()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if h.UserOperationAuthorizer == nil {
		http.Error(w, "learning resource AuthorizationService is unavailable", http.StatusServiceUnavailable)
		return
	}
	filtered := make([]photorepo.ClientPhoto, 0, len(photos))
	for _, photo := range photos {
		assetID := strings.Trim(strings.TrimPrefix(photo.Src, "/media/"), "/")
		if assetID == "" {
			continue
		}
		decision, authErr := h.UserOperationAuthorizer.AuthorizeUserOperation(r.Context(), "material.read", "material", assetID)
		if authErr != nil {
			http.Error(w, "learning resource authorization could not be evaluated", http.StatusServiceUnavailable)
			return
		}
		if decision.Outcome == "allowed" {
			filtered = append(filtered, photo)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"photos": filtered})
}
