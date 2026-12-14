package httpapi

import (
	"testing"
	"time"
)

func TestBuildProgressOverviewAggregatesAcrossLearningAndPractice(t *testing.T) {
	base := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	events := []progressEvent{
		{SessionID: "s1", EventType: "app_opened", Payload: map[string]any{"activity_session_id": "s1", "page": "/"}, CreatedAt: base},
		{SessionID: "s1", EventType: "course_opened", Payload: map[string]any{"course_id": "skirt-silhouette-mvp"}, CreatedAt: base.Add(time.Minute)},
		{SessionID: "s1", EventType: "learning_step_opened", Payload: map[string]any{"course_id": "skirt-silhouette-mvp", "unit_id": "u1"}, CreatedAt: base.Add(2 * time.Minute)},
		{SessionID: "s1", EventType: "learning_step_completed", Payload: map[string]any{"course_id": "skirt-silhouette-mvp", "unit_id": "u1"}, CreatedAt: base.Add(3 * time.Minute)},
		{SessionID: "s1", EventType: "learning_answer_evaluated", Payload: map[string]any{"course_id": "skirt-silhouette-mvp", "unit_id": "u1", "skill": "silhouette", "operation": "recognize", "correct": true}, CreatedAt: base.Add(4 * time.Minute)},
		{SessionID: "s1", EventType: "course_completed", Payload: map[string]any{"course_id": "skirt-silhouette-mvp"}, CreatedAt: base.Add(5 * time.Minute)},
		{SessionID: "s1", EventType: "practice_topic_opened", Payload: map[string]any{"topic_id": "denim", "topic_title": "Деним"}, CreatedAt: base.Add(6 * time.Minute)},
		{SessionID: "s1", EventType: "practice_exercise_opened", Payload: map[string]any{"topic_id": "denim", "exercise_id": "ex1"}, CreatedAt: base.Add(7 * time.Minute)},
		{SessionID: "s1", EventType: "practice_exercise_completed", Payload: map[string]any{"topic_id": "denim", "exercise_id": "ex1", "passed": true}, CreatedAt: base.Add(8 * time.Minute)},
		{SessionID: "s1", EventType: "practice_topic_completed", Payload: map[string]any{"topic_id": "denim", "topic_title": "Деним"}, CreatedAt: base.Add(9 * time.Minute)},
	}

	got := buildProgressOverview("local-user", events)
	summary := got["summary"].(map[string]any)
	if summary["total_events"] != 10 || summary["courses_started"] != 1 || summary["courses_completed"] != 1 {
		t.Fatalf("unexpected summary: %#v", summary)
	}
	if summary["steps_opened"] != 1 || summary["steps_completed"] != 1 || summary["answers"] != 1 || summary["correct_answers"] != 1 {
		t.Fatalf("unexpected learning summary: %#v", summary)
	}
	if summary["practice_exercises_opened"] != 1 || summary["practice_exercises_completed"] != 1 || summary["topics_completed"] != 1 {
		t.Fatalf("unexpected practice summary: %#v", summary)
	}
	courses := got["courses"].([]progressCourse)
	if len(courses) != 1 || !courses[0].Completed || courses[0].StepsCompleted != 1 {
		t.Fatalf("unexpected course progress: %#v", courses)
	}
	topics := got["practice_topics"].([]progressTopic)
	if len(topics) != 1 || topics[0].ExercisesDone != 1 || topics[0].Correct != 1 {
		t.Fatalf("unexpected topic progress: %#v", topics)
	}
	skills := got["skills"].([]progressSkill)
	if len(skills) != 1 || skills[0].Accuracy != 100 {
		t.Fatalf("unexpected skill progress: %#v", skills)
	}
}
