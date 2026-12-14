package main

import (
	"testing"
	"time"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestBuildExerciseAttemptCorrelationsJoinsOnlyByClientAttemptID(t *testing.T) {
	timeline := []learningruntime.LearningReportEvent{
		{At: time.Now(), Type: "attempt_started", UnitID: "unit-1", Payload: map[string]any{
			"attemptId": "server-1", "clientAttemptId": "client-1", "exerciseId": "exercise-1", "elementId": "task",
		}},
		{At: time.Now(), Type: "answer_submitted", UnitID: "unit-1", Payload: map[string]any{
			"attemptId": "server-1", "clientAttemptId": "client-1", "exerciseId": "exercise-1", "correct": false, "result": "wrong",
		}},
		{At: time.Now(), Type: "answer_submitted", UnitID: "unit-2", Payload: map[string]any{
			"attemptId": "server-2", "clientAttemptId": "server-only", "exerciseId": "exercise-2", "correct": true, "result": "correct",
		}},
	}
	component := []learningruntime.LearningReportEvent{
		{At: time.Now(), Type: "exercise_rendered", Payload: map[string]any{
			"client_attempt_id": "client-1", "course_id": "course-a", "unit_id": "unit-1", "exercise_id": "exercise-1", "task_id": "task", "task_instance_id": "course-a:unit-1:exercise-1:task:mount-1",
		}},
		{At: time.Now(), Type: "exercise_response_submitted", Payload: map[string]any{
			"client_attempt_id": "client-1", "course_id": "course-a", "unit_id": "unit-1", "exercise_id": "exercise-1", "first_response_time_ms": float64(850), "attempt_duration_ms": float64(1200), "attempt_number": float64(1),
		}},
		{At: time.Now(), Type: "exercise_rendered", Payload: map[string]any{
			"client_attempt_id": "client-open", "course_id": "course-a", "unit_id": "unit-3", "exercise_id": "exercise-3",
		}},
		{At: time.Now(), Type: "photo_choice_response_submitted", Payload: map[string]any{
			"client_attempt_id": "photo-1", "course_id": "course-a", "unit_id": "unit-4", "exercise_id": "exercise-4", "selected_option_id": "option-a", "component": "photo_single_choice",
		}},
	}

	got := buildExerciseAttemptCorrelations(timeline, component)
	if len(got) != 4 {
		t.Fatalf("got %d records, want 4", len(got))
	}
	byID := map[string]map[string]any{}
	for _, record := range got {
		byID[record["client_attempt_id"].(string)] = record
	}
	matched := byID["client-1"]
	if matched["correlation_status"] != "matched" || matched["server_submission_observed"] != true {
		t.Fatalf("client-1 not joined: %#v", matched)
	}
	client := matched["client_observations"].(map[string]any)
	if client["exercise_id"] != "exercise-1" || client["first_response_time_ms"] != float64(850) {
		t.Fatalf("client observations missing structural/timing data: %#v", client)
	}
	server := matched["server_result"].(map[string]any)
	if server["correct"] != false || server["result"] != "wrong" || server["attempt_id"] != "server-1" {
		t.Fatalf("server authoritative result not preserved: %#v", server)
	}
	if byID["server-only"]["correlation_status"] != "server_only" {
		t.Fatalf("server-only record status = %v", byID["server-only"]["correlation_status"])
	}
	if byID["client-open"]["correlation_status"] != "client_open" {
		t.Fatalf("open client record status = %v", byID["client-open"]["correlation_status"])
	}
	photoClient := byID["photo-1"]["client_observations"].(map[string]any)
	if byID["photo-1"]["correlation_status"] != "client_only" || photoClient["selected_option_id"] != "option-a" {
		t.Fatalf("PhotoSingleChoice observation was not included in unified attempt records: %#v", byID["photo-1"])
	}
}
