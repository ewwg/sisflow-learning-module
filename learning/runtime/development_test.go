package runtime

import "testing"

func TestBuildDevelopmentCountsRecoveryAndBreadth(t *testing.T) {
	events := []Event{
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify", "correct": false, "exerciseId": "ex-1"}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify", "correct": true, "exerciseId": "ex-1"}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "classify", "correct": true, "exerciseId": "ex-2"}},
		{Type: "screen_opened"},
	}
	got := BuildDevelopment(events)
	if got.PracticeBreadth != 2 || got.RecoveryCount != 1 || len(got.Operations) != 2 {
		t.Fatalf("unexpected development snapshot: %+v", got)
	}
	if got.Operations[1].Operation != "identify" || got.Operations[1].Accuracy != 0.5 {
		t.Fatalf("unexpected identify aggregate: %+v", got.Operations[1])
	}
}

func TestBuildMentoringChoosesTargetedReframe(t *testing.T) {
	metrics := NewMetrics()
	metrics.OnAnswer(false)
	metrics.OnAnswer(false)
	metrics.OnAnswer(false)
	last := &Evaluation{Operation: "differentiate", Correct: false}
	got := BuildMentoring(last, metrics, AssessmentSnapshot{Operations: []OperationAssessment{{Operation: "differentiate", Level: MasteryDeveloping, Recommendation: "continue_practice"}}})
	if got == nil || got.Kind != "reframe" || got.Focus != "differentiate" {
		t.Fatalf("unexpected mentoring response: %+v", got)
	}
}

func TestBuildMentoringReturnsNilWithoutEvaluation(t *testing.T) {
	if got := BuildMentoring(nil, NewMetrics(), AssessmentSnapshot{}); got != nil {
		t.Fatalf("mentoring = %+v, want nil", got)
	}
}

func TestBuildMentoringUsesAssessmentForChallengeDecision(t *testing.T) {
	metrics := NewMetrics()
	got := BuildMentoring(&Evaluation{Operation: "identify", Correct: true}, metrics, AssessmentSnapshot{
		Operations: []OperationAssessment{{Operation: "identify", Level: MasteryProficient, Recommendation: "check_transfer"}},
	})
	if got == nil || got.Kind != "increase_challenge" || got.MasteryLevel != MasteryProficient || got.Recommendation != "check_transfer" {
		t.Fatalf("mentoring did not use assessment: %+v", got)
	}
}

func TestBuildDevelopmentIncludesHintsMentoringRetriesAndUnitRecovery(t *testing.T) {
	events := []Event{
		{Type: "hint_used", UnitID: "u1"},
		{Type: "answer_submitted", UnitID: "u1", Payload: map[string]any{"operation": "identify", "correct": false, "exerciseId": "ex1"}},
		{Type: "retry_used", UnitID: "u1"},
		{Type: "mentoring_generated", UnitID: "u1", Payload: map[string]any{"kind": "targeted_hint"}},
		{Type: "answer_submitted", UnitID: "u1", Payload: map[string]any{"operation": "identify", "correct": true, "exerciseId": "ex1"}},
	}
	got := BuildDevelopment(events)
	if got.HintsUsed != 1 || got.MentoringActions != 1 || got.Retries != 1 || got.RecoveryCount != 1 || got.RecoveredUnits != 1 {
		t.Fatalf("support/recovery indicators not derived correctly: %+v", got)
	}
	if got.Operations[0].Attempts != 2 {
		t.Fatalf("hint/retry/mentoring must not count as answer attempts: %+v", got.Operations[0])
	}
}

func TestHandleHintRecordsEventWithoutCountingAnswer(t *testing.T) {
	course, err := NewCourseRuntime(CourseDefinition{ID: "hint-test", Entry: "question", Units: []CourseUnit{{ID: "question", Type: "exercise"}}})
	if err != nil {
		t.Fatalf("create course runtime: %v", err)
	}
	metrics := NewMetrics()
	rt := &LearningRuntime{Course: *course, Screen: NewScreenRuntime(ResolvedScreen{ScreenID: "question-screen"}), State: LearningStateActive, Metrics: metrics}
	result, err := rt.HandleAction(ActionHint, ActionInput{ElementID: "choice-1", Answer: 2})
	if err != nil {
		t.Fatalf("handle hint: %v", err)
	}
	if result.Action != ActionHint {
		t.Fatalf("action = %q, want hint", result.Action)
	}
	if metrics.EventCount() != 1 || metrics.HintsUsed() != 1 || metrics.AttemptsOnScreen() != 0 {
		t.Fatalf("hint event/metrics incorrect: events=%d hints=%d attempts=%d", metrics.EventCount(), metrics.HintsUsed(), metrics.AttemptsOnScreen())
	}
	event := metrics.Events()[0]
	if event.Type != "hint_used" || event.UnitID != "question" || event.Payload["elementId"] != "choice-1" {
		t.Fatalf("unexpected hint event: %+v", event)
	}
}

func TestParseHintAction(t *testing.T) {
	action, err := ParseAction("hint")
	if err != nil {
		t.Fatalf("parse hint action: %v", err)
	}
	if action != ActionHint || !action.IsValid() {
		t.Fatalf("parsed action = %q, want %q", action, ActionHint)
	}
}
