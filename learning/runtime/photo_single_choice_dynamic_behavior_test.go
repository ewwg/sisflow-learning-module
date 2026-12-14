package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// This integration test loads the real photo-single-choice-lab course bundle,
// submits an answer to its PhotoSingleChoice task, and verifies that the
// backend policy changes the same mounted exercise before the response is read.
func TestPhotoSingleChoiceBackendCanAdaptBehaviorMidTask(t *testing.T) {
	configDir, err := filepath.Abs("../courses/photo-single-choice-lab/config")
	if err != nil {
		t.Fatal(err)
	}
	registryPath, err := filepath.Abs("../registry.json")
	if err != nil {
		t.Fatal(err)
	}
	registryBytes, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := LoadRegistry(registryBytes)
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	store := NewFileCourseStore(&CourseIndex{Courses: map[string]CourseIndexEntry{
		"photo-single-choice-lab": {Path: configDir, Active: true},
	}})
	rt, err := NewLearningRuntime(store, registry, NewMemoryMaterialRepository(nil), nil, "photo-single-choice-lab")
	if err != nil {
		t.Fatalf("create PhotoSingleChoice runtime: %v", err)
	}
	if err := rt.Course.JumpTo("u-basic"); err != nil {
		t.Fatal(err)
	}
	if err := rt.loadCurrentUnit(); err != nil {
		t.Fatalf("load PhotoSingleChoice task: %v", err)
	}
	before := rt.Behavior()
	if before["layout"] != "grid" {
		t.Fatalf("fixture baseline layout changed: %#v", before)
	}
	if rt.BehaviorPolicy == nil {
		t.Fatal("course-authored backend behavior policy was not loaded")
	}
	_, err = rt.HandleAction(ActionSubmit, ActionInput{ElementID: "task", Answer: "pencil", OptionID: "pencil"})
	if err != nil {
		t.Fatalf("submit PhotoSingleChoice answer: %v", err)
	}
	after := rt.Behavior()
	if after["layout"] != "list" || func() bool { n, ok := numericInt(after["columns"]); return !ok || n != 1 }() || after["showExplanation"] != true {
		t.Fatalf("course-configured backend adaptation not reflected in active task: %#v", after)
	}
	if after["behaviorVersion"] == before["behaviorVersion"] {
		t.Fatal("behavior version did not change after adaptation")
	}
	found := false
	for _, event := range rt.Metrics.Events() {
		if event.Type == "behavior_updated" && event.UnitID == "u-basic" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("behavior_updated event missing from runtime evidence")
	}
	report := rt.LearningReport()
	if report.Summary.BehaviorUpdates != 1 {
		t.Fatalf("report behaviorUpdates = %d, want 1", report.Summary.BehaviorUpdates)
	}
	var reportHasUpdate bool
	for _, event := range report.Timeline {
		if event.Type == "behavior_updated" && event.Payload["behaviorVersion"] == after["behaviorVersion"] {
			reportHasUpdate = true
		}
	}
	if !reportHasUpdate {
		t.Fatal("report timeline omitted the backend behavior update")
	}
}

// u-confirm already starts with the exact presentation values produced by the
// wrong-answer policy. The policy is evaluated, but applying an identical patch
// must not create a fake behavior_updated event or a new behavior version.
func TestPhotoSingleChoicePolicyNoOpWhenUnitAlreadyHasAdaptedBehavior(t *testing.T) {
	configDir, err := filepath.Abs("../courses/photo-single-choice-lab/config")
	if err != nil {
		t.Fatal(err)
	}
	registryPath, err := filepath.Abs("../registry.json")
	if err != nil {
		t.Fatal(err)
	}
	registryBytes, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := LoadRegistry(registryBytes)
	if err != nil {
		t.Fatal(err)
	}
	store := NewFileCourseStore(&CourseIndex{Courses: map[string]CourseIndexEntry{
		"photo-single-choice-lab": {Path: configDir, Active: true},
	}})
	rt, err := NewLearningRuntime(store, registry, NewMemoryMaterialRepository(nil), nil, "photo-single-choice-lab")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Course.JumpTo("u-confirm"); err != nil {
		t.Fatal(err)
	}
	if err := rt.loadCurrentUnit(); err != nil {
		t.Fatal(err)
	}
	before := rt.Behavior()["behaviorVersion"]
	if _, err := rt.HandleAction(ActionSubmit, ActionInput{ElementID: "task", Answer: "deliberately-wrong", OptionID: "deliberately-wrong"}); err != nil {
		t.Fatalf("submit wrong answer: %v", err)
	}
	if after := rt.Behavior()["behaviorVersion"]; after != before {
		t.Fatalf("no-op adaptation changed behavior version: before=%v after=%v", before, after)
	}
	for _, event := range rt.Metrics.Events() {
		if event.Type == "behavior_updated" && event.UnitID == "u-confirm" {
			t.Fatal("identical patch must not emit behavior_updated")
		}
	}
}

