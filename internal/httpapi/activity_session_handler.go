package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
)

type ActivitySessionHandler struct{ DB *sql.DB }

type activitySessionRequest struct {
	SessionID string `json:"session_id"`
	UserID    string `json:"user_id"`
}

func (h *ActivitySessionHandler) Handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h == nil || h.DB == nil {
		http.Error(w, "activity session database is not configured", http.StatusServiceUnavailable)
		return
	}
	var req activitySessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	req.SessionID = strings.TrimSpace(req.SessionID)
	if req.SessionID == "" || req.SessionID == "anonymous" {
		http.Error(w, "valid session_id is required", http.StatusBadRequest)
		return
	}
	req.UserID = strings.TrimSpace(req.UserID)
	if req.UserID == "" {
		req.UserID = "local-user"
	}

	// Idempotent: retries and React StrictMode cannot create duplicate rows
	// for the same tab activity session.
	_, err := h.DB.Exec(`
        INSERT INTO public.sessions (id, session_type, user_id, status, metadata)
        VALUES ($1, 'activity', $2, 'in_progress', '{}'::jsonb)
        ON CONFLICT (id) DO NOTHING
    `, req.SessionID, req.UserID)
	if err != nil {
		http.Error(w, "create activity session: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "session_id": req.SessionID})
}
