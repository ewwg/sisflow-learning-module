package runtime

import "testing"

type fixedBehaviorPolicy struct{ update *BehaviorUpdate }

func (p fixedBehaviorPolicy) DecideBehavior(BehaviorContext) (*BehaviorUpdate, error) {
	return p.update, nil
}

func dynamicBehaviorRuntime(base map[string]any) *LearningRuntime {
	return dynamicBehaviorRuntimeForExercise("photo-exercise", base)
}

func dynamicBehaviorRuntimeForExercise(exerciseID string, base map[string]any) *LearningRuntime {
	course, _ := NewCourseRuntime(CourseDefinition{
		ID: "photo-single-choice-lab", Entry: "photo-task",
		Behavior: map[string]any{"allowRetry": true, "maxAttempts": 3},
		Units:    []CourseUnit{{ID: "photo-task", Type: "exercise", Exercise: &exerciseID, Behavior: base}},
	})
	return &LearningRuntime{Course: *course, State: LearningStateActive, Metrics: NewMetrics(), Screen: NewScreenRuntime(ResolvedScreen{ScreenID: "photo"})}
}

func TestApplyBehaviorUpdateChangesMountedPhotoExercise(t *testing.T) {
	rt := dynamicBehaviorRuntime(map[string]any{"layout": "grid", "columns": 3, "showExplanation": false, "maxAttempts": 3})
	before := rt.Behavior()["behaviorVersion"]
	got, err := rt.ApplyBehaviorUpdate(BehaviorUpdate{
		Source: "backend_policy", Reason: "wrong_answer_needs_scaffold",
		ExpectedVersion: before.(string),
		Patch:           map[string]any{"layout": "list", "columns": 1, "showExplanation": true, "maxAttempts": 2},
	})
	if err != nil {
		t.Fatalf("ApplyBehaviorUpdate: %v", err)
	}
	if got["layout"] != "list" || got["columns"] != 1 || got["showExplanation"] != true || got["maxAttempts"] != 2 {
		t.Fatalf("patch not applied: %#v", got)
	}
	if got["behaviorVersion"] == before {
		t.Fatal("behavior version did not change")
	}
	events := rt.Metrics.Events()
	if len(events) != 1 || events[0].Type != "behavior_updated" {
		t.Fatalf("update event not recorded: %#v", events)
	}
}

func TestBehaviorPolicyRunsAfterEvaluation(t *testing.T) {
	rt := dynamicBehaviorRuntime(map[string]any{"layout": "grid", "showExplanation": false})
	rt.LastEvaluation = &Evaluation{ExerciseID: "photo-exercise", Correct: false}
	rt.Metrics.OnAttempt()
	rt.Metrics.OnAnswer(false)
	rt.BehaviorPolicy = fixedBehaviorPolicy{update: &BehaviorUpdate{
		Patch:  map[string]any{"showExplanation": true, "layout": "list"},
		Source: "backend_policy", Reason: "wrong_answer",
	}}
	if err := rt.evaluateBehaviorPolicy(); err != nil {
		t.Fatalf("evaluate policy: %v", err)
	}
	if rt.Behavior()["showExplanation"] != true || rt.Behavior()["layout"] != "list" {
		t.Fatalf("policy update not reflected: %#v", rt.Behavior())
	}
}

func TestBehaviorUpdateCannotWidenCourseHardLimits(t *testing.T) {
	rt := dynamicBehaviorRuntime(map[string]any{"allowRetry": false, "maxAttempts": 2})
	if _, err := rt.ApplyBehaviorUpdate(BehaviorUpdate{Source: "policy", Reason: "test", Patch: map[string]any{"allowRetry": true}}); err == nil {
		t.Fatal("must not enable retry forbidden by authored config")
	}
	if _, err := rt.ApplyBehaviorUpdate(BehaviorUpdate{Source: "policy", Reason: "test", Patch: map[string]any{"maxAttempts": 4}}); err == nil {
		t.Fatal("must not increase configured attempt limit")
	}
	if _, err := rt.ApplyBehaviorUpdate(BehaviorUpdate{Source: "policy", Reason: "test", Patch: map[string]any{"correctAnswer": "secret"}}); err == nil {
		t.Fatal("scoring/answer fields must not be dynamically mutable")
	}
}

