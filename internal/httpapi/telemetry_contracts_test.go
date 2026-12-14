package httpapi

import "testing"

func TestValidateTelemetryEventContract(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		payload   map[string]any
		wantError bool
	}{
		{name: "known descriptive event", eventType: "app_visible", payload: map[string]any{"event_id": "e1"}},
		{name: "unknown event rejected", eventType: "invented_event", payload: map[string]any{"event_id": "e1"}, wantError: true},
		{name: "photo submit requires attempt and option", eventType: "photo_choice_response_submitted", payload: map[string]any{"event_id": "e1", "client_attempt_id": "a1"}, wantError: true},
		{name: "photo submit valid", eventType: "photo_choice_response_submitted", payload: map[string]any{"event_id": "e1", "client_attempt_id": "a1", "selected_option_id": "opt-1"}},
		{name: "exercise attempt number positive", eventType: "exercise_response_submitted", payload: map[string]any{"event_id": "e1", "client_attempt_id": "a1", "attempt_number": float64(0)}, wantError: true},
		{name: "evaluation correct must be boolean", eventType: "learning_answer_evaluated", payload: map[string]any{"event_id": "e1", "course_id": "c1", "unit_id": "u1", "correct": "true"}, wantError: true},
		{name: "optional numeric fields typed", eventType: "exercise_interaction", payload: map[string]any{"event_id": "e1", "interaction_count": "many"}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validateTelemetryEventContract(tt.eventType, tt.payload)
			if (got != "") != tt.wantError {
				t.Fatalf("error=%q, wantError=%v", got, tt.wantError)
			}
		})
	}
}

func TestTelemetryEventContractsCoverFrontendEmitters(t *testing.T) {
	for _, eventType := range []string{
		"achievement_unlocked",
		"achievements_viewed",
		"adaptive_task_created",
		"adaptive_task_failed",
		"adaptive_task_not_created",
		"adaptive_task_requested",
		"adaptive_task_variant_selection_required",
		"affirmation_phrase_started",
		"affirmation_repeat",
		"affirmation_session_completed",
		"affirmation_session_started",
		"answer_changed",
		"answer_evaluated",
		"answer_revised",
		"answer_submitted",
		"app_hidden",
		"app_opened",
		"app_visible",
		"audio_session_started",
		"audio_session_stopped",
		"coach_track_completed",
		"coach_track_started",
		"color_lock_level_completed",
		"color_lock_level_proceed",
		"color_lock_level_retry",
		"color_lock_level_started",
		"color_lock_module_completed",
		"color_lock_module_opened",
		"color_lock_round_answered",
		"course_opened",
		"daily_quest_completed",
		"daily_quest_external_opened",
		"exercise_answer_changed",
		"exercise_answer_evaluated",
		"exercise_attempt_started",
		"exercise_behavior_applied",
		"exercise_completed",
		"exercise_feedback_shown",
		"exercise_first_interaction",
		"exercise_focus_changed",
		"exercise_interaction",
		"exercise_opened",
		"exercise_render_error",
		"exercise_rendered",
		"exercise_response_submitted",
		"exercise_retry_requested",
		"exercise_skipped",
		"exercise_started",
		"hypnosis_phase_started",
		"hypnosis_session_completed",
		"hypnosis_session_started",
		"journal_entry_saved",
		"journal_started",
		"learning_exercise_opened",
		"learning_material_opened",
		"learning_step_opened",
		"lesson_opened",
		"mirror_session_completed",
		"mirror_session_started",
		"mirror_task_completed",
		"mirror_task_started",
		"module_opened",
		"mood_checkin_saved",
		"mood_checkin_started",
		"mood_checkin_step",
		"photo_choice_answer_changed",
		"photo_choice_behavior_applied",
		"photo_choice_first_interaction",
		"photo_choice_focus_changed",
		"photo_choice_rendered",
		"photo_choice_response_submitted",
		"pose_session_started",
		"pose_session_stopped",
		"practice_exercise_type_selected",
		"practice_topic_opened",
		"reflection_prompt_answered",
		"reflection_session_completed",
		"reflection_session_started",
		"regression_scan_completed",
		"routine_added",
		"routine_completed",
		"routine_missed_detected",
		"routine_removed",
		"topic_opened",
		"visual_flash_answered",
		"visual_flash_round_started",
		"visual_flash_session_completed",
		"page_opened", "page_reloaded", "page_navigation", "learning_answer_evaluated",
		"course_completed", "learning_step_completed", "practice_exercise_opened",
		"practice_exercise_completed", "practice_topic_completed",
		"daily_quest_checked", "daily_quest_unchecked",
	} {
		if _, ok := telemetryEventContracts[eventType]; !ok {
			t.Errorf("frontend event %q has no telemetry contract", eventType)
		}
	}
}
