package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/sisflow/learning-module/internal/photorepo"
)

type PhotosDumpHandler struct {
	Repo *photorepo.Repo
}

func (h *PhotosDumpHandler) Handle(w http.ResponseWriter, r *http.Request) {
	photos, err := h.Repo.GetAllForClient()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"photos": photos})
}