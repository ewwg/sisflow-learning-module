package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSkirtSilhouetteMVPCourseValid(t *testing.T) {
	bundle, err := LoadCourseBundle("../courses/skirt-silhouette-mvp/config/default.json")
	if err != nil {
		t.Fatalf("load MVP course: %v", err)
	}

	registryData, err := os.ReadFile("../registry.json")
	if err != nil {
		t.Fatalf("read registry: %v", err)
	}

	registry, err := LoadRegistry(registryData)
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}

	if err := ValidateCourseBundle(bundle, registry); err != nil {
		t.Fatalf("validate MVP course: %v", err)
	}
}

func TestAssignedExerciseCompletionEventCarriesSuccessfulTargetOutcome(t *testing.T) {
	courseID := "skirt-silhouette-mvp"
	configDir, err := filepath.Abs("../courses/" + courseID + "/config")
	if err != nil {
		t.Fatal(err)
	}
	registryData, err := os.ReadFile("../registry.json")
	if err != nil {
		t.Fatal(err)
	}
	registry, err := LoadRegistry(registryData)
	if err != nil {
		t.Fatal(err)
	}
	store := NewFileCourseStore(&CourseIndex{Courses: map[string]CourseIndexEntry{
		courseID: {Path: configDir, Active: true},
	}})
	rt, err := NewLearningRuntime(store, registry, NewMemoryMaterialRepository(nil), nil, courseID)
	if err != nil {
		t.Fatalf("create Learning Runtime: %v", err)
	}
	if _, err := rt.HandleAction(ActionJump, ActionInput{Answer: "u-q-a-line"}); err != nil {
		t.Fatalf("jump to assigned exercise: %v", err)
	}
	if _, err := rt.HandleAction(ActionSubmit, ActionInput{ElementID: "task", OptionID: "a"}); err != nil {
		t.Fatalf("submit correct answer: %v", err)
	}
	if rt.LastEvaluation == nil || !rt.LastEvaluation.Correct {
		t.Fatal("target exercise did not produce a correct evaluation")
	}
	if _, err := rt.HandleAction(ActionNext, ActionInput{}); err != nil {
		t.Fatalf("complete assigned exercise: %v", err)
	}

	var completion *Event
	for _, event := range rt.Metrics.Events() {
		if event.Type == "screen_completed" && event.UnitID == "u-q-a-line" {
			copy := event
			completion = &copy
		}
	}
	if completion == nil {
		t.Fatal("missing screen_completed event for assigned exercise Unit")
	}
	if completion.Payload["exerciseId"] != "ex-a-line" || completion.Payload["lastAnswerCorrect"] != true || completion.Payload["skipped"] != false {
		t.Fatalf("assigned exercise completion event lacks success evidence: %#v", completion.Payload)
	}
}
