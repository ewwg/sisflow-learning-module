package notifications

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// HTTPHandler exposes the notification inbox for the current single-tenant
// runtime. Authentication/user selection is intentionally not generalized here.
type HTTPHandler struct{ Store *Store }

func (h *HTTPHandler) Handle(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.Store == nil {
		http.Error(w, "notification store is not configured", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path != "/api/v1/notifications" {
		const prefix = "/api/v1/notifications/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/"), "/")
		if len(parts) != 2 || parts[1] != "read" || r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "invalid notification id", http.StatusBadRequest)
			return
		}
		userID := notificationUserID(r)
		if err := h.Store.MarkRead(r.Context(), userID, id); err != nil {
			if errors.Is(err, ErrNotificationNotFound) {
				http.Error(w, "notification not found", http.StatusNotFound)
				return
			}
			http.Error(w, "mark notification read: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := parseNotificationInt(r, "limit", 50, 1, 200)
	offset := parseNotificationInt(r, "offset", 0, 0, 1000000)
	unreadOnly := r.URL.Query().Get("unread_only") == "true"
	items, err := h.Store.List(r.Context(), notificationUserID(r), limit, offset, unreadOnly)
	if err != nil {
		http.Error(w, "list notifications: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"notifications": items, "limit": limit, "offset": offset})
}

func notificationUserID(r *http.Request) string {
	if value := strings.TrimSpace(r.URL.Query().Get("user_id")); value != "" {
		return value
	}
	return "local-user"
}

func parseNotificationInt(r *http.Request, key string, fallback, min, max int) int {
	value := strings.TrimSpace(r.URL.Query().Get(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < min {
		return fallback
	}
	if parsed > max {
		return max
	}
	return parsed
}
