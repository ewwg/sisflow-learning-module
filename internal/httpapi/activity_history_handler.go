package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ActivityHistoryHandler exposes the existing activity-session and telemetry
// records as a read-only, chronological history. It does not create or mutate
// sessions and does not introduce a second event store.
type ActivityHistoryHandler struct{ DB *sql.DB }

type activityHistorySession struct {
	ID           string          `json:"id"`
	UserID       string          `json:"user_id"`
	Status       string          `json:"status"`
	Metadata     json.RawMessage `json:"metadata"`
	EventCount   int             `json:"event_count"`
	FirstEventAt *time.Time      `json:"first_event_at,omitempty"`
	LastEventAt  *time.Time      `json:"last_event_at,omitempty"`
}

type activityHistoryEvent struct {
	SessionID string          `json:"session_id"`
	TaskID    *string         `json:"task_id,omitempty"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

func (h *ActivityHistoryHandler) Handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h == nil || h.DB == nil {
		http.Error(w, "activity history database is not configured", http.StatusServiceUnavailable)
		return
	}

	limit := queryInt(r, "limit", 300, 1, 1000)
	sessionLimit := queryInt(r, "sessions_limit", 100, 1, 500)
	offset := queryInt(r, "offset", 0, 0, 1000000)
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	eventType := strings.TrimSpace(r.URL.Query().Get("event_type"))

	sessions, err := h.listSessions(r, sessionLimit)
	if err != nil {
		http.Error(w, "load activity sessions: "+err.Error(), http.StatusInternalServerError)
		return
	}

	events, err := h.listEvents(r, sessionID, eventType, limit, offset)
	if err != nil {
		http.Error(w, "load activity events: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"sessions": sessions,
		"events":   events,
		"limit":    limit,
		"offset":   offset,
		"has_more": len(events) == limit,
	})
}

func (h *ActivityHistoryHandler) listSessions(r *http.Request, limit int) ([]activityHistorySession, error) {
	rows, err := h.DB.QueryContext(r.Context(), `
		SELECT
			s.id::text,
			COALESCE(s.user_id, ''),
			COALESCE(s.status, ''),
			COALESCE(s.metadata, '{}'::jsonb),
			COUNT(te.session_id),
			MIN(te.created_at),
			MAX(te.created_at)
		FROM public.sessions s
		LEFT JOIN public.telemetry_events te ON te.session_id = s.id
		WHERE s.session_type = 'activity'
		GROUP BY s.id, s.user_id, s.status, s.metadata
		ORDER BY MAX(te.created_at) DESC NULLS LAST, s.id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]activityHistorySession, 0)
	for rows.Next() {
		var item activityHistorySession
		var firstAt, lastAt sql.NullTime
		if err := rows.Scan(&item.ID, &item.UserID, &item.Status, &item.Metadata, &item.EventCount, &firstAt, &lastAt); err != nil {
			return nil, err
		}
		if firstAt.Valid {
			value := firstAt.Time
			item.FirstEventAt = &value
		}
		if lastAt.Valid {
			value := lastAt.Time
			item.LastEventAt = &value
		}
		if len(item.Metadata) == 0 {
			item.Metadata = json.RawMessage(`{}`)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (h *ActivityHistoryHandler) listEvents(r *http.Request, sessionID, eventType string, limit, offset int) ([]activityHistoryEvent, error) {
	query := `
		SELECT te.session_id::text, te.task_id, te.event_type,
		       COALESCE(te.payload, '{}'::jsonb), te.created_at
		FROM public.telemetry_events te
		JOIN public.sessions s ON s.id = te.session_id
		WHERE s.session_type = 'activity'
	`
	args := make([]any, 0, 4)
	if sessionID != "" {
		args = append(args, sessionID)
		query += " AND te.session_id = $" + strconv.Itoa(len(args))
	}
	if eventType != "" {
		args = append(args, eventType)
		query += " AND te.event_type = $" + strconv.Itoa(len(args))
	}
	args = append(args, limit, offset)
	query += " ORDER BY te.created_at DESC LIMIT $" + strconv.Itoa(len(args)-1) + " OFFSET $" + strconv.Itoa(len(args))

	rows, err := h.DB.QueryContext(r.Context(), query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]activityHistoryEvent, 0)
	for rows.Next() {
		var item activityHistoryEvent
		var taskID sql.NullString
		if err := rows.Scan(&item.SessionID, &taskID, &item.EventType, &item.Payload, &item.CreatedAt); err != nil {
			return nil, err
		}
		if taskID.Valid {
			value := taskID.String
			item.TaskID = &value
		}
		if len(item.Payload) == 0 {
			item.Payload = json.RawMessage(`{}`)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func queryInt(r *http.Request, key string, fallback, min, max int) int {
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
