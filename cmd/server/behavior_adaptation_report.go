package main

import (
	"sort"
	"strings"
	"time"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

// buildBehaviorAdaptations joins backend-authored behavior changes with the
// browser's observation that the resulting version was actually applied.
// Browser events are evidence only: they never create or authorize a policy
// decision, change scoring, or relax server-side limits.
func buildBehaviorAdaptations(
	timeline []learningruntime.LearningReportEvent,
	componentEvents []learningruntime.LearningReportEvent,
) []map[string]any {
	type clientApplication struct {
		unitID    string
		at        time.Time
		eventType string
		payload   map[string]any
	}
	applications := map[string][]clientApplication{}
	for _, event := range componentEvents {
		if event.Type != "photo_choice_behavior_applied" && event.Type != "exercise_behavior_applied" {
			continue
		}
		version := stringValue(event.Payload["behavior_version"])
		if version == "" {
			if effective, ok := event.Payload["effective_behavior"].(map[string]any); ok {
				version = stringValue(effective["behavior_version"])
			}
		}
		if version == "" {
			continue
		}
		unitID := stringValue(event.Payload["unit_id"])
		applications[unitID+"|"+version] = append(applications[unitID+"|"+version], clientApplication{
			unitID: unitID, at: event.At, eventType: event.Type, payload: event.Payload,
		})
	}

	result := make([]map[string]any, 0)
	matched := map[string]bool{}
	for _, event := range timeline {
		switch event.Type {
		case "behavior_updated":
			version := stringValue(event.Payload["behaviorVersion"])
			previous := stringValue(event.Payload["previousVersion"])
			key := event.UnitID + "|" + version
			entry := map[string]any{
				"unit_id":                   event.UnitID,
				"backend_decision_at":       event.At,
				"source":                    event.Payload["source"],
				"reason":                    event.Payload["reason"],
				"previous_behavior_version": previous,
				"behavior_version":          version,
				"patch":                     event.Payload["patch"],
				"effective_behavior":        event.Payload["effectiveBehavior"],
				"authority":                 "backend",
				"status":                    "backend_update_unobserved",
			}
			if clients := applications[key]; len(clients) > 0 {
				for _, client := range clients {
					// A baseline observation recorded before the backend decision
					// cannot confirm a later update, even if a version hash is reused.
					if client.at.Before(event.At) {
						continue
					}
					entry["client_application_at"] = client.at
					entry["client_effective_behavior"] = client.payload["effective_behavior"]
					entry["client_event_type"] = client.eventType
					entry["status"] = "applied_confirmed"
					matched[key] = true
					break
				}
			}
			result = append(result, entry)
		case "behavior_update_rejected":
			result = append(result, map[string]any{
				"unit_id":             event.UnitID,
				"backend_decision_at": event.At,
				"source":              event.Payload["source"],
				"error":               event.Payload["error"],
				"authority":           "backend",
				"status":              "backend_rejected",
			})
		}
	}

	// Keep unmatched browser observations visible, but explicitly mark them as
	// observations without a corresponding backend decision (usually baseline).
	for key, clients := range applications {
		if matched[key] {
			continue
		}
		for _, client := range clients {
			parts := strings.SplitN(key, "|", 2)
			version := ""
			if len(parts) == 2 {
				version = parts[1]
			}
			result = append(result, map[string]any{
				"unit_id":                   client.unitID,
				"client_application_at":     client.at,
				"behavior_version":          version,
				"client_effective_behavior": client.payload["effective_behavior"],
				"client_event_type":         client.eventType,
				"authority":                 "client_observation_only",
				"status":                    "client_observation_only",
			})
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		left := result[i]["backend_decision_at"]
		if left == nil {
			left = result[i]["client_application_at"]
		}
		right := result[j]["backend_decision_at"]
		if right == nil {
			right = result[j]["client_application_at"]
		}
		return strings.Compare(stringValue(left), stringValue(right)) < 0
	})
	return result
}
