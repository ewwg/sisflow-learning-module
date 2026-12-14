package main

import (
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
	"testing"
	"time"
)

func TestBuildTaskLifecycleTelemetryTracksAdaptiveTaskThroughEvaluation(t *testing.T) {
	now := time.Now()
	events := []learningruntime.LearningReportEvent{
		{At: now, Type: "adaptive_task_requested", Payload: map[string]any{"course_id": "c", "unit_id": "u", "task_event_id": "te-1", "requested_task_instance_id": "requested-1"}},
		{At: now, Type: "adaptive_task_created", Payload: map[string]any{"course_id": "c", "unit_id": "u", "task_event_id": "te-1", "requested_task_instance_id": "requested-1", "task_instance_id": "actual-1", "exercise_id": "ex-1"}},
		{At: now, Type: "exercise_rendered", Payload: map[string]any{"course_id": "c", "unit_id": "u", "task_instance_id": "actual-1", "client_attempt_id": "attempt-1"}},
		{At: now, Type: "exercise_response_submitted", Payload: map[string]any{"course_id": "c", "unit_id": "u", "task_instance_id": "actual-1", "client_attempt_id": "attempt-1"}},
	}
	correlations := []map[string]any{{"client_attempt_id": "attempt-1", "client_submission_observed": true, "server_submission_observed": true, "client_observations": map[string]any{"task_instance_id": "actual-1"}, "server_result": map[string]any{"correct": true, "result": "correct"}}}
	got := buildTaskLifecycleTelemetry(events, correlations)
	if len(got) != 1 {
		t.Fatalf("got %d lifecycle rows, want 1: %#v", len(got), got)
	}
	row := got[0]
	if row["task_key"] != "requested-1" || row["task_instance_id"] != "actual-1" || row["stage"] != "evaluated" || row["correct"] != true {
		t.Fatalf("incomplete lifecycle: %#v", row)
	}
}

func TestBuildTaskLifecycleTelemetryDetectsCreatedButNotRendered(t *testing.T) {
	events := []learningruntime.LearningReportEvent{{Type: "adaptive_task_requested", Payload: map[string]any{"requested_task_instance_id": "task-1"}}, {Type: "adaptive_task_created", Payload: map[string]any{"requested_task_instance_id": "task-1", "task_instance_id": "task-1"}}}
	got := buildTaskLifecycleTelemetry(events, nil)
	if len(got) != 1 || got[0]["stage"] != "created_not_rendered" {
		t.Fatalf("expected created_not_rendered, got %#v", got)
	}
}

func TestBuildTaskLifecycleTelemetryProvidesStageDiagnosisAndLatency(t *testing.T) {
	base := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	events := []learningruntime.LearningReportEvent{
		{At: base, Type: "adaptive_task_requested", Payload: map[string]any{"requested_task_instance_id": "task-x"}},
		{At: base.Add(120 * time.Millisecond), Type: "adaptive_task_created", Payload: map[string]any{"requested_task_instance_id": "task-x", "task_instance_id": "task-x"}},
		{At: base.Add(420 * time.Millisecond), Type: "exercise_rendered", Payload: map[string]any{"task_instance_id": "task-x"}},
		{At: base.Add(920 * time.Millisecond), Type: "exercise_attempt_started", Payload: map[string]any{"task_instance_id": "task-x"}},
		{At: base.Add(1920 * time.Millisecond), Type: "exercise_response_submitted", Payload: map[string]any{"task_instance_id": "task-x"}},
	}
	got := buildTaskLifecycleTelemetry(events, nil)
	if len(got) != 1 {
		t.Fatalf("got %d rows, want 1", len(got))
	}
	row := got[0]
	if row["diagnosis"] != "submitted_waiting_evaluation" {
		t.Fatalf("diagnosis=%v", row["diagnosis"])
	}
	if row["request_to_create_ms"] != int64(120) || row["create_to_render_ms"] != int64(300) || row["render_to_submit_ms"] != int64(1500) {
		t.Fatalf("unexpected stage latencies: %#v", row)
	}
}

