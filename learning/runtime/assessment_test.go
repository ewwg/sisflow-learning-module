package runtime

import (
	"encoding/json"
	"testing"
)

func TestBuildAssessmentRequiresEvidenceAcrossExercises(t *testing.T) {
	events := []Event{
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": true}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": true}},
	}
	got := BuildAssessment(events)
	if len(got.Operations) != 1 {
		t.Fatalf("want one operation, got %d", len(got.Operations))
	}
	if got.Operations[0].Level != MasteryDeveloping {
		t.Fatalf("same-exercise retries must not yield proficiency: %s", got.Operations[0].Level)
	}

	events = append(events,
		Event{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": true}},
	)
	got = BuildAssessment(events)
	if got.Operations[0].Level != MasteryProficient {
		t.Fatalf("expected proficiency after repeated success across two exercises, got %s", got.Operations[0].Level)
	}
	if got.TotalAttempts != 3 || got.TotalCorrect != 3 {
		t.Fatalf("unexpected totals: %+v", got)
	}
}

func TestBuildAssessmentIgnoresUnrelatedEventsAndMalformedPayloads(t *testing.T) {
	got := BuildAssessment([]Event{
		{Type: "screen_opened", UnitID: "u1"},
		{Type: "answer_submitted", Payload: map[string]any{"correct": true}},
	})
	if got.TotalAttempts != 0 || len(got.Operations) != 0 {
		t.Fatalf("unexpected assessment from non-evidence events: %+v", got)
	}
}

func TestBuildAssessmentDoesNotPromoteRepeatedIncorrectAnswers(t *testing.T) {
	events := []Event{
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": false}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": false}},
	}
	got := BuildAssessment(events)
	if len(got.Operations) != 1 {
		t.Fatalf("want one operation, got %d", len(got.Operations))
	}
	if got.Operations[0].Level != MasteryIntroduced {
		t.Fatalf("incorrect answers alone must not promote mastery: got %s", got.Operations[0].Level)
	}
	if got.Operations[0].Recommendation != "repeat_with_new_examples" {
		t.Fatalf("unexpected recommendation: %s", got.Operations[0].Recommendation)
	}
}

func TestBuildAssessmentSingleSuccessRemainsIntroduced(t *testing.T) {
	events := []Event{
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": false}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": true}},
	}
	got := BuildAssessment(events)
	if got.Operations[0].Level != MasteryIntroduced {
		t.Fatalf("one successful response is insufficient for developing, got %s", got.Operations[0].Level)
	}
}

func TestBuildAssessmentKeepsLowAccuracyAtIntroduced(t *testing.T) {
	events := []Event{
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": true}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": false}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": false}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": true}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": false}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": false}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": false}},
	}
	got := BuildAssessment(events)
	if len(got.Operations) != 1 {
		t.Fatalf("want one operation, got %d", len(got.Operations))
	}
	assessment := got.Operations[0]
	if assessment.Level != MasteryIntroduced {
		t.Fatalf("28.6%% accuracy must remain introduced, got %s", assessment.Level)
	}
	if assessment.Recommendation != "repeat_with_new_examples" {
		t.Fatalf("unexpected recommendation: %s", assessment.Recommendation)
	}
}

func TestBuildAssessmentNeedsTwoCorrectResponsesForDeveloping(t *testing.T) {
	events := []Event{
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-a", "correct": false}},
		{Type: "answer_submitted", Payload: map[string]any{"operation": "identify_features", "exerciseId": "ex-b", "correct": true}},
	}
	got := BuildAssessment(events)
	if got.Operations[0].Level != MasteryIntroduced {
		t.Fatalf("a single correct response is insufficient for developing, got %s", got.Operations[0].Level)
	}
}
func TestBuildAssessmentSeparatesSameOperationAcrossSkills(
	t *testing.T,
) {
	events := []Event{
		{
			Type: "answer_submitted",
			Payload: map[string]any{
				"skill":      "silhouette",
				"operation":  "recognize",
				"exerciseId": "ex-a",
				"correct":    true,
			},
		},
		{
			Type: "answer_submitted",
			Payload: map[string]any{
				"skill":      "length",
				"operation":  "recognize",
				"exerciseId": "ex-b",
				"correct":    true,
			},
		},
	}

	got := BuildAssessment(events)

	if len(got.Operations) != 2 {
		t.Fatalf(
			"same operation in two skills must remain separate: %+v",
			got.Operations,
		)
	}

	if len(got.Skills) != 2 ||
		got.Skills[0].Skill != "length" ||
		got.Skills[1].Skill != "silhouette" {

		t.Fatalf(
			"expected separate, sorted skill results: %+v",
			got.Skills,
		)
	}

	for _, result := range got.Operations {
		if result.Operation != "recognize" ||
			result.Attempts != 1 ||
			result.Correct != 1 {

			t.Fatalf(
				"unexpected per-skill operation result: %+v",
				result,
			)
		}
	}
}

