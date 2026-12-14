package main

import (
	"sort"
	"strings"
	"time"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

// buildTaskLifecycleTelemetry follows one adaptive task from request through
// rendering and evaluation. Browser events describe delivery; runtime events
// remain the authority for evaluated results.
func buildTaskLifecycleTelemetry(events []learningruntime.LearningReportEvent, correlations []map[string]any) []map[string]any {
	type lifecycle struct {
		key                                                                                                string
		first                                                                                              int
		request, created, rendered, tabVisibilityObserved, tabVisible, started, clientSubmitted, evaluated bool
		courseID, unitID, taskEventID, taskInstanceID, exerciseID, taskID                                  string
		clientAttemptIDs                                                                                   []string
		result                                                                                             any
		correct                                                                                            any
		failureReason                                                                                      string
		requestedAt, createdAt, renderedAt, tabVisibleAt, startedAt, submittedAt, evaluatedAt              time.Time
	}
	byKey := map[string]*lifecycle{}
	aliases := map[string]string{}
	ordered := []*lifecycle{}
	get := func(key string, index int) *lifecycle {
		key = strings.TrimSpace(key)
		if canonical := aliases[key]; canonical != "" {
			key = canonical
		}
		if key == "" {
			return nil
		}
		if item := byKey[key]; item != nil {
			return item
		}
		item := &lifecycle{key: key, first: index}
		byKey[key] = item
		ordered = append(ordered, item)
		return item
	}
	for i, event := range events {
		p := event.Payload
		switch event.Type {
		case "adaptive_task_requested", "adaptive_task_created", "adaptive_task_failed", "adaptive_task_not_created", "adaptive_task_variant_selection_required":
			key := stringValue(p["requested_task_instance_id"])
			if key == "" {
				key = stringValue(p["task_instance_id"])
			}
			if key == "" {
				key = stringValue(p["task_event_id"])
			}
			item := get(key, i)
			if item == nil {
				continue
			}
			item.courseID = stringValue(p["course_id"])
			item.unitID = stringValue(p["unit_id"])
			if v := stringValue(p["task_event_id"]); v != "" {
				item.taskEventID = v
			}
			if v := stringValue(p["task_instance_id"]); v != "" {
				item.taskInstanceID = v
				aliases[v] = item.key
			}
			if v := stringValue(p["exercise_id"]); v != "" {
				item.exerciseID = v
			}
			if v := stringValue(p["task_id"]); v != "" {
				item.taskID = v
			}
			switch event.Type {
			case "adaptive_task_requested":
				item.request = true
				if item.requestedAt.IsZero() {
					item.requestedAt = event.At
				}
			case "adaptive_task_created":
				item.created = true
				if item.createdAt.IsZero() {
					item.createdAt = event.At
				}
			case "adaptive_task_failed", "adaptive_task_not_created":
				item.failureReason = event.Type
			case "adaptive_task_variant_selection_required":
				item.failureReason = event.Type
			}
		case "exercise_rendered", "exercise_tab_visibility_changed", "exercise_attempt_started", "exercise_response_submitted", "photo_choice_response_submitted":
			key := stringValue(p["task_instance_id"])
			item := get(key, i)
			if item == nil {
				continue
			}
			if item.courseID == "" {
				item.courseID = stringValue(p["course_id"])
			}
			if item.unitID == "" {
				item.unitID = stringValue(p["unit_id"])
			}
			if item.taskInstanceID == "" {
				item.taskInstanceID = key
			}
			if item.exerciseID == "" {
				item.exerciseID = stringValue(p["exercise_id"])
			}
			if item.taskID == "" {
				item.taskID = stringValue(p["task_id"])
			}
			switch event.Type {
			case "exercise_rendered":
				item.rendered = true
				if item.renderedAt.IsZero() {
					item.renderedAt = event.At
				}
			case "exercise_tab_visibility_changed":
				item.tabVisibilityObserved = true
				if visible, ok := p["tab_visible"].(bool); ok && visible {
					item.tabVisible = true
					if item.tabVisibleAt.IsZero() {
						item.tabVisibleAt = event.At
					}
				}
			case "exercise_attempt_started":
				item.started = true
				if item.startedAt.IsZero() {
					item.startedAt = event.At
				}
			case "exercise_response_submitted", "photo_choice_response_submitted":
				item.clientSubmitted = true
				if item.submittedAt.IsZero() {
					item.submittedAt = event.At
				}
			}
		}
	}
	for _, correlation := range correlations {
		client, _ := correlation["client_observations"].(map[string]any)
		server, _ := correlation["server_result"].(map[string]any)
		key := stringValue(client["task_instance_id"])
		item := get(key, len(events)+len(ordered))
		if item == nil {
			continue
		}
		if id := stringValue(correlation["client_attempt_id"]); id != "" {
			item.clientAttemptIDs = append(item.clientAttemptIDs, id)
		}
		if correlation["client_submission_observed"] == true {
			item.clientSubmitted = true
		}
		if correlation["server_submission_observed"] == true {
			item.evaluated = true
			item.result = server["result"]
			item.correct = server["correct"]
			if evaluatedAt, ok := server["evaluated_at"].(time.Time); ok {
				item.evaluatedAt = evaluatedAt
			}
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].first < ordered[j].first })
	out := make([]map[string]any, 0, len(ordered))
	for _, item := range ordered {
		stage := "requested"
		switch {
		case item.evaluated:
			stage = "evaluated"
		case item.clientSubmitted:
			stage = "submitted_waiting_evaluation"
		case item.started:
			stage = "started"
		case item.tabVisible:
			stage = "tab_foreground_no_interaction"
		case item.rendered && item.tabVisibilityObserved:
			stage = "rendered_tab_not_foreground"
		case item.rendered:
			stage = "rendered_visibility_unobserved"
		case item.created:
			stage = "created_not_rendered"
		case item.failureReason != "":
			stage = item.failureReason
		}
		diagnosis := "evaluated"
		switch {
		case item.evaluated:
			diagnosis = "evaluated"
		case item.clientSubmitted:
			diagnosis = "submitted_waiting_evaluation"
		case item.started:
			diagnosis = "attempt_started_no_submission"
		case item.tabVisible:
			diagnosis = "tab_foreground_no_interaction"
		case item.rendered && item.tabVisibilityObserved:
			diagnosis = "rendered_tab_not_foreground"
		case item.rendered:
			diagnosis = "rendered_visibility_unobserved"
		case item.created:
			diagnosis = "created_not_rendered"
		case item.failureReason != "":
			diagnosis = item.failureReason
		case item.request:
			diagnosis = "requested_not_created"
		default:
			diagnosis = "unclassified"
		}
		adaptiveGenerationObserved := item.request || item.created || item.failureReason != ""
		adaptiveGenerationStatus := "not_observed"
		switch {
		case item.request && item.created:
			adaptiveGenerationStatus = "created"
		case item.request:
			adaptiveGenerationStatus = "requested_not_created"
		case item.created:
			adaptiveGenerationStatus = "created_without_request"
		case item.failureReason != "":
			adaptiveGenerationStatus = item.failureReason
		}

		ms := func(from, to time.Time) any {
			if from.IsZero() || to.IsZero() || to.Before(from) {
				return nil
			}
			return to.Sub(from).Milliseconds()
		}
		out = append(out, map[string]any{
			"task_key": item.key, "task_event_id": item.taskEventID, "task_instance_id": item.taskInstanceID,
			"course_id": item.courseID, "unit_id": item.unitID, "exercise_id": item.exerciseID, "task_id": item.taskID,
			"stage": stage, "diagnosis": diagnosis,
			"requested": item.request, "created": item.created,
			"adaptive_generation_observed": adaptiveGenerationObserved,
			"adaptive_generation_status":   adaptiveGenerationStatus,
			"rendered":                     item.rendered,
			"tab_visibility_observed":      item.tabVisibilityObserved, "tab_visible": item.tabVisible, "attempt_started": item.started, "client_submitted": item.clientSubmitted,
			"server_evaluated": item.evaluated, "result": item.result, "correct": item.correct,
			"client_attempt_ids": item.clientAttemptIDs, "failure_reason": item.failureReason,
			"requested_at": optionalTime(item.requestedAt), "created_at": optionalTime(item.createdAt),
			"rendered_at": optionalTime(item.renderedAt), "tab_visible_at": optionalTime(item.tabVisibleAt), "attempt_started_at": optionalTime(item.startedAt),
			"submitted_at": optionalTime(item.submittedAt), "evaluated_at": optionalTime(item.evaluatedAt),
			"request_to_create_ms":        ms(item.requestedAt, item.createdAt),
			"create_to_render_ms":         ms(item.createdAt, item.renderedAt),
			"render_to_tab_foreground_ms": ms(item.renderedAt, item.tabVisibleAt),
			"render_to_submit_ms":         ms(item.renderedAt, item.submittedAt),
			"submit_to_evaluate_ms":       ms(item.submittedAt, item.evaluatedAt),
		})
	}
	return out
}

func optionalTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}
