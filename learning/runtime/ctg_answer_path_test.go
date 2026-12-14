package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func newDressesCTGTestRuntime(t *testing.T) *LearningRuntime {
	t.Helper()
	const courseID = "dresses-topic-1-4_NEW"
	configDir, err := filepath.Abs("../courses/" + courseID + "/config")
	if err != nil {
		t.Fatal(err)
	}
	registryPath, err := filepath.Abs("../registry.json")
	if err != nil {
		t.Fatal(err)
	}
	registryData, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read registry: %v", err)
	}
	registry, err := LoadRegistry(registryData)
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	store := NewFileCourseStore(&CourseIndex{Courses: map[string]CourseIndexEntry{
		courseID: {Path: configDir, Active: true},
	}})
	rt, err := NewLearningRuntime(store, registry, NewMemoryMaterialRepository(nil), nil, courseID)
	if err != nil {
		t.Fatalf("create course runtime: %v", err)
	}
	return rt
}

func currentDressesUnitID(t *testing.T, rt *LearningRuntime) string {
	t.Helper()
	unit, err := rt.CurrentUnit()
	if err != nil {
		t.Fatal(err)
	}
	return unit.ID
}

func submitDressesAnswer(t *testing.T, rt *LearningRuntime, answer string) {
	t.Helper()
	if _, err := rt.HandleAction(ActionSubmit, ActionInput{ElementID: "task", Answer: answer}); err != nil {
		t.Fatalf("submit answer %q at %s: %v", answer, currentDressesUnitID(t, rt), err)
	}
}

func advanceDressesUnit(t *testing.T, rt *LearningRuntime, want string) {
	t.Helper()
	if _, err := rt.HandleAction(ActionNext, ActionInput{}); err != nil {
		t.Fatalf("next from %s: %v", currentDressesUnitID(t, rt), err)
	}
	if got := currentDressesUnitID(t, rt); got != want {
		t.Fatalf("next unit = %q, want %q", got, want)
	}
}

func TestDressesTopic14CTGAnswerPath(t *testing.T) {
	rt := newDressesCTGTestRuntime(t)
	for _, next := range []string{"lesson-dresses-styles", "lesson-dresses-fabric", "lesson-dresses-context", "q-dress-category"} {
		advanceDressesUnit(t, rt, next)
	}

	// A valid but incorrect answer follows the authored incorrect self-loop.
	submitDressesAnswer(t, rt, "b")
	if rt.LastEvaluation == nil || rt.LastEvaluation.Correct {
		t.Fatal("wrong answer was not evaluated as incorrect")
	}
	advanceDressesUnit(t, rt, "q-dress-category")

	// Correct answers follow the authored CTG path to the terminal node.
	for _, next := range []string{"q-shirt-dress", "q-lbd", "q-sheath", "q-wrap", "q-slip", "finished"} {
		submitDressesAnswer(t, rt, "a")
		if next == "finished" {
			if _, err := rt.HandleAction(ActionNext, ActionInput{}); err != nil {
				t.Fatalf("finish course: %v", err)
			}
			if rt.State != LearningStateFinished || !rt.Course.IsFinished() {
				t.Fatalf("course not finished: runtime=%q course=%q", rt.State, rt.Course.State)
			}
			break
		}
		advanceDressesUnit(t, rt, next)
	}

	snapshot := rt.Progress.SnapshotWithFinished("", rt.Course.Course.Units, true)
	if snapshot.Skipped != 0 {
		t.Fatalf("skipped = %d, want 0", snapshot.Skipped)
	}
	if snapshot.Completed != len(rt.Course.Course.Units) {
		t.Fatalf("completed = %d, want %d", snapshot.Completed, len(rt.Course.Course.Units))
	}
	if snapshot.Incorrect != 0 {
		t.Fatalf("incomplete/incorrect status count = %d, want 0", snapshot.Incorrect)
	}
}
