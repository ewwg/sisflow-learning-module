package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	maxTelemetryBatchBytes      = 1 << 20 // 1 MiB
	maxTelemetryBatchEvents     = 100
	maxTelemetryEventTypeLength = 128
)

type TelemetryHandler struct {
	DB         *sql.DB
	OnAccepted func(context.Context, []AcceptedTelemetryEvent)
}

type AcceptedTelemetryEvent struct {
	SessionID string
	EventType string
	Payload   json.RawMessage
}

type telemetryEvent struct {
	SessionID string          `json:"session_id"`
	TaskID    string          `json:"task_id"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
}

type telemetryBatch struct {
	Events []telemetryEvent `json:"events"`
}

func (h *TelemetryHandler) Handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if h == nil || h.DB == nil {
		http.Error(w, "telemetry database is not configured", http.StatusServiceUnavailable)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxTelemetryBatchBytes)
	defer r.Body.Close()

	decoder := json.NewDecoder(r.Body)
	var batch telemetryBatch
	if err := decoder.Decode(&batch); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			http.Error(w, "telemetry batch is too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	var extra interface{}
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		http.Error(w, "Invalid JSON: request must contain exactly one JSON value", http.StatusBadRequest)
		return
	}
	if len(batch.Events) > maxTelemetryBatchEvents {
		http.Error(w, fmt.Sprintf("telemetry batch exceeds maximum of %d events", maxTelemetryBatchEvents), http.StatusRequestEntityTooLarge)
		return
	}
	if len(batch.Events) == 0 {
		writeTelemetryResponse(w, telemetryBatchResponse{OK: true})
		return
	}

	type preparedEvent struct {
		index   int
		event   telemetryEvent
		payload map[string]any
		status  string
		reason  string
	}
	prepared := make([]preparedEvent, 0, len(batch.Events))

	for i, event := range batch.Events {
		event.SessionID = strings.TrimSpace(event.SessionID)
		event.EventType = strings.TrimSpace(event.EventType)
		if event.SessionID == "" || event.SessionID == "anonymous" {
			prepared = append(prepared, preparedEvent{index: i, event: event, status: "invalid", reason: "valid session_id is required"})
			continue
		}
		if event.EventType == "" {
			prepared = append(prepared, preparedEvent{index: i, event: event, status: "invalid", reason: "event_type is required"})
			continue
		}
		if len(event.EventType) > maxTelemetryEventTypeLength {
			prepared = append(prepared, preparedEvent{index: i, event: event, status: "invalid", reason: fmt.Sprintf("event_type exceeds maximum length of %d", maxTelemetryEventTypeLength)})
			continue
		}
		if len(event.Payload) == 0 {
			event.Payload = json.RawMessage(`{}`)
		}
		if !json.Valid(event.Payload) {
			prepared = append(prepared, preparedEvent{index: i, event: event, status: "invalid", reason: "payload must be valid JSON"})
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil || payload == nil {
			prepared = append(prepared, preparedEvent{index: i, event: event, status: "invalid", reason: "payload must be a JSON object"})
			continue
		}
		if reason := validateTelemetryPayload(event.EventType, payload); reason != "" {
			prepared = append(prepared, preparedEvent{index: i, event: event, status: "invalid", reason: reason})
			continue
		}
		prepared = append(prepared, preparedEvent{index: i, event: event, payload: payload, status: "pending"})
	}

	tx, err := h.DB.Begin()
	if err != nil {
		http.Error(w, "begin telemetry transaction: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			log.Printf("telemetry rollback error: %v", err)
		}
	}()

	insertStmt, err := tx.Prepare(`
		INSERT INTO public.telemetry_events (session_id, task_id, event_type, payload)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING
	`)
	if err != nil {
		http.Error(w, "prepare telemetry insert: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer insertStmt.Close()

	auditStmt, err := tx.Prepare(`
		INSERT INTO public.telemetry_integrity_events
		(session_id, event_type, event_id, runtime_event_id, status, reason, payload, fingerprint)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
		ON CONFLICT (fingerprint) DO NOTHING
	`)
	if err != nil {
		http.Error(w, "prepare telemetry integrity insert: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer auditStmt.Close()

	for i := range prepared {
		item := &prepared[i]
		if _, err := tx.Exec(`SAVEPOINT telemetry_event_sp`); err != nil {
			http.Error(w, fmt.Sprintf("create savepoint for telemetry event %d: %v", item.index, err), http.StatusInternalServerError)
			return
		}

		processErr := func() error {
			if item.status == "invalid" {
				return recordTelemetryIntegrity(tx, auditStmt, item.event, item.status, item.reason)
			}
			if item.status != "pending" {
				return nil
			}

			var sessionExists bool
			if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM public.sessions WHERE id = $1)`, item.event.SessionID).Scan(&sessionExists); err != nil {
				return fmt.Errorf("check session: %w", err)
			}
			if !sessionExists {
				item.status = "invalid"
				item.reason = "session does not exist"
				return recordTelemetryIntegrity(tx, auditStmt, item.event, item.status, item.reason)
			}

			taskID := sql.NullString{String: item.event.TaskID, Valid: strings.TrimSpace(item.event.TaskID) != ""}
			result, err := insertStmt.Exec(item.event.SessionID, taskID, item.event.EventType, item.event.Payload)
			if err != nil {
				return fmt.Errorf("insert telemetry event: %w", err)
			}
			rowsAffected, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("count inserted telemetry event: %w", err)
			}
			if rowsAffected == 1 {
				item.status = "accepted"
				return nil
			}

			status, reason, err := classifyTelemetryConflict(tx, item.event.SessionID, item.payload)
			if err != nil {
				return fmt.Errorf("classify telemetry conflict: %w", err)
			}
			item.status = status
			item.reason = reason
			if item.status == "conflict" || item.status == "duplicate" {
				if err := recordTelemetryIntegrity(tx, auditStmt, item.event, item.status, item.reason); err != nil {
					return fmt.Errorf("record telemetry %s: %w", item.status, err)
				}
			}
			return nil
		}()

		if processErr != nil {
			// Roll back only this event. The frontend keeps `failed` events queued
			// and retries them; already accepted events in this batch can commit.
			if _, err := tx.Exec(`ROLLBACK TO SAVEPOINT telemetry_event_sp`); err != nil {
				http.Error(w, fmt.Sprintf("rollback telemetry event %d savepoint: %v (original error: %v)", item.index, err, processErr), http.StatusInternalServerError)
				return
			}
			item.status = "failed"
			item.reason = processErr.Error()
		}
		if _, err := tx.Exec(`RELEASE SAVEPOINT telemetry_event_sp`); err != nil {
			http.Error(w, fmt.Sprintf("release telemetry event %d savepoint: %v", item.index, err), http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "commit telemetry transaction: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if h.OnAccepted != nil {
		accepted := make([]AcceptedTelemetryEvent, 0)
		for _, item := range prepared {
			if item.status == "accepted" {
				accepted = append(accepted, AcceptedTelemetryEvent{SessionID: item.event.SessionID, EventType: item.event.EventType, Payload: append(json.RawMessage(nil), item.event.Payload...)})
			}
		}
		if len(accepted) > 0 {
			h.OnAccepted(r.Context(), accepted)
		}
	}

	response := telemetryBatchResponse{OK: true, Results: make([]telemetryEventResult, 0, len(prepared))}
	for _, item := range prepared {
		response.Results = append(response.Results, telemetryEventResult{Index: item.index, Status: item.status, Reason: item.reason})
		switch item.status {
		case "accepted":
			response.Inserted++
		case "duplicate":
			response.Duplicates++
		case "conflict":
			response.Conflicts++
		case "invalid":
			response.Invalid++
		case "failed":
			response.Failed++
		}
	}
	writeTelemetryResponse(w, response)
}

