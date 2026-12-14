// Package analysis derives descriptive metrics from PhotoSingleChoice telemetry.
// Derived metrics are observational and must not be treated as skill evidence by themselves.
package analysis

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
)

type Event struct {
	Type    string
	Payload json.RawMessage
}

type AttemptMetrics struct {
	ClientAttemptID       string         `json:"client_attempt_id,omitempty"`
	TaskID                string         `json:"task_id,omitempty"`
	FirstResponseTimeMS   *int64         `json:"first_response_time_ms,omitempty"`
	DecisionTimeMS        *int64         `json:"decision_time_ms,omitempty"`
	AttemptDurationMS     *int64         `json:"attempt_duration_ms,omitempty"`
	AnswerChanges         int            `json:"answer_changes"`
	SelectionCount        int            `json:"selection_count"`
	SelectionSequence     []string       `json:"selection_sequence,omitempty"`
	FocusChangeCount      int            `json:"focus_change_count"`
	HintUsageCount        int            `json:"hint_usage_count"`
	HasSubmission         bool           `json:"has_submission"`
	SelectedOptionID      string         `json:"selected_option_id,omitempty"`
	AttemptNumber         *int           `json:"attempt_number,omitempty"`
	RetryCount            *int           `json:"retry_count,omitempty"`
	TotalDurationMS       *int64         `json:"total_duration_ms,omitempty"`
	SubmittedAt           string         `json:"submitted_at,omitempty"`
	BehaviorVersion       *string        `json:"behavior_version,omitempty"`
	EffectiveBehavior     map[string]any `json:"effective_behavior,omitempty"`
	AnswerChangesSeen     bool           `json:"answer_changes_observed"`
	FocusChangesSeen      bool           `json:"focus_changes_observed"`
	SelectionSequenceSeen bool           `json:"selection_sequence_observed"`
}

type payload struct {
	ClientAttemptID     string         `json:"client_attempt_id"`
	ClientAttemptIDAlt  string         `json:"clientAttemptId"`
	TaskID              string         `json:"task_id"`
	FirstResponseTimeMS *float64       `json:"first_response_time_ms"`
	AttemptDurationMS   *float64       `json:"attempt_duration_ms"`
	SubmissionDelayMS   *float64       `json:"submission_delay_after_first_interaction_ms"`
	AnswerChanges       *int           `json:"answer_changes"`
	SelectionSequence   []string       `json:"selection_sequence"`
	FocusChangeCount    *int           `json:"focus_change_count"`
	SelectedOptionID    string         `json:"selected_option_id"`
	AttemptNumber       *int           `json:"attempt_number"`
	RetryCount          *int           `json:"retry_count"`
	TotalDurationMS     *float64       `json:"total_duration_ms"`
	SubmittedAt         string         `json:"submitted_at"`
	BehaviorVersion     *string        `json:"behavior_version"`
	EffectiveBehavior   map[string]any `json:"effective_behavior"`
}

// roundedMillis converts browser timing values to the integer-millisecond report contract.
// Browsers commonly emit fractional performance.now() deltas; rejecting those JSON
// numbers would discard the entire event (including its attempt ID and selected answer).
func roundedMillis(value *float64) *int64 {
	if value == nil {
		return nil
	}
	result := int64(math.Round(*value))
	return &result
}

// AnalyzePhotoChoice derives one attempt's descriptive metrics. Events can arrive
// out of order; aggregation uses the latest explicit values and never invents missing timings.
func AnalyzePhotoChoice(events []Event) AttemptMetrics {
	m := AttemptMetrics{}
	var sequence []string
	for _, event := range events {
		var p payload
		if json.Unmarshal(event.Payload, &p) != nil {
			continue
		}
		if p.ClientAttemptID == "" {
			p.ClientAttemptID = p.ClientAttemptIDAlt
		}
		if p.ClientAttemptID != "" {
			m.ClientAttemptID = p.ClientAttemptID
		}
		if p.TaskID != "" {
			m.TaskID = p.TaskID
		}
		eventType := strings.ToLower(strings.TrimSpace(event.Type))
		switch {
		case eventType == "photo_choice_first_interaction":
			if p.FirstResponseTimeMS != nil {
				m.FirstResponseTimeMS = roundedMillis(p.FirstResponseTimeMS)
			}
		case eventType == "photo_choice_answer_changed":
			m.AnswerChanges++
			m.AnswerChangesSeen = true
		case eventType == "photo_choice_response_submitted" || strings.HasSuffix(eventType, ".photo_choice_response_submitted"):
			m.HasSubmission = true
			m.SelectedOptionID = p.SelectedOptionID
			if p.AttemptDurationMS != nil {
				m.AttemptDurationMS = roundedMillis(p.AttemptDurationMS)
			}
			if p.SubmissionDelayMS != nil {
				m.DecisionTimeMS = roundedMillis(p.SubmissionDelayMS)
			}
			if p.AnswerChanges != nil {
				m.AnswerChanges = *p.AnswerChanges
				m.AnswerChangesSeen = true
			}
			if p.SelectionSequence != nil {
				sequence = append([]string(nil), p.SelectionSequence...)
				m.SelectionSequenceSeen = true
			}
			if p.FocusChangeCount != nil {
				m.FocusChangeCount = *p.FocusChangeCount
				m.FocusChangesSeen = true
			}
			if p.AttemptNumber != nil {
				m.AttemptNumber = p.AttemptNumber
			}
			if p.RetryCount != nil {
				m.RetryCount = p.RetryCount
			}
			if p.TotalDurationMS != nil {
				m.TotalDurationMS = roundedMillis(p.TotalDurationMS)
			}
			if p.SubmittedAt != "" {
				m.SubmittedAt = p.SubmittedAt
			}
			if p.BehaviorVersion != nil {
				m.BehaviorVersion = p.BehaviorVersion
			}
		case eventType == "photo_choice_focus_changed":
			if p.FocusChangeCount != nil {
				m.FocusChangeCount = *p.FocusChangeCount
				m.FocusChangesSeen = true
			}
		case eventType == "photo_choice_behavior_applied":
			if p.EffectiveBehavior != nil {
				m.EffectiveBehavior = p.EffectiveBehavior
			}
			if p.BehaviorVersion != nil {
				m.BehaviorVersion = p.BehaviorVersion
			}
		case eventType == "hint_used" || eventType == "learning_hint_used" || eventType == "learning_hint_requested":
			m.HintUsageCount++
		}
	}
	m.SelectionSequence = sequence
	m.SelectionCount = len(sequence)
	if m.HasSubmission && m.SelectionCount == 0 && m.SelectedOptionID != "" {
		// Some clients emit only the final selected option. Preserve the
		// fact that a choice was made without fabricating a change sequence.
		m.SelectionCount = 1
	}
	return m
}

// GroupPhotoChoiceEvents groups a mixed event stream by client attempt ID.
func GroupPhotoChoiceEvents(events []Event) map[string][]Event {
	groups := make(map[string][]Event)
	for _, event := range events {
		var p payload
		if json.Unmarshal(event.Payload, &p) != nil {
			continue
		}
		if p.ClientAttemptID == "" {
			p.ClientAttemptID = p.ClientAttemptIDAlt
		}
		p.ClientAttemptID = strings.TrimSpace(p.ClientAttemptID)
		if p.ClientAttemptID == "" {
			continue
		}
		groups[p.ClientAttemptID] = append(groups[p.ClientAttemptID], event)
	}
	return groups
}

// SortedAttemptIDs provides stable iteration for reports and tests.
func SortedAttemptIDs(groups map[string][]Event) []string {
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
