package httpapi

import (
	"fmt"
	"strings"
)

type telemetryEventContract struct {
	required []string
}

// telemetryEventContracts is the server-side allowlist for events emitted by
// the current frontend, including shared exercise hooks and legacy adapters.
// An empty required list is intentional for descriptive events whose payload
// varies by module; common field types are still checked when those fields exist.
var telemetryEventContracts = func() map[string]telemetryEventContract {
	names := strings.Fields(`
	achievement_unlocked achievements_viewed adaptive_task_created adaptive_task_failed
	adaptive_task_not_created adaptive_task_requested adaptive_task_variant_selection_required
	affirmation_phrase_started affirmation_repeat affirmation_session_completed affirmation_session_started
	answer_changed answer_evaluated answer_revised answer_submitted app_hidden app_opened app_visible
	audio_session_started audio_session_stopped coach_track_completed coach_track_started
	color_lock_level_completed color_lock_level_proceed color_lock_level_retry color_lock_level_started
	color_lock_module_completed color_lock_module_opened color_lock_round_answered
	course_completed course_opened daily_quest_checked daily_quest_completed daily_quest_external_opened
	daily_quest_unchecked exercise_answer_changed exercise_answer_evaluated exercise_attempt_started
	exercise_behavior_applied exercise_completed exercise_feedback_shown exercise_first_interaction
	exercise_focus_changed exercise_interaction exercise_opened exercise_render_error exercise_rendered
	exercise_response_submitted exercise_retry_requested exercise_skipped exercise_started
	hypnosis_phase_started hypnosis_session_completed hypnosis_session_started journal_entry_saved
	journal_started learning_attempt_completed learning_exercise_opened learning_material_opened learning_step_completed
	learning_step_opened lesson_opened mirror_session_completed mirror_session_started mirror_task_completed
	mirror_task_started mood_checkin_saved mood_checkin_started mood_checkin_step module_opened
	page_navigation page_opened page_reloaded photo_choice_answer_changed photo_choice_behavior_applied
	photo_choice_first_interaction photo_choice_focus_changed photo_choice_rendered
	photo_choice_response_submitted pose_session_started pose_session_stopped practice_exercise_opened
	practice_exercise_completed practice_exercise_type_selected practice_topic_completed practice_topic_opened reflection_prompt_answered
	reflection_session_completed reflection_session_started regression_scan_completed routine_added
	routine_completed routine_missed_detected routine_removed topic_opened visual_flash_answered
	visual_flash_round_started visual_flash_session_completed
	`)
	contracts := make(map[string]telemetryEventContract, len(names))
	for _, name := range names {
		contracts[name] = telemetryEventContract{}
	}
	contracts["photo_choice_response_submitted"] = telemetryEventContract{required: []string{"client_attempt_id", "selected_option_id"}}
	contracts["exercise_response_submitted"] = telemetryEventContract{required: []string{"client_attempt_id", "attempt_number"}}
	contracts["learning_answer_evaluated"] = telemetryEventContract{required: []string{"course_id", "unit_id", "correct"}}
	return contracts
}()

func validateTelemetryEventContract(eventType string, payload map[string]any) string {
	contract, ok := telemetryEventContracts[eventType]
	if !ok {
		return fmt.Sprintf("unknown event_type %q", eventType)
	}
	for _, key := range contract.required {
		value, exists := payload[key]
		if !exists || value == nil {
			return fmt.Sprintf("payload field %s is required for %s", key, eventType)
		}
	}

	stringFields := []string{
		"event_id", "runtime_event_id", "client_attempt_id", "task_instance_id",
		"task_id", "course_id", "unit_id", "exercise_id", "content_id",
		"screen_id", "selected_option_id", "interaction_type",
	}
	for _, key := range stringFields {
		if value, exists := payload[key]; exists && value != nil {
			if text, ok := value.(string); !ok || strings.TrimSpace(text) == "" {
				return fmt.Sprintf("payload field %s must be a non-empty string for %s", key, eventType)
			}
		}
	}
	if value, exists := payload["attempt_number"]; exists && value != nil {
		n, ok := value.(float64)
		if !ok || n < 1 || n != float64(int64(n)) {
			return fmt.Sprintf("payload field attempt_number must be a positive integer for %s", eventType)
		}
	}
	if value, exists := payload["correct"]; exists {
		if _, ok := value.(bool); !ok {
			return fmt.Sprintf("payload field correct must be a boolean for %s", eventType)
		}
	}
	for _, key := range []string{"attempt_duration_ms", "total_duration_ms", "first_response_time_ms", "interaction_count", "answer_changes"} {
		if value, exists := payload[key]; exists && value != nil {
			n, ok := value.(float64)
			if !ok || n < 0 {
				return fmt.Sprintf("payload field %s must be a non-negative number for %s", key, eventType)
			}
		}
	}
	return ""
}
