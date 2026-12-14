package courseauthoring

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sisflow/learning-module/internal/contentproduction"
)

func TestCourseAuthoringDraftLifecycle(t *testing.T) {
	h := &Handler{Dir: filepath.Join(t.TempDir(), "drafts"), Token: "test-token"}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses", bytes.NewBufferString(`{"title":"Тестовый курс","domain":"fashion"}`))
	w := httptest.NewRecorder()
	authorize(req)
	h.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", w.Code, w.Body.String())
	}
	var d Draft
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.ID != "testovyy-kurs" || d.Status != "draft" {
		t.Fatalf("unexpected draft: %+v", d)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/course-authoring/courses/"+d.ID, nil)
	w = httptest.NewRecorder()
	authorize(req)
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("get status=%d", w.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/course-authoring/courses", nil)
	w = httptest.NewRecorder()
	authorize(req)
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("list status=%d", w.Code)
	}
}
func TestExerciseFormatEndpointReturnsOnlyNativeSelectable(t *testing.T) {
	h := &Handler{Dir: t.TempDir(), Token: "test-token"}
	w := httptest.NewRecorder()
	func() {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/course-authoring/exercise-formats", nil)
		authorize(req)
		h.ServeHTTP(w, req)
	}()
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var result struct {
		Formats    []ExerciseFormat `json:"formats"`
		Selectable []ExerciseFormat `json:"course_selectable"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Formats) != 40 {
		t.Fatalf("formats=%d want 40", len(result.Formats))
	}
	if len(result.Selectable) != 2 {
		t.Fatalf("selectable=%d want 2", len(result.Selectable))
	}
}
func TestDraftSpecValidation(t *testing.T) {
	h := &Handler{Dir: t.TempDir(), Token: "test-token"}
	create := httptest.NewRecorder()
	func() {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses", bytes.NewBufferString(`{"title":"Validation Course"}`))
		authorize(req)
		h.ServeHTTP(create, req)
	}()
	var d Draft
	_ = json.Unmarshal(create.Body.Bytes(), &d)
	put := httptest.NewRecorder()
	func() {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/course-authoring/courses/"+d.ID+"/spec", bytes.NewBufferString(`{"course":{}}`))
		authorize(req)
		h.ServeHTTP(put, req)
	}()
	if put.Code != 200 {
		t.Fatalf("put spec status=%d", put.Code)
	}
	v := httptest.NewRecorder()
	func() {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses/"+d.ID+"/validate", nil)
		authorize(req)
		h.ServeHTTP(v, req)
	}()
	if v.Code != 200 {
		t.Fatalf("validate status=%d body=%s", v.Code, v.Body.String())
	}
	var result struct {
		Valid  bool     `json:"valid"`
		Errors []string `json:"errors"`
	}
	_ = json.Unmarshal(v.Body.Bytes(), &result)
	if result.Valid || len(result.Errors) == 0 {
		t.Fatalf("expected CPS validation errors: %s", v.Body.String())
	}
}

func TestCompileBuildsReleaseAndRuntimeLoaderCanReadIt(t *testing.T) {
	spec, err := contentproduction.Load("../../learning/specs/dresses-topic-1-4_NEW.json")
	if err != nil {
		t.Fatal(err)
	}
	spec.Course.ID = "compile-demo"
	spec.Course.Title = "Compile Demo"
	// This test clones a course under a new ID. Learning bindings are optional;
	// the source course's published Variants still target its original course ID.
	// Keep this fixture focused on activation of a course without explicit bindings.
	for i := range spec.ExerciseBank {
		spec.ExerciseBank[i].Learning = nil
	}
	specBytes, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	templatePath, err := filepath.Abs("../../learning/templates/course-template.json")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	indexPath := filepath.Join(root, "courses.index.json")
	if err := os.WriteFile(indexPath, []byte(`{"courses":{"compile-demo":{"path":"./learning/courses/compile-demo-old/config","active":true}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	contentDir, err := filepath.Abs("../../learning/content")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{Dir: filepath.Join(root, "drafts"), Token: "test-token", TemplatePath: templatePath, ReleaseDir: filepath.Join(root, "releases"), IndexPath: indexPath, ContentDir: contentDir}
	create := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses", bytes.NewBufferString(`{"id":"compile-demo","title":"Compile Demo","version":"1.0.0"}`))
	authorize(createReq)
	h.ServeHTTP(create, createReq)
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	put := httptest.NewRecorder()
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/course-authoring/courses/compile-demo/spec", bytes.NewReader(specBytes))
	authorize(putReq)
	h.ServeHTTP(put, putReq)
	if put.Code != http.StatusOK {
		t.Fatalf("put spec status=%d body=%s", put.Code, put.Body.String())
	}
	compiled := httptest.NewRecorder()
	compileReq := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses/compile-demo/compile", nil)
	authorize(compileReq)
	h.ServeHTTP(compiled, compileReq)
	if compiled.Code != http.StatusCreated {
		t.Fatalf("compile status=%d body=%s", compiled.Code, compiled.Body.String())
	}
	var result struct {
		Compiled        bool           `json:"compiled"`
		RuntimeLoadable bool           `json:"runtime_loadable"`
		Activated       bool           `json:"activated"`
		ReleasePath     string         `json:"release_path"`
		ReleaseID       string         `json:"release_id"`
		Counts          map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(compiled.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Compiled || !result.RuntimeLoadable || result.Activated {
		t.Fatalf("unexpected compile result: %+v", result)
	}
	configDir := filepath.Join(result.ReleasePath, "config")
	if !filepath.IsAbs(configDir) {
		configDir = filepath.Join(root, configDir)
	}
	if _, err := os.Stat(filepath.Join(configDir, "default.json")); err != nil {
		t.Fatalf("runtime config/default.json missing: %v", err)
	}
	if result.Counts["units"] == 0 || result.Counts["exercises"] == 0 {
		t.Fatalf("unexpected runtime counts: %+v", result.Counts)
	}
	activate := httptest.NewRecorder()
	activateReq := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses/compile-demo/releases/"+result.ReleaseID+"/activate", nil)
	authorize(activateReq)
	h.ServeHTTP(activate, activateReq)
	if activate.Code != http.StatusOK {
		t.Fatalf("activate status=%d body=%s", activate.Code, activate.Body.String())
	}
	var index struct {
		Courses map[string]struct {
			Path   string `json:"path"`
			Active bool   `json:"active"`
		} `json:"courses"`
	}
	indexBytes, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(indexBytes, &index); err != nil {
		t.Fatal(err)
	}
	entry, ok := index.Courses["compile-demo"]
	if !ok || !entry.Active || !strings.Contains(entry.Path, result.ReleaseID) {
		t.Fatalf("course not activated in index: %+v", index.Courses)
	}
	idempotent := httptest.NewRecorder()
	idempotentReq := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses/compile-demo/releases/"+result.ReleaseID+"/activate", nil)
	authorize(idempotentReq)
	h.ServeHTTP(idempotent, idempotentReq)
	if idempotent.Code != http.StatusOK || !strings.Contains(idempotent.Body.String(), `"already_active":true`) {
		t.Fatalf("idempotent activation status=%d body=%s", idempotent.Code, idempotent.Body.String())
	}
	rollback := httptest.NewRecorder()
	rollbackReq := httptest.NewRequest(http.MethodPost, "/api/v1/course-authoring/courses/compile-demo/rollback", nil)
	authorize(rollbackReq)
	h.ServeHTTP(rollback, rollbackReq)
	if rollback.Code != http.StatusOK {
		t.Fatalf("rollback status=%d body=%s", rollback.Code, rollback.Body.String())
	}
	indexBytes, err = os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(indexBytes, &index); err != nil {
		t.Fatal(err)
	}
	entry, ok = index.Courses["compile-demo"]
	if !ok || !entry.Active || entry.Path != "./learning/courses/compile-demo-old/config" {
		t.Fatalf("rollback did not restore previous active course: %+v", index.Courses)
	}
}

func authorize(r *http.Request) { r.Header.Set("Authorization", "Bearer test-token") }

func TestCourseAuthoringRequiresBearerToken(t *testing.T) {
	h := &Handler{Dir: t.TempDir(), Token: "secret"}
	for _, header := range []string{"", "secret", "Bearer wrong"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/course-authoring/courses", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("header %q: status=%d", header, w.Code)
		}
	}
}
