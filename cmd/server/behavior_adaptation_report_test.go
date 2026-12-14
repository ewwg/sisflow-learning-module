package main

import (
	"testing"
	"time"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestBuildBehaviorAdaptationsConfirmsBackendVersionWithClientObservation(t *testing.T) {
	at := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	timeline := []learningruntime.LearningReportEvent{{
		At: at, Type: "behavior_updated", UnitID: "u-basic", Payload: map[string]any{
			"source": "course_behavior_policy", "reason": "consecutive_wrong_1",
			"previousVersion": "bhv-before", "behaviorVersion": "bhv-after",
			"patch":             map[string]any{"layout": "list", "columns": float64(1)},
			"effectiveBehavior": map[string]any{"layout": "list", "behaviorVersion": "bhv-after"},
		},
	}}
	component := []learningruntime.LearningReportEvent{{
		At: at.Add(time.Millisecond), Type: "photo_choice_behavior_applied", Payload: map[string]any{
			"unit_id": "u-basic", "behavior_version": "bhv-after",
			"effective_behavior": map[string]any{"layout": "list", "behavior_version": "bhv-after"},
		},
	}}
	got := buildBehaviorAdaptations(timeline, component)
	if len(got) != 1 {
		t.Fatalf("got %d adaptations, want 1: %#v", len(got), got)
	}
	if got[0]["status"] != "applied_confirmed" || got[0]["authority"] != "backend" {
		t.Fatalf("backend update not confirmed: %#v", got[0])
	}
	if got[0]["previous_behavior_version"] != "bhv-before" || got[0]["behavior_version"] != "bhv-after" {
		t.Fatalf("version transition missing: %#v", got[0])
	}
}

func TestBuildBehaviorAdaptationsDoesNotPromoteClientOnlyObservation(t *testing.T) {
	component := []learningruntime.LearningReportEvent{{
		At: time.Now(), Type: "photo_choice_behavior_applied", Payload: map[string]any{
			"unit_id": "u-basic", "behavior_version": "bhv-baseline",
			"effective_behavior": map[string]any{"layout": "grid"},
		},
	}}
	got := buildBehaviorAdaptations(nil, component)
	if len(got) != 1 || got[0]["status"] != "client_observation_only" || got[0]["authority"] != "client_observation_only" {
		t.Fatalf("client-only observation was promoted to backend decision: %#v", got)
	}
}

func TestBuildBehaviorAdaptationsDoesNotUseEarlierBaselineAsConfirmation(t *testing.T) {
	base := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	timeline := []learningruntime.LearningReportEvent{{
		At: base.Add(time.Second), Type: "behavior_updated", UnitID: "u-basic", Payload: map[string]any{
			"previousVersion": "bhv-old", "behaviorVersion": "bhv-reused", "patch": map[string]any{"layout": "grid"},
		},
	}}
	component := []learningruntime.LearningReportEvent{{
		At: base, Type: "photo_choice_behavior_applied", Payload: map[string]any{
			"unit_id": "u-basic", "behavior_version": "bhv-reused",
			"effective_behavior": map[string]any{"layout": "list"},
		},
	}}
	got := buildBehaviorAdaptations(timeline, component)
	if len(got) != 2 {
		t.Fatalf("got %d records, want backend update plus baseline observation: %#v", len(got), got)
	}
	if got[0]["status"] != "client_observation_only" && got[1]["status"] != "client_observation_only" {
		t.Fatalf("earlier baseline incorrectly confirmed later backend update: %#v", got)
	}
	if got[0]["status"] != "backend_update_unobserved" && got[1]["status"] != "backend_update_unobserved" {
		t.Fatalf("backend update should remain unobserved: %#v", got)
	}
}

func TestBuildBehaviorAdaptationsConfirmsGenericExerciseRenderer(t *testing.T) {
	at := time.Date(2026, 11, 7, 11, 0, 0, 0, time.UTC)
	timeline := []learningruntime.LearningReportEvent{{
		At: at, Type: "behavior_updated", UnitID: "u-matching", Payload: map[string]any{
			"source": "course_behavior_policy", "reason": "scaffold_after_error",
			"previousVersion": "bhv-old", "behaviorVersion": "bhv-new",
			"patch":             map[string]any{"showExplanation": true},
			"effectiveBehavior": map[string]any{"showExplanation": true, "behaviorVersion": "bhv-new"},
		},
	}}
	component := []learningruntime.LearningReportEvent{{
		At: at.Add(time.Millisecond), Type: "exercise_behavior_applied", Payload: map[string]any{
			"unit_id": "u-matching", "behavior_version": "bhv-new",
			"effective_behavior": map[string]any{"showExplanation": true, "behaviorVersion": "bhv-new"},
		},
	}}
	got := buildBehaviorAdaptations(timeline, component)
	if len(got) != 1 || got[0]["status"] != "applied_confirmed" {
		t.Fatalf("generic renderer update not confirmed: %#v", got)
	}
	if got[0]["client_event_type"] != "exercise_behavior_applied" {
		t.Fatalf("generic client event type lost: %#v", got[0])
	}
}
