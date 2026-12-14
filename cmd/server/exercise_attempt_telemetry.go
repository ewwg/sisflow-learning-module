package main

import (
	"fmt"
	"sort"
	"strings"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

// buildExerciseAttemptCorrelations joins descriptive browser observations to
// authoritative runtime outcomes by clientAttemptID. It never derives or
// changes correctness from client telemetry.
func buildExerciseAttemptCorrelations(
	timeline []learningruntime.LearningReportEvent,
	componentEvents []learningruntime.LearningReportEvent,
) []map[string]any {
	type attempt struct {
		id              string
		firstSeen       int
		client          map[string]any
		server          map[string]any
		clientSubmitted bool
		serverSubmitted bool
	}
	byID := map[string]*attempt{}
	ordered := make([]*attempt, 0)
	get := func(id string, order int) *attempt {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil
		}
		if existing := byID[id]; existing != nil {
			return existing
		}
		created := &attempt{id: id, firstSeen: order, client: map[string]any{}, server: map[string]any{
			"event_types": []string{},
		}}
		byID[id] = created
		ordered = append(ordered, created)
		return created
	}

	clientFields := []string{
		"course_id", "unit_id", "exercise_id", "content_id", "screen_id",
		"task_id", "task_instance_id", "element_id", "exercise_type",
		"attempt_number", "interaction_count", "answer_changes", "retry_count",
		"first_response_time_ms", "attempt_duration_ms", "total_duration_ms",
		"submission_delay_after_first_interaction_ms", "focus_change_count",
		"selected_option_id", "selection_sequence", "component", "submitted_at", "behavior_version",
	}
	for index, event := range componentEvents {
		eventType := strings.ToLower(strings.TrimSpace(event.Type))
		if !strings.HasPrefix(eventType, "exercise_") && !strings.Contains(eventType, "photo_choice_") {
			continue
		}
		id := stringValue(event.Payload["client_attempt_id"])
		entry := get(id, index)
		if entry == nil {
			continue
		}
		entry.client["event_count"] = intValue(entry.client["event_count"]) + 1
		eventTypes, _ := entry.client["event_types"].([]string)
		entry.client["event_types"] = appendUnique(eventTypes, event.Type)
		for _, field := range clientFields {
			if value, ok := event.Payload[field]; ok && value != nil {
				entry.client[field] = value
			}
		}
		if event.Type == "exercise_response_submitted" || strings.Contains(eventType, "photo_choice_response_submitted") {
			entry.clientSubmitted = true
		}
	}

	for index, event := range timeline {
		switch event.Type {
		case "attempt_started", "answer_received", "answer_submitted", "attempt_completed":
		default:
			continue
		}
		id := stringValue(event.Payload["clientAttemptId"])
		entry := get(id, len(componentEvents)+index)
		if entry == nil {
			continue
		}
		server := entry.server
		server["unit_id"] = event.UnitID
		if value, ok := event.Payload["attemptId"]; ok && value != nil {
			server["attempt_id"] = value
		}
		if value, ok := event.Payload["exerciseId"]; ok && value != nil {
			server["exercise_id"] = value
		}
		if value, ok := event.Payload["elementId"]; ok && value != nil {
			server["element_id"] = value
		}
		if event.Type == "answer_submitted" || event.Type == "attempt_completed" {
			server["evaluated_at"] = event.At
			for _, field := range []string{"correct", "result", "partialCredit", "submittedAt"} {
				if value, ok := event.Payload[field]; ok && value != nil {
					server[field] = value
				}
			}
		}
		if event.Type == "answer_submitted" {
			entry.serverSubmitted = true
		}
		eventTypes, _ := server["event_types"].([]string)
		server["event_types"] = appendUnique(eventTypes, event.Type)
	}

	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].firstSeen < ordered[j].firstSeen })
	result := make([]map[string]any, 0, len(ordered))
	for _, entry := range ordered {
		status := "client_open"
		if entry.serverSubmitted && entry.clientSubmitted {
			status = "matched"
		} else if entry.serverSubmitted {
			status = "server_only"
		} else if entry.clientSubmitted {
			status = "client_only"
		} else if len(entry.server["event_types"].([]string)) > 0 {
			status = "server_only"
		}
		result = append(result, map[string]any{
			"client_attempt_id":          entry.id,
			"correlation_status":         status,
			"client_observations":        entry.client,
			"server_result":              entry.server,
			"client_submission_observed": entry.clientSubmitted,
			"server_submission_observed": entry.serverSubmitted,
		})
	}
	return result
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func intValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