func TestBuildTaskLifecycleTelemetryDiagnosesRequestWithoutCreation(t *testing.T) {
	got := buildTaskLifecycleTelemetry([]learningruntime.LearningReportEvent{{Type: "adaptive_task_requested", Payload: map[string]any{"requested_task_instance_id": "task-x"}}}, nil)
	if len(got) != 1 || got[0]["diagnosis"] != "requested_not_created" {
		t.Fatalf("expected requested_not_created, got %#v", got)
	}
}

func TestBuildTaskLifecycleTelemetrySeparatesRenderFromForegroundTab(t *testing.T) {
	base := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	events := []learningruntime.LearningReportEvent{
		{At: base, Type: "adaptive_task_created", Payload: map[string]any{"task_instance_id": "task-tab"}},
		{At: base.Add(100 * time.Millisecond), Type: "exercise_rendered", Payload: map[string]any{"task_instance_id": "task-tab"}},
		{At: base.Add(250 * time.Millisecond), Type: "exercise_tab_visibility_changed", Payload: map[string]any{"task_instance_id": "task-tab", "tab_visible": true}},
	}
	got := buildTaskLifecycleTelemetry(events, nil)
	if len(got) != 1 || got[0]["diagnosis"] != "tab_foreground_no_interaction" || got[0]["tab_visible"] != true {
		t.Fatalf("expected foreground-tab diagnosis, got %#v", got)
	}
	if got[0]["render_to_tab_foreground_ms"] != int64(150) {
		t.Fatalf("unexpected render-to-foreground latency: %#v", got[0]["render_to_tab_foreground_ms"])
	}
}

func TestBuildTaskLifecycleTelemetryDoesNotAssumeVisibilityWhenUnobserved(t *testing.T) {
	events := []learningruntime.LearningReportEvent{{Type: "exercise_rendered", Payload: map[string]any{"task_instance_id": "task-no-visibility"}}}
	got := buildTaskLifecycleTelemetry(events, nil)
	if len(got) != 1 || got[0]["diagnosis"] != "rendered_visibility_unobserved" {
		t.Fatalf("expected visibility-unobserved diagnosis, got %#v", got)
	}
}
func TestBuildTaskLifecycleTelemetryKeepsCourseRendererIdentityWithoutAdaptiveEvents(t *testing.T) {
	base := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	taskInstanceID := "course-a:unit-a:exercise-a:task:mount-1"
	events := []learningruntime.LearningReportEvent{
		{At: base, Type: "exercise_rendered", Payload: map[string]any{
			"course_id": "course-a", "unit_id": "unit-a", "exercise_id": "exercise-a",
			"task_id": "task-a", "task_instance_id": taskInstanceID,
		}},
		{At: base.Add(time.Second), Type: "exercise_attempt_started", Payload: map[string]any{
			"course_id": "course-a", "unit_id": "unit-a", "exercise_id": "exercise-a",
			"task_id": "task-a", "task_instance_id": taskInstanceID,
		}},
	}
	got := buildTaskLifecycleTelemetry(events, nil)
	if len(got) != 1 {
		t.Fatalf("got %d lifecycle rows, want 1: %#v", len(got), got)
	}
	row := got[0]
	if row["exercise_id"] != "exercise-a" || row["task_id"] != "task-a" {
		t.Fatalf("exercise/task identity was lost: %#v", row)
	}
	if row["adaptive_generation_observed"] != false || row["adaptive_generation_status"] != "not_observed" {
		t.Fatalf("absence of adaptive events must be explicit, not treated as a failed creation: %#v", row)
	}
	if row["diagnosis"] != "attempt_started_no_submission" {
		t.Fatalf("diagnosis=%v, want attempt_started_no_submission", row["diagnosis"])
	}
}
