package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLearningPlanSmokeTestCompilesThreeExerciseTypes(t *testing.T) {
	root := filepath.Join("..", "..", "learning", "specs", "learning-plan-smoke-test.json")
	data, err := os.ReadFile(root)
	if err != nil {
		t.Fatal(err)
	}
	var spec Spec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("decode spec: %v", err)
	}

	steps, slots, err := compileLearningPlan(spec.LearningPlan)
	if err != nil {
		t.Fatalf("compile learning plan: %v", err)
	}
	if got, want := len(steps), 11; got != want {
		t.Fatalf("step count = %d, want %d", got, want)
	}
	if len(slots) == 0 {
		t.Fatal("expected generated photo slots")
	}

	wantTypes := map[string]bool{
		"image_choice":  false,
		"single_choice": false,
		"text_input":    false,
	}
	questions := map[string]StepSpec{}
	for _, step := range steps {
		if step.Type == "exercise" && step.Exercise != nil {
			if _, ok := wantTypes[step.Exercise.Type]; ok {
				wantTypes[step.Exercise.Type] = true
			}
			questions[step.ID] = step
		}
	}
	for exerciseType, found := range wantTypes {
		if !found {
			t.Errorf("exercise type %q was not generated", exerciseType)
		}
	}
	if got, want := len(questions), 3; got != want {
		t.Fatalf("exercise step count = %d, want %d", got, want)
	}

	for _, step := range steps {
		if step.Type != "exercise" {
			continue
		}
		if step.OnWrong == nil {
			t.Errorf("exercise step %q has no on_wrong route", step.ID)
			continue
		}
		retryID := *step.OnWrong
		var retry *StepSpec
		for i := range steps {
			if steps[i].ID == retryID {
				retry = &steps[i]
				break
			}
		}
		if retry == nil {
			t.Errorf("exercise step %q points to missing retry step %q", step.ID, retryID)
			continue
		}
		if retry.Next == nil || *retry.Next != step.ID {
			t.Errorf("retry step %q should return to question %q", retry.ID, step.ID)
		}
	}

	for _, step := range steps {
		if step.Exercise == nil || step.Exercise.Type != "text_input" {
			continue
		}
		if len(step.Exercise.AcceptedAnswers) == 0 {
			t.Errorf("text_input exercise %q has no acceptedAnswers", step.Exercise.ID)
		}
		if step.Exercise.CorrectAnswer != "" {
			t.Errorf("text_input exercise %q must not rely on correctAnswer", step.Exercise.ID)
		}
	}
}