func recordTelemetryIntegrity(tx *sql.Tx, stmt *sql.Stmt, event telemetryEvent, status, reason string) error {
	var payload map[string]any
	if len(event.Payload) > 0 && json.Unmarshal(event.Payload, &payload) != nil {
		payload = map[string]any{"raw": string(event.Payload)}
	}
	eventID, _ := payload["event_id"].(string)
	runtimeEventID, _ := payload["runtime_event_id"].(string)
	fingerprintParts := []string{event.SessionID, event.EventType, eventID, runtimeEventID, status, reason, string(mustJSON(payload))}
	// Every duplicate delivery is operationally meaningful. Include its receive
	// time so the audit table's unique fingerprint does not collapse retries.
	if status == "duplicate" {
		fingerprintParts = append(fingerprintParts, time.Now().UTC().Format(time.RFC3339Nano))
	}
	fingerprintInput := strings.Join(fingerprintParts, "|")
	sum := sha256.Sum256([]byte(fingerprintInput))
	_, err := stmt.Exec(event.SessionID, event.EventType, sql.NullString{String: eventID, Valid: eventID != ""}, sql.NullString{String: runtimeEventID, Valid: runtimeEventID != ""}, status, reason, mustJSON(payload), hex.EncodeToString(sum[:]))
	return err
}

