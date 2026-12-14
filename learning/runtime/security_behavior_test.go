package runtime

import "testing"

func runtimeWithBehavior(behavior map[string]any) *LearningRuntime {
	course, _ := NewCourseRuntime(CourseDefinition{
		ID: "behavior-test", Entry: "unit",
		Units: []CourseUnit{{ID: "unit", Type: "exercise", Behavior: behavior}},
	})
	return &LearningRuntime{
		Course:  *course,
		Screen:  NewScreenRuntime(ResolvedScreen{ScreenID: "screen"}),
		State:   LearningStateActive,
		Metrics: NewMetrics(),
	}
}

func TestBehaviorEnforcesSkipHintAndRetry(t *testing.T) {
	rt := runtimeWithBehavior(map[string]any{"allowSkip": false, "allowHint": false, "allowRetry": false})
	if _, err := rt.handleSkip(); err == nil {
		t.Fatal("skip should be rejected")
	}
	if _, err := rt.handleHint(ActionInput{}); err == nil {
		t.Fatal("hint should be rejected")
	}
	rt.LastEvaluation = &Evaluation{ExerciseID: "ex"}
	if _, err := rt.handleRetry(); err == nil {
		t.Fatal("retry should be rejected")
	}
	if got := rt.Metrics.EventCount(); got != 0 {
		t.Fatalf("rejected actions must not emit events, got %d", got)
	}
}

func TestBehaviorEnforcesMaxHints(t *testing.T) {
	rt := runtimeWithBehavior(map[string]any{"maxHints": 1})
	if _, err := rt.handleHint(ActionInput{}); err != nil {
		t.Fatalf("first hint: %v", err)
	}
	if _, err := rt.handleHint(ActionInput{}); err == nil {
		t.Fatal("second hint should be rejected")
	}
}

func TestRedactAnswerKeysRecursively(t *testing.T) {
	input := map[string]any{
		"prompt":        "choose",
		"correctAnswer": "secret",
		"options":       []any{map[string]any{"id": "a", "correct": true, "correctOptionId": "secret"}},
		"nested":        map[string]any{"correctAnswers": []any{"x"}, "keep": true},
	}
	got := redactAnswerKeys(input).(map[string]any)
	if _, ok := got["correctAnswer"]; ok {
		t.Fatal("top-level answer key leaked")
	}
	options := got["options"].([]any)[0].(map[string]any)
	if _, ok := options["correctOptionId"]; ok {
		t.Fatal("nested answer key leaked")
	}
	nested := got["nested"].(map[string]any)
	if _, ok := nested["correctAnswers"]; ok {
		t.Fatal("nested answer list leaked")
	}
	if nested["keep"] != true {
		t.Fatal("non-secret field was removed")
	}
}

func TestBehaviorVersionIsStableAndChangesWithUnitBehavior(t *testing.T) {
	course, err := NewCourseRuntime(CourseDefinition{
		ID: "behavior-version-test", Entry: "first",
		Behavior: map[string]any{"allowRetry": true},
		Units: []CourseUnit{
			{ID: "first", Type: "exercise", Behavior: map[string]any{"maxAttempts": 2}},
			{ID: "second", Type: "exercise", Behavior: map[string]any{"maxAttempts": 3}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rt := &LearningRuntime{Course: *course}
	first := rt.Behavior()["behaviorVersion"]
	if first == nil || first == "" {
		t.Fatal("behaviorVersion must be generated")
	}
	if again := rt.Behavior()["behaviorVersion"]; again != first {
		t.Fatalf("version is not stable: %v != %v", again, first)
	}
	if err := rt.Course.JumpTo("second"); err != nil {
		t.Fatal(err)
	}
	second := rt.Behavior()["behaviorVersion"]
	if second == first {
		t.Fatalf("behavior version did not change with unit behavior: %v", first)
	}
}
