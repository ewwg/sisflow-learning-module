package runtime

import "testing"

func TestHandleRetryLogsCurrentUnitAndDoesNotCountAttempt(t *testing.T) {
	course, err := NewCourseRuntime(CourseDefinition{
		ID: "retry-test", Entry: "question",
		Units: []CourseUnit{{ID: "question", Type: "exercise"}},
	})
	if err != nil {
		t.Fatalf("create course runtime: %v", err)
	}

	metrics := NewMetrics()
	metrics.OnAttempt() // one submitted answer before retry
	rt := &LearningRuntime{
		Course:         *course,
		Screen:         NewScreenRuntime(ResolvedScreen{ScreenID: "question-screen"}),
		State:          LearningStateActive,
		LastEvaluation: &Evaluation{ExerciseID: "exercise-a", Correct: false},
		Metrics:        metrics,
	}

	result, err := rt.handleRetry()
	if err != nil {
		t.Fatalf("handle retry: %v", err)
	}
	if result.Action != ActionRetry {
		t.Fatalf("action = %q, want %q", result.Action, ActionRetry)
	}
	if rt.LastEvaluation != nil {
		t.Fatal("retry must clear the previous evaluation")
	}
	if got := metrics.AttemptsOnScreen(); got != 1 {
		t.Fatalf("retry must not increment attempts: got %d, want 1", got)
	}

	var retryEvent, learnerAction *Event
	for _, event := range metrics.Events() {
		e := event
		switch event.Type {
		case "retry_used":
			retryEvent = &e
		case "learner_action":
			learnerAction = &e
		}
	}
	if retryEvent == nil {
		t.Fatal("retry_used event was not recorded")
	}
	if retryEvent.UnitID != "question" {
		t.Fatalf("retry event unitId = %q, want question", retryEvent.UnitID)
	}
	if retryEvent.Payload["exerciseId"] != "exercise-a" {
		t.Fatalf("retry event exerciseId = %v, want exercise-a", retryEvent.Payload["exerciseId"])
	}
	if learnerAction == nil || learnerAction.UnitID != "question" {
		t.Fatalf("retry learner_action must reference current unit: %+v", learnerAction)
	}
}

func TestHandleRetryWithoutEvaluationDoesNotLogEvent(t *testing.T) {
	course, err := NewCourseRuntime(CourseDefinition{
		ID: "retry-empty-test", Entry: "question",
		Units: []CourseUnit{{ID: "question", Type: "exercise"}},
	})
	if err != nil {
		t.Fatalf("create course runtime: %v", err)
	}
	metrics := NewMetrics()
	rt := &LearningRuntime{
		Course:  *course,
		Screen:  NewScreenRuntime(ResolvedScreen{ScreenID: "question-screen"}),
		Metrics: metrics,
	}
	if _, err := rt.handleRetry(); err == nil {
		t.Fatal("retry without an evaluation must fail")
	}
	if got := metrics.EventCount(); got != 0 {
		t.Fatalf("failed retry must not log events: got %d", got)
	}
}