func (h *TelemetryHandler) Integrity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h == nil || h.DB == nil {
		http.Error(w, "telemetry database is not configured", http.StatusServiceUnavailable)
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	where := ""
	args := []any{}
	if sessionID != "" {
		where = " WHERE session_id = $1"
		args = append(args, sessionID)
	}

	var accepted int
	if err := h.DB.QueryRow("SELECT count(*) FROM public.telemetry_events"+where, args...).Scan(&accepted); err != nil {
		http.Error(w, "count telemetry events: "+err.Error(), http.StatusInternalServerError)
		return
	}

	integrityWhere := ""
	integrityArgs := []any{}
	if sessionID != "" {
		integrityWhere = " WHERE session_id = $1"
		integrityArgs = append(integrityArgs, sessionID)
	}
	rows, err := h.DB.Query(`SELECT status, reason, count(*) FROM public.telemetry_integrity_events`+integrityWhere+` GROUP BY status, reason`, integrityArgs...)
	if err != nil {
		http.Error(w, "count telemetry integrity events: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	counts := map[string]int{"invalid": 0, "conflict": 0, "duplicate": 0}
	orphaned := 0
	for rows.Next() {
		var status, reason string
		var count int
		if err := rows.Scan(&status, &reason, &count); err != nil {
			http.Error(w, "scan telemetry integrity counts: "+err.Error(), http.StatusInternalServerError)
			return
		}
		counts[status] += count
		if reason == "session does not exist" {
			orphaned += count
		}
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "read telemetry integrity counts: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// A bounded recent sample gives operational delivery diagnostics without
	// loading the complete telemetry history into application memory.
	recentWhere := "WHERE created_at >= now() - interval '24 hours'"
	recentArgs := []any{}
	if sessionID != "" {
		recentWhere += " AND session_id = $1"
		recentArgs = append(recentArgs, sessionID)
	}
	recentRows, err := h.DB.Query(`SELECT event_type, payload, created_at FROM public.telemetry_events `+recentWhere+` ORDER BY created_at DESC LIMIT 10000`, recentArgs...)
	if err != nil {
		http.Error(w, "read recent telemetry events: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer recentRows.Close()

	eventTypes := map[string]int{}
	sources := map[string]int{}
	latencies := make([]float64, 0, 10000)
	visibilityEvents := make([]telemetryVisibilityEvent, 0)
	visibilityCounts := map[string]int{"visible": 0, "hidden": 0, "invalid": 0}
	missingOccurredAt, malformedOccurredAt, clockSkew := 0, 0, 0
	recentCount := 0
	for recentRows.Next() {
		var eventType string
		var raw json.RawMessage
		var createdAt time.Time
		if err := recentRows.Scan(&eventType, &raw, &createdAt); err != nil {
			http.Error(w, "scan recent telemetry event: "+err.Error(), http.StatusInternalServerError)
			return
		}
		recentCount++
		eventTypes[eventType]++
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
			payload = map[string]any{}
		}
		if eventType == "exercise_tab_visibility_changed" {
			state, ok := telemetryVisibilityState(payload)
			if !ok {
				visibilityCounts["invalid"]++
			} else {
				visibilityCounts[state]++
				if taskInstanceID, _ := payload["task_instance_id"].(string); strings.TrimSpace(taskInstanceID) != "" {
					if occurredRaw := strings.TrimSpace(fmt.Sprint(payload["occurred_at"])); occurredRaw != "" && occurredRaw != "<nil>" {
						if occurredAt, parseErr := time.Parse(time.RFC3339Nano, occurredRaw); parseErr == nil {
							visibilityEvents = append(visibilityEvents, telemetryVisibilityEvent{TaskInstanceID: taskInstanceID, State: state, At: occurredAt})
						}
					}
				}
			}
		}
		source := strings.TrimSpace(fmt.Sprint(payload["source"]))
		if source == "" || source == "<nil>" {
			if strings.TrimSpace(fmt.Sprint(payload["runtime_event_type"])) != "" && fmt.Sprint(payload["runtime_event_type"]) != "<nil>" {
				source = "learning_runtime"
			} else {
				source = "unspecified"
			}
		}
		sources[source]++

		occurredRaw := strings.TrimSpace(fmt.Sprint(payload["occurred_at"]))
		if occurredRaw == "" || occurredRaw == "<nil>" {
			missingOccurredAt++
			continue
		}
		occurredAt, parseErr := time.Parse(time.RFC3339Nano, occurredRaw)
		if parseErr != nil {
			malformedOccurredAt++
			continue
		}
		delta := float64(createdAt.Sub(occurredAt).Microseconds()) / 1000
		if delta < 0 {
			clockSkew++
			continue
		}
		latencies = append(latencies, delta)
	}
	if err := recentRows.Err(); err != nil {
		http.Error(w, "read recent telemetry events: "+err.Error(), http.StatusInternalServerError)
		return
	}

	indexRows, err := h.DB.Query(`
		SELECT indexdef FROM pg_indexes
		WHERE schemaname = 'public' AND tablename = 'telemetry_events'
	`)
	if err != nil {
		http.Error(w, "inspect telemetry indexes: "+err.Error(), http.StatusInternalServerError)
		return
	}
	definitions := make([]string, 0, 8)
	for indexRows.Next() {
		var definition string
		if err := indexRows.Scan(&definition); err != nil {
			indexRows.Close()
			http.Error(w, "scan telemetry index definition: "+err.Error(), http.StatusInternalServerError)
			return
		}
		definitions = append(definitions, definition)
	}
	if err := indexRows.Err(); err != nil {
		indexRows.Close()
		http.Error(w, "read telemetry index definitions: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := indexRows.Close(); err != nil {
		http.Error(w, "close telemetry index rows: "+err.Error(), http.StatusInternalServerError)
		return
	}
	indexes := inspectTelemetryIndexes(definitions)
	status := "healthy"
	if !indexes.EventIDUnique || !indexes.RuntimeEventIDUnique || counts["invalid"] > 0 || counts["conflict"] > 0 {
		status = "degraded"
	}

	latency := summarizeTelemetryLatency(latencies)
	visibilitySummary := summarizeTelemetryVisibility(visibilityEvents)
	visibilitySummary["visible_events"] = visibilityCounts["visible"]
	visibilitySummary["hidden_events"] = visibilityCounts["hidden"]
	visibilitySummary["invalid_events"] = visibilityCounts["invalid"]
	jsonOut(w, http.StatusOK, map[string]any{
		"session_id":            sessionID,
		"accepted_events":       accepted,
		"duplicate_events":      counts["duplicate"],
		"invalid_events":        counts["invalid"],
		"conflicting_events":    counts["conflict"],
		"integrity_audit_rows":  counts["duplicate"] + counts["invalid"] + counts["conflict"],
		"orphaned_events":       orphaned,
		"window":                "24h",
		"recent_events_sampled": recentCount,
		"events_by_type":        eventTypes,
		"events_by_source":      sources,
		"delivery_latency_ms":   latency,
		"missing_occurred_at":   missingOccurredAt,
		"malformed_occurred_at": malformedOccurredAt,
		"clock_skew_events":     clockSkew,
		"exercise_visibility":   visibilitySummary,
		"sample_limit":          10000,
		"deduplication": map[string]any{
			"event_id_unique_index":         indexes.EventIDUnique,
			"runtime_event_id_unique_index": indexes.RuntimeEventIDUnique,
		},
		"diagnostics": map[string]any{
			"status":                    status,
			"index_definitions_checked": len(definitions),
		},
	})
}

func summarizeTelemetryLatency(values []float64) map[string]any {
	if len(values) == 0 {
		return map[string]any{"sample_count": 0, "p50": nil, "p95": nil, "max": nil}
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	percentile := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(sorted)))) - 1
		if idx < 0 {
			idx = 0
		}
		return sorted[idx]
	}
	return map[string]any{
		"sample_count": len(sorted),
		"p50":          percentile(0.50),
		"p95":          percentile(0.95),
		"max":          sorted[len(sorted)-1],
	}
}

type telemetryIndexStatus struct {
	EventIDUnique        bool
	RuntimeEventIDUnique bool
}

func inspectTelemetryIndexes(definitions []string) telemetryIndexStatus {
	var status telemetryIndexStatus
	for _, definition := range definitions {
		normalized := strings.ToLower(strings.Join(strings.Fields(definition), " "))
		if !strings.Contains(normalized, "create unique index") || !strings.Contains(normalized, "session_id") {
			continue
		}
		if strings.Contains(normalized, "payload ->> 'event_id'") {
			status.EventIDUnique = true
		}
		if strings.Contains(normalized, "payload ->> 'runtime_event_id'") {
			status.RuntimeEventIDUnique = true
		}
	}
	return status
}

func validateTelemetryPayload(eventType string, payload map[string]any) string {
	if payload["event_id"] == nil && payload["runtime_event_id"] == nil {
		return "payload must contain event_id or runtime_event_id"
	}
	if eventType == "exercise_tab_visibility_changed" {
		if _, ok := telemetryVisibilityState(payload); !ok {
			return "exercise_tab_visibility_changed requires consistent tab_visible and document_visibility fields"
		}
		return ""
	}
	return validateTelemetryEventContract(eventType, payload)
}

type telemetryVisibilityEvent struct {
	TaskInstanceID string
	State          string
	At             time.Time
}

func telemetryVisibilityState(payload map[string]any) (string, bool) {
	visible, visibleOK := payload["tab_visible"].(bool)
	documentVisibility, documentOK := payload["document_visibility"].(string)
	if !visibleOK || !documentOK {
		return "", false
	}
	documentVisibility = strings.TrimSpace(documentVisibility)
	if documentVisibility != "visible" && documentVisibility != "hidden" {
		return "", false
	}
	if visible != (documentVisibility == "visible") {
		return "", false
	}
	return documentVisibility, true
}

// Active time is accumulated only for completed visible -> hidden intervals.
// Open intervals are deliberately excluded because the sampled window may end
// while a task is still active.
func summarizeTelemetryVisibility(events []telemetryVisibilityEvent) map[string]any {
	sort.Slice(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	type state struct {
		visibility string
		at         time.Time
	}
	last := make(map[string]state)
	var activeMilliseconds int64
	var completedIntervals int
	var transitions int
	for _, event := range events {
		previous, exists := last[event.TaskInstanceID]
		if exists && previous.visibility == event.State {
			continue
		}
		if exists {
			transitions++
			if previous.visibility == "visible" && event.State == "hidden" {
				duration := event.At.Sub(previous.at)
				if duration >= 0 {
					activeMilliseconds += duration.Milliseconds()
					completedIntervals++
				}
			}
		}
		last[event.TaskInstanceID] = state{visibility: event.State, at: event.At}
	}
	return map[string]any{
		"transitions":                 transitions,
		"completed_visible_intervals": completedIntervals,
		"completed_active_time_ms":    activeMilliseconds,
	}
}

func classifyTelemetryConflict(tx *sql.Tx, sessionID string, payload map[string]any) (string, string, error) {
	for _, key := range []string{"event_id", "runtime_event_id"} {
		id, _ := payload[key].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		var existing json.RawMessage
		err := tx.QueryRow(`SELECT payload FROM public.telemetry_events WHERE session_id=$1 AND payload->>$2=$3 LIMIT 1`, sessionID, key, id).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		var existingMap, incomingMap map[string]any
		if json.Unmarshal(existing, &existingMap) == nil && json.Unmarshal(mustJSON(payload), &incomingMap) == nil && mapsEqual(existingMap, incomingMap) {
			return "duplicate", "same event identity and payload", nil
		}
		return "conflict", fmt.Sprintf("%s already exists with different payload", key), nil
	}
	return "duplicate", "event was already accepted", nil
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
func mapsEqual(a, b map[string]any) bool {
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	return string(aj) == string(bj)
}

type telemetryEventResult struct {
	Index  int    `json:"index"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}
type telemetryBatchResponse struct {
	OK         bool                   `json:"ok"`
	Inserted   int                    `json:"inserted"`
	Duplicates int                    `json:"duplicates"`
	Conflicts  int                    `json:"conflicts"`
	Invalid    int                    `json:"invalid"`
	Failed     int                    `json:"failed"`
	Results    []telemetryEventResult `json:"results,omitempty"`
}

func writeTelemetryResponse(w http.ResponseWriter, response telemetryBatchResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}