// The backend, not the browser, owns the attempt limit. The configured
// u-feedback unit accepts exactly two submissions and rejects a third one.
func TestPhotoSingleChoiceBackendEnforcesMaxAttempts(t *testing.T) {
	configDir, err := filepath.Abs("../courses/photo-single-choice-lab/config")
	if err != nil {
		t.Fatal(err)
	}
	registryPath, err := filepath.Abs("../registry.json")
	if err != nil {
		t.Fatal(err)
	}
	registryBytes, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := LoadRegistry(registryBytes)
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	store := NewFileCourseStore(&CourseIndex{Courses: map[string]CourseIndexEntry{
		"photo-single-choice-lab": {Path: configDir, Active: true},
	}})
	rt, err := NewLearningRuntime(store, registry, NewMemoryMaterialRepository(nil), nil, "photo-single-choice-lab")
	if err != nil {
		t.Fatalf("create runtime: %v", err)
	}
	if err := rt.Course.JumpTo("u-feedback"); err != nil {
		t.Fatal(err)
	}
	if err := rt.loadCurrentUnit(); err != nil {
		t.Fatalf("load u-feedback: %v", err)
	}
	if got := numericBehaviorInt(rt.Behavior()["maxAttempts"]); got != 2 {
		t.Fatalf("fixture maxAttempts = %d, want 2", got)
	}

	for i := 1; i <= 2; i++ {
		if _, err := rt.HandleAction(ActionSubmit, ActionInput{
			ElementID: "task", OptionID: "deliberately-wrong", Answer: "deliberately-wrong",
			AttemptID: fmt.Sprintf("accepted-%d", i), ClientAttemptID: fmt.Sprintf("client-%d", i),
		}); err != nil {
			t.Fatalf("accepted attempt %d was rejected: %v", i, err)
		}
	}
	if got := rt.Attempts(); got != 2 {
		t.Fatalf("accepted attempts before third submission = %d, want 2", got)
	}
	if _, err := rt.HandleAction(ActionSubmit, ActionInput{
		ElementID: "task", OptionID: "a", Answer: "a",
		AttemptID: "rejected-third", ClientAttemptID: "client-3",
	}); err == nil || !strings.Contains(err.Error(), "maximum attempts reached") {
		t.Fatalf("third submission error = %v, want maximum attempts reached", err)
	}

	if got := rt.Attempts(); got != 2 {
		t.Fatalf("rejected submission changed accepted attempt count: got %d, want 2", got)
	}
	if got := len(rt.AttemptHistory); got != 2 {
		t.Fatalf("AttemptHistory contains %d records, want exactly 2 accepted attempts", got)
	}
	if got := rt.Metrics.EventCountByType("attempt_rejected"); got != 1 {
		t.Fatalf("attempt_rejected events = %d, want 1", got)
	}
	report := rt.LearningReport()
	if report.Summary.Answers != 2 || report.Summary.RejectedAttempts != 1 {
		t.Fatalf("report summary answers=%d rejectedAttempts=%d, want 2 and 1", report.Summary.Answers, report.Summary.RejectedAttempts)
	}
	var rejectedEvent bool
	for _, event := range report.Timeline {
		if event.Type == "attempt_rejected" && event.UnitID == "u-feedback" && event.Payload["reason"] == "max_attempts_reached" {
			rejectedEvent = true
		}
	}
	if !rejectedEvent {
		t.Fatal("report timeline omitted the backend attempt rejection evidence")
	}
}

func numericBehaviorInt(value any) int {
	switch n := value.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return -1
	}
}
