package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sisflow/learning-module/internal/config"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestAdaptiveTaskLauncherUsesExistingRuntimeAndJournal(t *testing.T) {
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	if err := os.Chdir(root); err != nil {
		t.Fatalf("change to project root: %v", err)
	}
	defer os.Chdir(oldDir)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load project config: %v", err)
	}
	journalDir := t.TempDir()
	app := &learningApp{
		resources: cfg.Store, registry: cfg.Registry,
		materials:  learningruntime.NewMemoryMaterialRepository(nil),
		policy:     learningruntime.DefaultPhotoPolicy(),
		sessionDir: journalDir,
	}

	response, err := app.LaunchTask(context.Background(), "activity-session", "skirt-silhouette-mvp", "ex-a-line", "task-instance-1")
	if err != nil {
		t.Fatalf("launch adaptive task: %v", err)
	}
	var decoded struct {
		TaskInstanceID string `json:"task_instance_id"`
		Unit           struct {
			ID         string `json:"id"`
			ExerciseID string `json:"exerciseId"`
		} `json:"unit"`
	}
	if err := json.Unmarshal(response, &decoded); err != nil {
		t.Fatalf("decode Runtime response: %v", err)
	}
	if decoded.TaskInstanceID != "task-instance-1" {
		t.Fatalf("Runtime task_instance_id = %q, want task-instance-1", decoded.TaskInstanceID)
	}
	if decoded.Unit.ID != "u-q-a-line" || decoded.Unit.ExerciseID != "ex-a-line" {
		t.Fatalf("Runtime opened wrong unit: %#v", decoded.Unit)
	}

	key := "activity-session::skirt-silhouette-mvp"
	if got := len(app.journals[key]); got != 1 {
		t.Fatalf("journal actions = %d, want one durable task launch", got)
	}

	// The same TaskInstance retry must not append or execute a second jump.
	retry, err := app.LaunchTask(context.Background(), "activity-session", "skirt-silhouette-mvp", "ex-a-line", "task-instance-1")
	if err != nil {
		t.Fatalf("retry adaptive task: %v", err)
	}
	if got := len(app.journals[key]); got != 1 {
		t.Fatalf("retry appended duplicate Runtime action: %d", got)
	}
	var retryDecoded struct {
		TaskInstanceID string `json:"task_instance_id"`
	}
	if err := json.Unmarshal(retry, &retryDecoded); err != nil || retryDecoded.TaskInstanceID != "task-instance-1" {
		t.Fatalf("retry TaskInstance identity = %q, err=%v", retryDecoded.TaskInstanceID, err)
	}
	if string(retry) != string(response) {
		t.Fatalf("retry Runtime response changed:\nfirst=%s\nretry=%s", response, retry)
	}

	// A dispatch retry can arrive after the learner has navigated. The
	// idempotency response must retain the original assigned exercise target.
	if _, err := app.sessions[key].Runtime.HandleAction(learningruntime.ActionJump, learningruntime.ActionInput{Answer: "u-straight"}); err != nil {
		t.Fatalf("navigate after task launch: %v", err)
	}
	lateRetry, err := app.LaunchTask(context.Background(), "activity-session", "skirt-silhouette-mvp", "ex-a-line", "task-instance-1")
	if err != nil {
		t.Fatalf("late idempotent retry: %v", err)
	}
	var lateDecoded struct {
		TaskExerciseID string `json:"task_exercise_id"`
		TaskUnitID     string `json:"task_unit_id"`
	}
	if err := json.Unmarshal(lateRetry, &lateDecoded); err != nil {
		t.Fatalf("decode late retry: %v", err)
	}
	if lateDecoded.TaskExerciseID != "ex-a-line" || lateDecoded.TaskUnitID != "u-q-a-line" {
		t.Fatalf("late retry lost original exercise target: %+v", lateDecoded)
	}

	// A fresh application instance restores the same course position from the
	// existing session journal, with no adaptive-specific runtime storage.
	reloaded := &learningApp{
		resources: cfg.Store, registry: cfg.Registry,
		materials: learningruntime.NewMemoryMaterialRepository(nil),
		policy:    learningruntime.DefaultPhotoPolicy(), sessionDir: journalDir,
	}
	restored, err := reloaded.LaunchTask(context.Background(), "activity-session", "skirt-silhouette-mvp", "ex-a-line", "task-instance-1")
	if err != nil {
		t.Fatalf("restore and retry adaptive task: %v", err)
	}
	var restoredDecoded struct {
		Unit struct {
			ID string `json:"id"`
		} `json:"unit"`
	}
	if err := json.Unmarshal(restored, &restoredDecoded); err != nil {
		t.Fatalf("decode restored Runtime response: %v", err)
	}
	if restoredDecoded.Unit.ID != "u-q-a-line" {
		t.Fatalf("restored Runtime unit = %q, want u-q-a-line", restoredDecoded.Unit.ID)
	}
}

func TestAdaptiveTaskLauncherRejectsUnknownExercise(t *testing.T) {
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		t.Fatalf("change to project root: %v", err)
	}
	defer os.Chdir(oldDir)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load project config: %v", err)
	}
	app := &learningApp{
		resources: cfg.Store, registry: cfg.Registry,
		materials: learningruntime.NewMemoryMaterialRepository(nil),
		policy:    learningruntime.DefaultPhotoPolicy(), sessionDir: t.TempDir(),
	}
	if _, err := app.LaunchTask(context.Background(), "activity-session", "skirt-silhouette-mvp", "not-published", "task-instance-2"); err == nil {
		t.Fatal("expected unknown exercise to be rejected")
	}
}

func TestAdaptiveTaskLauncherLaunchesLevel2ExerciseThroughExistingRuntime(t *testing.T) {
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		t.Fatalf("change to project root: %v", err)
	}
	defer os.Chdir(oldDir)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load project config: %v", err)
	}
	app := &learningApp{
		resources: cfg.Store, registry: cfg.Registry,
		materials: learningruntime.NewMemoryMaterialRepository(nil),
		policy:    learningruntime.DefaultPhotoPolicy(), sessionDir: t.TempDir(),
	}
	response, err := app.LaunchTask(context.Background(), "activity-level2", "skirt-silhouette-mvp", "ex-a-line-level2", "task-level2")
	if err != nil {
		t.Fatalf("launch real Level 2 exercise through LearningRuntime: %v", err)
	}
	var decoded struct {
		TaskInstanceID string `json:"task_instance_id"`
		Unit           struct {
			ID         string `json:"id"`
			ExerciseID string `json:"exerciseId"`
		} `json:"unit"`
	}
	if err := json.Unmarshal(response, &decoded); err != nil {
		t.Fatalf("decode LearningRuntime response: %v", err)
	}
	if decoded.TaskInstanceID != "task-level2" || decoded.Unit.ID != "u-a-line-level2" || decoded.Unit.ExerciseID != "ex-a-line-level2" {
		t.Fatalf("LearningRuntime opened wrong Level 2 unit: %+v; response=%s", decoded, response)
	}
}
