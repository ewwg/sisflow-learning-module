package ai

import (
	"strings"
	"testing"
)

func TestLearningExperienceTextUsesEvidenceThresholds(t *testing.T) {
	tests := []struct {
		name string
		a    learningMemoryAggregate
		want string
	}{
		{name: "introduced", a: learningMemoryAggregate{Attempts: 1, Correct: 1, ExerciseCount: 1, ActiveDays: 1}, want: "introduced"},
		{name: "difficulty", a: learningMemoryAggregate{Attempts: 4, Correct: 1, ExerciseCount: 2, ActiveDays: 1}, want: "difficulty"},
		{name: "developing", a: learningMemoryAggregate{Attempts: 4, Correct: 2, ExerciseCount: 2, ActiveDays: 1}, want: "developing"},
		{name: "proficient", a: learningMemoryAggregate{Attempts: 5, Correct: 4, ExerciseCount: 2, ActiveDays: 1}, want: "proficient"},
		{name: "mastered", a: learningMemoryAggregate{Attempts: 6, Correct: 6, ExerciseCount: 3, ActiveDays: 2}, want: "mastered"},
		{name: "one-day-return", a: learningMemoryAggregate{Attempts: 8, Correct: 7, ExerciseCount: 3, ActiveDays: 4, PostSuccessErrorDays: 1}, want: "difficulty_reappeared_after_success"},
		{name: "recurrent-return-overrides-mastery", a: learningMemoryAggregate{Attempts: 12, Correct: 10, ExerciseCount: 4, ActiveDays: 5, PostSuccessErrorCount: 3, PostSuccessErrorDays: 2}, want: "recurring_difficulty_after_success"},
		{name: "recovering-after-recurrence", a: learningMemoryAggregate{Attempts: 8, Correct: 5, ExerciseCount: 3, ActiveDays: 4, PostSuccessErrorDays: 2, AfterLastRecurrenceAttempts: 1, AfterLastRecurrenceCorrect: 1, AfterLastRecurrenceExercises: 1, AfterLastRecurrenceDays: 1}, want: "recovering_after_recurrence"},
		{name: "unresolved-after-recurrence", a: learningMemoryAggregate{Attempts: 8, Correct: 4, ExerciseCount: 3, ActiveDays: 4, PostSuccessErrorDays: 2, AfterLastRecurrenceAttempts: 1, AfterLastRecurrenceCorrect: 0, AfterLastRecurrenceExercises: 1, AfterLastRecurrenceDays: 1}, want: "unresolved_after_recurrence"},
		{name: "proficient-after-recurrence", a: learningMemoryAggregate{Attempts: 12, Correct: 10, ExerciseCount: 5, ActiveDays: 6, PostSuccessErrorDays: 2, AfterLastRecurrenceAttempts: 3, AfterLastRecurrenceCorrect: 3, AfterLastRecurrenceExercises: 2, AfterLastRecurrenceDays: 2}, want: "proficient_after_recurrence"},
		{name: "mastered-after-recurrence", a: learningMemoryAggregate{Attempts: 14, Correct: 12, ExerciseCount: 6, ActiveDays: 8, PostSuccessErrorDays: 2, AfterLastRecurrenceAttempts: 5, AfterLastRecurrenceCorrect: 5, AfterLastRecurrenceExercises: 3, AfterLastRecurrenceDays: 3}, want: "mastered_after_recurrence"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got := learningExperienceText(tt.a)
			if got != tt.want {
				t.Fatalf("state = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLearningExperienceTextDescribesReturnOfErrorsAfterSuccess(t *testing.T) {
	a := learningMemoryAggregate{
		TopicID: "topic-42", TopicCode: "skirt-silhouette", TopicTitle: "Силуэт юбки",
		SkillID: "skill-7", SkillCode: "silhouette_recognition", SkillName: "Распознавание силуэта",
		Attempts: 12, Correct: 9, ExerciseCount: 3, ActiveDays: 4, ActiveSessions: 3,
		PostSuccessErrorCount: 4, PostSuccessErrorDays: 2,
		FirstSuccessAt: "2026-12-01 10:00:00+00", LastSuccessAt: "2026-12-01 10:05:00+00",
		FirstPostSuccessErrorAt: "2026-12-08 10:00:00+00", LastPostSuccessErrorAt: "2026-12-22 10:00:00+00",
	}
	content, state := learningExperienceText(a)
	for _, want := range []string{"Силуэт юбки", "Распознавание силуэта", "topic_id=topic-42", "skill_id=skill-7", "2 более поздних учебных днях", "4 ошибочных ответов"} {
		if !strings.Contains(content, want) {
			t.Errorf("content %q does not contain %q", content, want)
		}
	}
	if state != "recurring_difficulty_after_success" {
		t.Fatalf("state = %q, want recurring difficulty after success", state)
	}
	if !strings.Contains(content, "ошибки повторно возникали после успеха") {
		t.Fatalf("content does not explain the state in Russian: %q", content)
	}
	for _, timestamp := range []string{"2026-12-08 10:00:00+00", "2026-12-22 10:00:00+00"} {
		if !strings.Contains(content, timestamp) {
			t.Fatalf("content does not preserve recurrence timestamp %q: %s", timestamp, content)
		}
	}
}
