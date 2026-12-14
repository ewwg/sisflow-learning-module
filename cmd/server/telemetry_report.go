package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// loadTelemetryIntegrityReport adds delivery-integrity and exercise-tab
// visibility diagnostics to the ordinary course report. It is scoped to the
// same activity session and course as the learning report.
func loadTelemetryIntegrityReport(ctx context.Context, db *sql.DB, sessionID, courseID string) (map[string]any, error) {
	out := map[string]any{
		"accepted_events": 0, "invalid_events": 0, "conflicting_events": 0,
		"duplicate_events": 0, "by_reason": map[string]int{},
		"exercise_visibility": map[string]any{
			"transitions": 0, "completed_visible_intervals": 0,
			"completed_active_time_ms": int64(0), "visible_events": 0,
			"hidden_events": 0, "invalid_events": 0,
		},
	}
	if db == nil {
		return out, nil
	}
	var accepted int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.telemetry_events WHERE session_id=$1 AND payload->>'course_id'=$2`, sessionID, courseID).Scan(&accepted); err != nil {
		return nil, fmt.Errorf("count accepted telemetry: %w", err)
	}
	out["accepted_events"] = accepted

	rows, err := db.QueryContext(ctx, `SELECT status, reason, count(*) FROM public.telemetry_integrity_events WHERE session_id=$1 AND payload->>'course_id'=$2 GROUP BY status, reason`, sessionID, courseID)
	if err != nil {
		return nil, fmt.Errorf("read telemetry integrity counts: %w", err)
	}
	byReason := map[string]int{}
	for rows.Next() {
		var status, reason string
		var count int
		if err := rows.Scan(&status, &reason, &count); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan telemetry integrity count: %w", err)
		}
		switch status {
		case "invalid":
			out["invalid_events"] = out["invalid_events"].(int) + count
		case "conflict":
			out["conflicting_events"] = out["conflicting_events"].(int) + count
		case "duplicate":
			out["duplicate_events"] = out["duplicate_events"].(int) + count
		}
		byReason[reason] += count
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate telemetry integrity counts: %w", err)
	}
	rows.Close()
	out["by_reason"] = byReason

	var rejectedVisibility int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.telemetry_integrity_events WHERE session_id=$1 AND payload->>'course_id'=$2 AND event_type='exercise_tab_visibility_changed' AND status='invalid'`, sessionID, courseID).Scan(&rejectedVisibility); err != nil {
		return nil, fmt.Errorf("count rejected exercise visibility events: %w", err)
	}
	visibilityRows, err := db.QueryContext(ctx, `SELECT payload, created_at FROM public.telemetry_events WHERE session_id=$1 AND payload->>'course_id'=$2 AND event_type='exercise_tab_visibility_changed' ORDER BY created_at ASC`, sessionID, courseID)
	if err != nil {
		return nil, fmt.Errorf("read exercise visibility events: %w", err)
	}
	type visibilityEvent struct {
		task, state string
		at          time.Time
	}
	events := make([]visibilityEvent, 0)
	visibleCount, hiddenCount, invalidCount := 0, 0, rejectedVisibility
	for visibilityRows.Next() {
		var raw json.RawMessage
		var createdAt time.Time
		if err := visibilityRows.Scan(&raw, &createdAt); err != nil {
			visibilityRows.Close()
			return nil, fmt.Errorf("scan exercise visibility event: %w", err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			invalidCount++
			continue
		}
		task, _ := payload["task_instance_id"].(string)
		state := ""
		if visible, ok := payload["tab_visible"].(bool); ok {
			if visible {
				state = "visible"
			} else {
				state = "hidden"
			}
		}
		if state == "" || task == "" {
			invalidCount++
			continue
		}
		at := createdAt
		if value, ok := payload["occurred_at"].(string); ok && strings.TrimSpace(value) != "" {
			if parsed, parseErr := time.Parse(time.RFC3339Nano, value); parseErr == nil {
				at = parsed
			} else {
				invalidCount++
				continue
			}
		}
		if state == "visible" {
			visibleCount++
		} else {
			hiddenCount++
		}
		events = append(events, visibilityEvent{task: task, state: state, at: at})
	}
	if err := visibilityRows.Err(); err != nil {
		visibilityRows.Close()
		return nil, fmt.Errorf("iterate exercise visibility events: %w", err)
	}
	visibilityRows.Close()

	// A task can finish while the browser remains visible. In that case there
	// is no visible->hidden transition, but the visible interval is complete
	// because the learner submitted the exercise. Use the first terminal
	// submission event as the close point for such an open interval.
	terminalRows, err := db.QueryContext(ctx, `SELECT payload, created_at FROM public.telemetry_events WHERE session_id=$1 AND payload->>'course_id'=$2 AND event_type IN ('exercise_response_submitted', 'photo_choice_response_submitted') ORDER BY created_at ASC`, sessionID, courseID)
	if err != nil {
		return nil, fmt.Errorf("read exercise completion events: %w", err)
	}
	terminalAt := map[string]time.Time{}
	for terminalRows.Next() {
		var raw json.RawMessage
		var createdAt time.Time
		if err := terminalRows.Scan(&raw, &createdAt); err != nil {
			terminalRows.Close()
			return nil, fmt.Errorf("scan exercise completion event: %w", err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
			continue
		}
		task, _ := payload["task_instance_id"].(string)
		if strings.TrimSpace(task) == "" {
			continue
		}
		at := createdAt
		if value, ok := payload["occurred_at"].(string); ok && strings.TrimSpace(value) != "" {
			if parsed, parseErr := time.Parse(time.RFC3339Nano, value); parseErr == nil {
				at = parsed
			}
		}
		if previous, exists := terminalAt[task]; !exists || at.Before(previous) {
			terminalAt[task] = at
		}
	}
	if err := terminalRows.Err(); err != nil {
		terminalRows.Close()
		return nil, fmt.Errorf("iterate exercise completion events: %w", err)
	}
	terminalRows.Close()

	sort.SliceStable(events, func(i, j int) bool { return events[i].at.Before(events[j].at) })
	type statePoint struct {
		state string
		at    time.Time
	}
	last := map[string]statePoint{}
	transitions, intervals := 0, 0
	var activeMS int64
	for _, event := range events {
		previous, exists := last[event.task]
		if exists && previous.state != event.state {
			transitions++
			if previous.state == "visible" {
				endAt := event.at
				if terminal, ok := terminalAt[event.task]; ok && terminal.After(previous.at) && terminal.Before(endAt) {
					endAt = terminal
				}
				if endAt.After(previous.at) {
					intervals++
					activeMS += endAt.Sub(previous.at).Milliseconds()
				}
			}
		}
		last[event.task] = statePoint{state: event.state, at: event.at}
	}

	// Close intervals that remain visible through the final event because the
	// exercise was submitted while the document stayed visible.
	for task, previous := range last {
		if previous.state != "visible" {
			continue
		}
		terminal, ok := terminalAt[task]
		if !ok || !terminal.After(previous.at) {
			continue
		}
		intervals++
		activeMS += terminal.Sub(previous.at).Milliseconds()
	}
	out["exercise_visibility"] = map[string]any{
		"transitions": transitions, "completed_visible_intervals": intervals,
		"completed_active_time_ms": activeMS, "visible_events": visibleCount,
		"hidden_events": hiddenCount, "invalid_events": invalidCount,
	}
	return out, nil
}