func TestBehaviorUpdateRejectsStaleVersion(t *testing.T) {
	rt := dynamicBehaviorRuntime(map[string]any{"layout": "grid"})
	if _, err := rt.ApplyBehaviorUpdate(BehaviorUpdate{Source: "policy", Reason: "test", ExpectedVersion: "stale", Patch: map[string]any{"layout": "list"}}); err == nil {
		t.Fatal("stale behavior version must be rejected")
	}
}

func TestSharedExerciseBehaviorContractAppliesAcrossExerciseUnits(t *testing.T) {
	// The behavior contract is type-neutral: each exercise unit consumes the
	// same safe runtime controls while retaining its own task mechanics.
	for _, exerciseID := range []string{
		"single-choice", "multi-choice", "true-false", "text-input",
		"ordering", "matching", "image-choice", "image-hotspot", "photo-single-choice",
		"photo-color-palette", "fill-in-the-blank",
	} {
		t.Run(exerciseID, func(t *testing.T) {
			rt := dynamicBehaviorRuntimeForExercise(exerciseID, map[string]any{
				"showPrompt": true, "showFeedback": true, "showExplanation": false,
				"showWrongExplanation": false, "allowHint": true, "showHint": true,
				"allowRetry": true, "showRetry": true, "maxAttempts": 3,
			})
			before := rt.Behavior()["behaviorVersion"].(string)
			got, err := rt.ApplyBehaviorUpdate(BehaviorUpdate{
				Source: "backend_policy", Reason: "scaffold_after_error", ExpectedVersion: before,
				Patch: map[string]any{
					"showPrompt": false, "showFeedback": false,
					"showExplanation": true, "showWrongExplanation": true,
					"allowHint": false, "showHint": false,
					"allowRetry": false, "showRetry": false, "maxAttempts": 2,
				},
			})
			if err != nil {
				t.Fatalf("apply shared behavior contract: %v", err)
			}
			for key, want := range map[string]any{
				"showPrompt": false, "showFeedback": false,
				"showExplanation": true, "showWrongExplanation": true,
				"allowHint": false, "showHint": false,
				"allowRetry": false, "showRetry": false, "maxAttempts": 2,
			} {
				if got[key] != want {
					t.Errorf("%s = %#v, want %#v", key, got[key], want)
				}
			}
			if got["behaviorVersion"] == before {
				t.Fatal("shared behavior update did not change version")
			}
		})
	}
}

type evidenceBehaviorPolicy struct {
	got MetricsSnapshot
}

func (p *evidenceBehaviorPolicy) DecideBehavior(ctx BehaviorContext) (*BehaviorUpdate, error) {
	p.got = ctx.Evidence
	return nil, nil
}

func TestBehaviorPolicyReceivesServerObservedRuntimeEvidence(t *testing.T) {
	rt := dynamicBehaviorRuntime(map[string]any{"showFeedback": true})
	rt.Metrics.OnAttempt()
	rt.Metrics.OnAttempt()
	rt.Metrics.OnAnswer(false)
	rt.Metrics.OnHint("photo-task", map[string]any{"source": "test"})
	policy := &evidenceBehaviorPolicy{}
	rt.BehaviorPolicy = policy
	rt.LastEvaluation = &Evaluation{ExerciseID: "photo-exercise", Correct: false}
	if err := rt.evaluateBehaviorPolicy(); err != nil {
		t.Fatalf("evaluate policy: %v", err)
	}
	if policy.got.AttemptsOnScreen != 2 || policy.got.ConsecutiveWrong != 1 || policy.got.HintsUsed != 1 || !policy.got.HasAnswered {
		t.Fatalf("policy received incomplete runtime evidence: %+v", policy.got)
	}
}
