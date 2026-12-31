package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sisflow/learning-module/internal/ai"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func TestCourseTreeReturnsOnlyExplicitLearningBindings(t *testing.T) {
	root := t.TempDir()
	courseDir := filepath.Join(root, "courses", "course-a", "config")
	if err := os.MkdirAll(courseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bundle := `{
	  "course":{"id":"course-a","title":"Course","entry":"u-bound","units":[
	    {"id":"u-bound","type":"exercise","exercise":"exercise-bound"},
	    {"id":"u-legacy","type":"exercise","exercise":"exercise-legacy"},
	    {"id":"u-content","type":"content","content":"content-a"}
	  ]},
	  "exercises":{
	    "exercise-bound":{"id":"exercise-bound","type":"single_choice","learning":{"concept_id":"concept-a","evidence_id":"evidence-a","variant_id":"variant-a","target_level":2,"mechanic_id":"single_choice","evaluation_mode":"backend"}},
	    "exercise-legacy":{"id":"exercise-legacy","type":"single_choice","skill_code":"legacy-skill","topic_id":"1"}
	  },
	  "contents":{"content-a":{"id":"content-a","data":{"title":"Content"}}}
	}`
	if err := os.WriteFile(filepath.Join(courseDir, "default.json"), []byte(bundle), 0o644); err != nil {
		t.Fatal(err)
	}
	index := &learningruntime.CourseIndex{Courses: map[string]learningruntime.CourseIndexEntry{
		"course-a": {Path: filepath.Join(root, "courses", "course-a", "config"), Active: true},
	}}
	handler := NewCourseTreeHandler(learningruntime.NewFileCourseStore(index))
	handler.UserOperationAuthorizer = allowLearningResourceAuthorizer{}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/course-tree/course-a", nil)
	handler.Handle(response, request, "course-a")
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", response.Code, response.Body.String())
	}

	var got struct {
		Units []struct {
			ID         string                                   `json:"id"`
			ExerciseID string                                   `json:"exercise_id"`
			Learning   *learningruntime.LearningEvidenceBinding `json:"learning"`
		} `json:"units"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Units) != 3 {
		t.Fatalf("expected 3 units, got %d", len(got.Units))
	}
	bound := got.Units[0]
	if bound.ID != "u-bound" || bound.ExerciseID != "exercise-bound" || bound.Learning == nil {
		t.Fatalf("explicit learning binding missing: %+v", bound)
	}
	if bound.Learning.ConceptID != "concept-a" || bound.Learning.EvidenceID != "evidence-a" || bound.Learning.VariantID != "variant-a" || bound.Learning.TargetLevel != 2 || bound.Learning.MechanicID != "single_choice" || bound.Learning.EvaluationMode != "backend" {
		t.Fatalf("unexpected learning binding: %+v", bound.Learning)
	}
	if got.Units[1].Learning != nil || got.Units[1].ExerciseID != "exercise-legacy" {
		t.Fatalf("legacy exercise must not receive inferred learning metadata: %+v", got.Units[1])
	}
	if got.Units[2].Learning != nil || got.Units[2].ExerciseID != "" {
		t.Fatalf("content unit must not receive exercise metadata: %+v", got.Units[2])
	}
	if strings.Contains(response.Body.String(), "legacy-skill") || strings.Contains(response.Body.String(), "topic_id") {
		t.Fatalf("legacy metadata leaked into response: %s", response.Body.String())
	}
}

func TestCourseTreeRejectsNonGet(t *testing.T) {
	handler := NewCourseTreeHandler(learningruntime.NewFileCourseStore(&learningruntime.CourseIndex{Courses: map[string]learningruntime.CourseIndexEntry{}}))
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/course-tree/course-a", nil)
	handler.Handle(response, request, "course-a")
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", response.Code)
	}
}

type allowLearningResourceAuthorizer struct{}

func (allowLearningResourceAuthorizer) AuthorizeUserOperation(context.Context, string, string, string) (ai.UserOperationAuthorizationDecision, error) {
	return ai.UserOperationAuthorizationDecision{Outcome: "allowed"}, nil
}

type denyLearningResourceAuthorizer struct{}

func (denyLearningResourceAuthorizer) AuthorizeUserOperation(context.Context, string, string, string) (ai.UserOperationAuthorizationDecision, error) {
	return ai.UserOperationAuthorizationDecision{Outcome: "not_allowed"}, nil
}

func TestCourseTreeFailsClosedWhenCourseAccessIsDenied(t *testing.T) {
	root := t.TempDir()
	courseDir := filepath.Join(root, "courses", "course-a", "config")
	if err := os.MkdirAll(courseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bundle := `{"course":{"id":"course-a","title":"Course","entry":"u1","units":[]}}`
	if err := os.WriteFile(filepath.Join(courseDir, "default.json"), []byte(bundle), 0o644); err != nil {
		t.Fatal(err)
	}
	index := &learningruntime.CourseIndex{Courses: map[string]learningruntime.CourseIndexEntry{
		"course-a": {Path: courseDir, Active: true},
	}}
	handler := NewCourseTreeHandler(learningruntime.NewFileCourseStore(index))
	handler.UserOperationAuthorizer = denyLearningResourceAuthorizer{}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/course-tree/course-a", nil)
	handler.Handle(response, request, "course-a")
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected fail-closed 403, got %d: %s", response.Code, response.Body.String())
	}
}
