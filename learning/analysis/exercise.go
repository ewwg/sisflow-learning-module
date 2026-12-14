package analysis

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// ExerciseTelemetryMetrics summarizes generic exercise interaction telemetry.
// It is descriptive only: correctness is deliberately not inferred from browser events.
func ExerciseTelemetryMetrics(events []Event) map[string]any {
	type attempt struct {
		payload   map[string]json.RawMessage
		submitted bool
		events    int
	}
	groups := map[string]*attempt{}
	unattributed, hintEvents := 0, 0
	for _, event := range events {
		typ := strings.ToLower(strings.TrimSpace(event.Type))
		if !strings.HasPrefix(typ, "exercise_") && typ != "learning_hint_requested" && typ != "learning_hint_used" {
			continue
		}
		var p map[string]json.RawMessage
		if json.Unmarshal(event.Payload, &p) != nil {
			continue
		}
		var id string
		_ = json.Unmarshal(p["client_attempt_id"], &id)
		if id == "" {
			_ = json.Unmarshal(p["clientAttemptId"], &id)
		}
		if typ == "learning_hint_requested" || typ == "learning_hint_used" {
			hintEvents++
		}
		if strings.HasPrefix(typ, "exercise_") && id == "" {
			unattributed++
			continue
		}
		if id == "" {
			continue
		}
		g := groups[id]
		if g == nil {
			g = &attempt{payload: map[string]json.RawMessage{}}
			groups[id] = g
		}
		g.events++
		for k, v := range p {
			if len(v) > 0 && string(v) != "null" {
				g.payload[k] = v
			}
		}
		if typ == "exercise_response_submitted" {
			g.submitted = true
		}
	}
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var firstTotal, durationTotal, totalDurationTotal, interactionsTotal, changesTotal, focusTotal float64
	var firstN, durationN, totalDurationN, interactionsN, changesN, focusN, submitted int
	for _, id := range ids {
		g := groups[id]
		if g.submitted {
			submitted++
		}
		firstTotal, firstN = addObserved(g.payload["first_response_time_ms"], firstTotal, firstN)
		durationTotal, durationN = addObserved(g.payload["attempt_duration_ms"], durationTotal, durationN)
		totalDurationTotal, totalDurationN = addObserved(g.payload["total_duration_ms"], totalDurationTotal, totalDurationN)
		interactionsTotal, interactionsN = addObserved(g.payload["interaction_count"], interactionsTotal, interactionsN)
		changesTotal, changesN = addObserved(g.payload["answer_changes"], changesTotal, changesN)
		focusTotal, focusN = addObserved(g.payload["focus_change_count"], focusTotal, focusN)
	}
	return map[string]any{
		"attempts_observed": len(groups), "submissions_observed": submitted,
		"open_attempts": len(groups) - submitted, "unattributed_events": unattributed,
		"hint_events": hintEvents, "event_count": countExerciseEvents(events),
		"first_response_time_ms": average(firstTotal, firstN), "first_response_time_observed": firstN,
		"attempt_duration_ms": average(durationTotal, durationN), "attempt_duration_observed": durationN,
		"total_duration_ms": average(totalDurationTotal, totalDurationN), "total_duration_observed": totalDurationN,
		"interaction_count": average(interactionsTotal, interactionsN), "interaction_count_observed": interactionsN,
		"answer_changes": average(changesTotal, changesN), "answer_changes_observed": changesN,
		"focus_change_count": average(focusTotal, focusN), "focus_change_observed": focusN,
	}
}

func addObserved(raw json.RawMessage, total float64, count int) (float64, int) {
	if len(raw) == 0 || string(raw) == "null" {
		return total, count
	}
	var value float64
	if json.Unmarshal(raw, &value) != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return total, count
	}
	return total + value, count + 1
}

func average(total float64, count int) any {
	if count == 0 {
		return nil
	}
	return math.Round(total/float64(count)*100) / 100
}

func countExerciseEvents(events []Event) int {
	count := 0
	for _, event := range events {
		t := strings.ToLower(strings.TrimSpace(event.Type))
		if strings.HasPrefix(t, "exercise_") || t == "learning_hint_requested" || t == "learning_hint_used" {
			count++
		}
	}
	return count
}