func TestBuildAssessmentForSkillsIncludesNotAssessed(t *testing.T) {
	events := []Event{
		{
			Type: "answer_submitted",
			Payload: map[string]any{
				"skill":      "silhouette",
				"operation":  "recognize",
				"exerciseId": "ex-001",
				"correct":    true,
			},
		},
	}

	skills := []string{
		"silhouette",
		"length",
		"neckline",
	}

	got := BuildAssessmentForSkills(events, skills)

	if len(got.Skills) != 3 {
		t.Fatalf("expected 3 skills, got %d", len(got.Skills))
	}

	if got.Skills[0].Skill != "length" ||
		got.Skills[0].Status != "not_assessed" {
		t.Fatalf("length should be not_assessed: %+v", got.Skills[0])
	}

	if got.Skills[1].Skill != "neckline" ||
		got.Skills[1].Status != "not_assessed" {
		t.Fatalf("neckline should be not_assessed: %+v", got.Skills[1])
	}

	if got.Skills[2].Skill != "silhouette" ||
		got.Skills[2].Status != "assessed" {
		t.Fatalf("silhouette should be assessed: %+v", got.Skills[2])
	}
}

func TestExerciseUnmarshalAcceptsSkillCode(t *testing.T) {
	var exercise Exercise
	if err := json.Unmarshal([]byte(`{"id":"ex-1","skill_code":"silhouette"}`), &exercise); err != nil {
		t.Fatalf("unmarshal exercise: %v", err)
	}
	if exercise.Skill != "silhouette" {
		t.Fatalf("expected skill_code to populate Skill, got %q", exercise.Skill)
	}
}

func TestEvaluatePreservesCanonicalSkillEvidenceContract(t *testing.T) {
	ex := Exercise{
		ID: "ex-canonical", Type: "single_choice", Operation: "recognize",
		Skill: "skill-local", SkillCode: "garment_recognition", ModuleCode: "garment_basics",
		TopicCode: "garment_identity", ContextID: "ctx-garment", RequiredEvidence: []string{"collar", "placket"},
		CorrectAnswer: "a",
	}
	got, err := Evaluate(ex, "unit-1", "a")
	if err != nil {
		t.Fatal(err)
	}
	if got.SkillCode != ex.SkillCode || got.ModuleCode != ex.ModuleCode || got.TopicCode != ex.TopicCode || got.ContextID != ex.ContextID {
		t.Fatalf("canonical binding metadata lost in evaluation: %+v", got)
	}
	if len(got.RequiredEvidence) != 2 || got.RequiredEvidence[0] != "collar" || got.RequiredEvidence[1] != "placket" {
		t.Fatalf("required evidence lost in evaluation: %#v", got.RequiredEvidence)
	}
}

func TestExerciseUnmarshalPreservesLocalAndCanonicalSkillCodes(t *testing.T) {
	var exercise Exercise
	if err := json.Unmarshal([]byte(`{"id":"ex-1","skill":"skill-local","skill_code":"canonical-skill"}`), &exercise); err != nil {
		t.Fatalf("unmarshal exercise: %v", err)
	}
	if exercise.Skill != "skill-local" || exercise.SkillCode != "canonical-skill" {
		t.Fatalf("local/canonical skill codes were conflated: %+v", exercise)
	}
}
