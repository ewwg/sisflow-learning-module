package runtime

import (
	"testing"
	"time"
)

func TestLearningReportBuildsFullJourneyFromEvents(t *testing.T) {
	metrics := NewMetrics()
	metrics.LogEvent("screen_opened", "unit-1", nil)
	metrics.LogEvent("unit_context", "unit-1", map[string]any{"unitType": "exercise", "title": "Первый шаг", "screenId": "screen-1"})
	metrics.LogEvent("answer_submitted", "unit-1", map[string]any{"operation": "identify", "exerciseId": "ex-1", "correct": false, "answer": "wrong"})
	metrics.LogEvent("hint_used", "unit-1", map[string]any{"elementId": "answer-1"})
	metrics.LogEvent("retry_used", "unit-1", map[string]any{"exerciseId": "ex-1"})
	metrics.LogEvent("mentoring_generated", "unit-1", map[string]any{"kind": "targeted_hint", "focus": "identify", "masteryLevel": "introduced", "recommendation": "repeat_with_new_examples"})
	metrics.LogEvent("route_decided", "unit-1", map[string]any{"fromUnitId": "unit-1", "toUnitId": "unit-2", "reason": "answer_incorrect"})

	course := CourseDefinition{ID: "course-1", Version: "1", Title: "Тестовый курс", Entry: "unit-1", Units: []CourseUnit{
		{ID: "unit-1", Type: "exercise", Title: "Первый шаг"},
		{ID: "unit-2", Type: "lesson", Title: "Разбор"},
	}}
	courseRuntime, err := NewCourseRuntime(course)
	if err != nil {
		t.Fatal(err)
	}
	progress := NewProgressEngine()
	progress.OnUnitOpened("unit-1")
	progress.OnAnswer("unit-1", false)
	rt := &LearningRuntime{Course: *courseRuntime, State: LearningStateActive, Metrics: metrics, Progress: progress}

	report := rt.LearningReport()
	if report.Course.ID != "course-1" {
		t.Fatalf("course not included: %+v", report.Course)
	}
	if report.Summary.Answers != 1 || report.Summary.IncorrectAnswers != 1 {
		t.Fatalf("wrong answer summary: %+v", report.Summary)
	}
	if len(report.Timeline) != 7 {
		t.Fatalf("expected 7 timeline events, got %d", len(report.Timeline))
	}
	if len(report.Mentoring) != 1 || report.Mentoring[0].Payload["kind"] != "targeted_hint" {
		t.Fatalf("mentoring missing: %+v", report.Mentoring)
	}
	if report.Timeline[1].Payload["screenId"] != "screen-1" {
		t.Fatalf("unit context missing: %+v", report.Timeline[1])
	}
	if report.Assessment.TotalAttempts != 1 {
		t.Fatalf("assessment not derived: %+v", report.Assessment)
	}
	if report.Progress.CurrentUnitID != "unit-1" {
		t.Fatalf("progress not included: %+v", report.Progress)
	}
	if report.Development.HintsUsed != 1 || report.Development.Retries != 1 || report.Development.MentoringActions != 1 {
		t.Fatalf("development support metrics missing from report: %+v", report.Development)
	}
	if report.Mentoring[0].Payload["masteryLevel"] != "introduced" {
		t.Fatalf("mentoring assessment context missing from report: %+v", report.Mentoring[0])
	}
}

func TestStampEventsSinceRestoresJournalTime(t *testing.T) {
	metrics := NewMetrics()
	metrics.LogEvent("first", "u1", nil)
	start := metrics.EventCount()
	firstAt := metrics.Events()[0].TS
	metrics.LogEvent("second", "u1", nil)
	metrics.LogEvent("third", "u1", nil)
	original := time.Date(2026, 10, 31, 18, 30, 0, 0, time.UTC)
	metrics.StampEventsSince(start, original)
	events := metrics.Events()
	if !events[0].TS.Equal(firstAt) {
		t.Fatal("timestamp before replayed action was changed")
	}
	if !events[1].TS.Equal(original) || !events[2].TS.Equal(original) {
		t.Fatalf("replayed events were not stamped: %+v", events)
	}
}

func TestLearningReportCountsExerciseOutcomesSeparately(t *testing.T) {
	course := CourseDefinition{ID: "outcomes", Entry: "no-answer", Units: []CourseUnit{
		{ID: "no-answer", Type: "exercise"},
		{ID: "wrong-only", Type: "exercise"},
		{ID: "corrected", Type: "exercise"},
		{ID: "skipped", Type: "exercise"},
		{ID: "not-visited", Type: "exercise"},
	}}
	cr, err := NewCourseRuntime(course)
	if err != nil {
		t.Fatal(err)
	}
	progress := NewProgressEngine()
	progress.OnUnitOpened("no-answer")
	progress.CompleteExercise("no-answer", false)
	progress.OnUnitOpened("wrong-only")
	progress.OnAnswer("wrong-only", false)
	progress.CompleteExercise("wrong-only", false)
	progress.OnUnitOpened("corrected")
	progress.OnAnswer("corrected", false)
	progress.OnAnswer("corrected", true)
	progress.CompleteExercise("corrected", false)
	progress.OnUnitOpened("skipped")
	progress.CompleteExercise("skipped", true)

	rt := &LearningRuntime{Course: *cr, State: LearningStateFinished, Metrics: NewMetrics(), Progress: progress}
	report := rt.LearningReport()
	if report.Summary.ExercisesIncomplete != 1 || report.Summary.ExercisesIncorrect != 1 ||
		report.Summary.ExercisesCompleted != 1 || report.Summary.ExercisesSkipped != 1 {
		t.Fatalf("exercise outcome counters are inconsistent: %+v", report.Summary)
	}
	if report.Progress.Units[4].Status != UnitNotStarted {
		t.Fatalf("unvisited exercise must remain not_started: %+v", report.Progress.Units[4])
	}
}

func TestLearningReportSeparatesFinishedFromPassed(t *testing.T) {
	course := CourseDefinition{ID: "pass-check", Entry: "exercise", Units: []CourseUnit{{ID: "exercise", Type: "exercise"}}}
	cr, err := NewCourseRuntime(course)
	if err != nil {
		t.Fatal(err)
	}
	progress := NewProgressEngine()
	progress.OnUnitOpened("exercise")
	progress.OnAnswer("exercise", false)
	progress.CompleteExercise("exercise", false)
	rt := &LearningRuntime{Course: *cr, State: LearningStateFinished, Metrics: NewMetrics(), Progress: progress}
	report := rt.LearningReport()
	if report.Session.Status != string(LearningStateFinished) {
		t.Fatalf("session should be finished: %+v", report.Session)
	}
	if report.Passed {
		t.Fatal("finished course with incorrect exercise must not be passed")
	}
	if report.PassReason != "course_finished_but_success_criteria_not_met" {
		t.Fatalf("unexpected pass reason: %q", report.PassReason)
	}
}
