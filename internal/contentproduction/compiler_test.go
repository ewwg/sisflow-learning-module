package contentproduction

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/sisflow/learning-module/learning/coursegraph"
)

func TestCompileCanonicalSpecToRuntimeBundle(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "topic", Next: "ex1"}, {ID: "ex1", Type: "exercise"}}
	screens := map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`), "scr-exercise": json.RawMessage(`{}`)}
	b, err := s.Compile(screens)
	if err != nil {
		t.Fatal(err)
	}
	if b.Course.Entry != "mat1" || len(b.Course.Units) != 2 {
		t.Fatalf("unexpected course graph: %+v", b.Course)
	}
	if b.Course.Units[0].Next == nil || *b.Course.Units[0].Next != "ex1" {
		t.Fatal("navigation edge was not preserved")
	}
	if b.Course.Units[1].Exercise == nil || *b.Course.Units[1].Exercise != "ex1" {
		t.Fatal("exercise unit was not linked")
	}
	if b.Exercises["ex1"].CorrectAnswer != "a" {
		t.Fatalf("answer key not mapped: %+v", b.Exercises["ex1"])
	}
	content, ok := b.Contents["c-ex1"]
	if !ok {
		t.Fatal("compiled exercise content c-ex1 is missing")
	}
	skip, ok := content.Data["skip"].(map[string]any)
	if !ok || skip["action"] != "skip" || skip["label"] != "Пропустить задание" {
		t.Fatalf("exercise skip action was not compiled explicitly: %#v", content.Data["skip"])
	}
}
func TestCompileDressesNewSpecPreservesLearningAndCanonicalBindings(t *testing.T) {
	spec, err := Load("../../learning/specs/dresses-topic-1-4_NEW.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.ValidateError(); err != nil {
		t.Fatal(err)
	}
	templateBytes, err := os.ReadFile("../../learning/templates/course-template.json")
	if err != nil {
		t.Fatal(err)
	}
	var template struct {
		Screens map[string]json.RawMessage `json:"screens"`
	}
	if err := json.Unmarshal(templateBytes, &template); err != nil {
		t.Fatal(err)
	}
	bundle, err := spec.Compile(template.Screens)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Course.ID != "dresses-topic-1-4_NEW" || len(bundle.Exercises) != 6 {
		t.Fatalf("unexpected compiled course identity/exercise count: %s/%d", bundle.Course.ID, len(bundle.Exercises))
	}
	for id, exercise := range bundle.Exercises {
		if exercise.Learning == nil || exercise.Learning.VariantID != id || exercise.SkillCode != "t1_4_platya" || exercise.ModuleCode != "clothing-types" || exercise.TopicCode != "1.4" {
			t.Fatalf("compiled exercise %q lost learning/canonical metadata: %+v", id, exercise)
		}
	}
}

func TestCompileRejectsUnknownGraphArtifact(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "missing"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "missing", Type: "topic"}}
	_, err := s.Compile(map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`)})
	if err == nil {
		t.Fatal("expected missing artifact error")
	}
}

func TestCompileMapsMediaAssignmentsAndInteractionPayload(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "ex1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "ex1", Type: "exercise"}}
	s.ExerciseBank[0].InteractionType = "hotspot"
	s.ExerciseBank[0].InteractionData = map[string]any{
		"mode": "locate_multi", "basis": "Пояс расположен сверху",
		"case_sensitive": true,
		"hotspots":       []any{map[string]any{"id": "hs1", "shape": "rect", "x": 0.1, "y": 0.2, "w": 0.3, "h": 0.2, "correct": true}},
	}
	s.MediaAssignments = []MediaAssignment{{ID: "ex1-main", AssetRef: "photo-001", TargetRef: "ex1", Role: "exercise", TagsAll: []string{"cat:skirt"}, ScoreBy: "garment"}}
	b, err := s.Compile(map[string]json.RawMessage{"scr-exercise": json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if b.PhotoSlots["p-ex1-main"].Code != "photo-001" || b.PhotoSlots["p-ex1-main"].TagsAll[0] != "cat:skirt" {
		t.Fatalf("media slot not compiled: %+v", b.PhotoSlots)
	}
	if b.Exercises["ex1"].Type != "image_hotspot" || b.Exercises["ex1"].Mode != "locate_multi" || len(b.Exercises["ex1"].Hotspots) != 1 {
		t.Fatalf("interaction payload not compiled: %+v", b.Exercises["ex1"])
	}
	var content RuntimeContent
	for _, c := range b.Contents {
		content = c
	}
	task, ok := content.Data["task"].(map[string]any)
	if !ok || task["src"] != "@p-ex1-main" || task["prompt"] != s.ExerciseBank[0].Prompt {
		t.Fatalf("exercise media not attached to task: %#v", content.Data)
	}
}

func TestCompilePreservesIncompleteTransition(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{
		{ID: "mat1", Type: "topic", OnIncomplete: "ex1"},
		{ID: "ex1", Type: "exercise"},
	}
	b, err := s.Compile(map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`), "scr-exercise": json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if b.Course.Units[0].OnIncomplete == nil || *b.Course.Units[0].OnIncomplete != "ex1" {
		t.Fatalf("on_incomplete transition was not preserved: %+v", b.Course.Units[0])
	}
}

func TestValidateRejectsUnknownInteractionData(t *testing.T) {
	s := fixture()
	s.ExerciseBank[0].InteractionData = map[string]any{"hotspotz": []any{}}
	if errs := s.Validate(); len(errs) == 0 {
		t.Fatal("expected unknown interaction_data key error")
	}
}

func TestCompilePreservesStructuredLessonStages(t *testing.T) {
	s := fixture()
	s.Lessons[0].Materials = []Material{
		{ID: "mat1", Type: "lesson", Stage: "feature_analysis", LearningOperation: "identify_features", Body: "Разбери признаки.", KeyPoints: []string{"Линия плеча", "Форма проймы"}, Steps: []string{"Найди линию плеча", "Сравни форму проймы"}, Counterexamples: []string{"Не ориентируйся только на цвет"}},
		{ID: "m-explanation", Type: "lesson", Stage: "explanation", Body: "Объяснение"},
		{ID: "m-example", Type: "lesson", Stage: "example", Body: "Пример", Examples: []string{"Пример изделия"}},
		{ID: "m-counter", Type: "lesson", Stage: "counterexample", Body: "Контрпример", Counterexamples: []string{"Отвлекающий признак"}},
		{ID: "m-application", Type: "lesson", Stage: "application", Body: "Примени", Steps: []string{"Определи признак"}},
		{ID: "m-check", Type: "lesson", Stage: "self_check", Body: "Проверь себя", CheckQuestion: "Что определяет форму?", ExpectedResponse: "Конструктивные линии"},
		{ID: "m-summary", Type: "lesson", Stage: "summary", Body: "Итог"},
	}
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "topic"}}
	b, err := s.Compile(map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	var got RuntimeContent
	for _, c := range b.Contents {
		got = c
	}
	if got.Data["stage"] != "feature_analysis" || got.Data["learning_operation"] != "identify_features" {
		t.Fatalf("stage metadata lost: %#v", got.Data)
	}
	if len(got.Data["key_points"].([]string)) != 2 || len(got.Data["steps"].([]string)) != 2 {
		t.Fatalf("structured teaching content lost: %#v", got.Data)
	}
}

func TestCompileMediaAssignmentUsingTagSelectorOnly(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "topic"}}
	s.MediaAssignments = []MediaAssignment{{ID: "lesson-photo", TargetRef: "mat1", Role: "lesson", Purpose: "illustration", TagsAll: []string{"cat:top", "type:blouse"}, TTL: "20m", Strict: true}}
	b, err := s.Compile(map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	slot, ok := b.PhotoSlots["p-lesson-photo"]
	if !ok {
		t.Fatal("photo slot missing")
	}
	if slot.Code != "" || len(slot.TagsAll) != 2 || slot.TTL != "20m" || !slot.Strict {
		t.Fatalf("tag selector was not compiled correctly: %+v", slot)
	}
}

func TestBuildReleaseProducesChecksummedManifest(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "topic", Next: "ex1"}, {ID: "ex1", Type: "exercise"}}
	screens := map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`), "scr-exercise": json.RawMessage(`{}`)}
	b, err := s.Compile(screens)
	if err != nil {
		t.Fatal(err)
	}
	r, err := BuildRelease(s, b)
	if err != nil {
		t.Fatal(err)
	}
	var m ReleaseManifest
	if err = json.Unmarshal(r.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	if m.Status != "ready" || m.UnitCount != 2 || len(m.Artifacts) != 2 {
		t.Fatalf("bad manifest: %+v", m)
	}
	if len(m.Artifacts[0].SHA256) != 64 || m.Artifacts[0].Size == 0 {
		t.Fatalf("bad artifact checksum: %+v", m.Artifacts[0])
	}
	r2, err := BuildRelease(s, b)
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Manifest) != string(r2.Manifest) {
		t.Fatal("release manifest is not deterministic")
	}
}
func TestBuildReleaseBlocksInvalidBundle(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "topic"}}
	b, err := s.Compile(map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	b.Course.Entry = "missing"
	if _, err = BuildRelease(s, b); err == nil {
		t.Fatal("expected release gate to block invalid bundle")
	}
}

func TestCompileMapsLessonNodesToCoreTopicAndAddsRequiredNavigation(t *testing.T) {
	s := fixture()
	s.Lessons[0].Title = "Платья: база"
	s.Lessons[0].Materials = []Material{{ID: "mat1", Type: "lesson", Body: "Текст урока"}}
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "lesson"}}
	screens := map[string]json.RawMessage{"scr-topic": json.RawMessage(`{"id":"scr-topic"}`)}
	b, err := s.Compile(screens)
	if err != nil {
		t.Fatal(err)
	}
	u := b.Course.Units[0]
	if u.Type != "topic" {
		t.Fatalf("lesson node type = %q, want topic", u.Type)
	}
	if u.Title != "Платья: база" {
		t.Fatalf("unit title = %q", u.Title)
	}
	data := b.Contents["c-mat1"].Data
	if data["title"].(map[string]any)["text"] != "Платья: база" {
		t.Fatalf("lesson heading = %#v", data["title"])
	}
	if data["back"].(map[string]any)["action"] != "previous" {
		t.Fatalf("back navigation missing: %#v", data["back"])
	}
}

func TestCompilePreservesCanonicalSkillEvidenceContract(t *testing.T) {
	s := fixture()
	s.LearningMap.Sections[0].Skills[0].CanonicalCode = "garment_recognition"
	s.Curriculum.Modules[0].CanonicalCode = "garment_basics"
	s.Curriculum.Modules[0].Topics[0].CanonicalCode = "garment_identity"
	s.ExerciseBank[0].Topic = "t1"
	s.Assembly.Entry = "ex1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "ex1", Type: "exercise"}}

	b, err := s.Compile(map[string]json.RawMessage{"scr-exercise": json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	got := b.Exercises["ex1"]
	if got.Skill != "identify" || got.SkillCode != "garment_recognition" || got.ModuleCode != "garment_basics" || got.TopicCode != "garment_identity" || got.ContextID != "ctx1" {
		t.Fatalf("canonical skill binding was not compiled: %+v", got)
	}
	if len(got.RequiredEvidence) != 1 || got.RequiredEvidence[0] != "collar" {
		t.Fatalf("required evidence was not compiled: %#v", got.RequiredEvidence)
	}
}

func TestValidateRequiresExplicitTopicForAmbiguousCanonicalContext(t *testing.T) {
	s := fixture()
	s.LearningMap.Sections[0].Skills[0].CanonicalCode = "garment_recognition"
	s.Curriculum.Modules[0].CanonicalCode = "garment_basics"
	s.Curriculum.Modules[0].Topics[0].CanonicalCode = "garment_identity"
	s.Curriculum.Modules[0].Topics = append(s.Curriculum.Modules[0].Topics, Topic{ID: "t2", CanonicalCode: "garment_features", Title: "Features", Context: "ctx1"})
	if errs := s.Validate(); len(errs) == 0 {
		t.Fatal("expected canonical exercise with ambiguous context to require topic")
	}
}

func TestCompileCarriesTransitionGraphIntoRuntimeCourse(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "topic"}, {ID: "ex1", Type: "exercise"}}
	for i := range s.Assembly.UnitGraph {
		s.Assembly.UnitGraph[i].Next = ""
		s.Assembly.UnitGraph[i].OnCorrect = ""
		s.Assembly.UnitGraph[i].OnWrong = ""
		s.Assembly.UnitGraph[i].OnIncomplete = ""
	}
	s.Assembly.TransitionGraph = &coursegraph.Graph{Version: 1, Entry: "mat1-node", Nodes: []coursegraph.Node{
		{ID: "mat1-node", Kind: coursegraph.NodeKindUnit, UnitRef: "mat1"},
		{ID: "ex1-node", Kind: coursegraph.NodeKindUnit, UnitRef: "ex1"},
		{ID: "finished", Kind: coursegraph.NodeKindTerminal, TerminalState: coursegraph.TerminalStateFinished},
	}, Transitions: []coursegraph.Transition{
		{ID: "continue", From: "mat1-node", Action: "continue", Condition: coursegraph.Condition{Type: coursegraph.ConditionAlways}, To: "ex1-node"},
		{ID: "finish", From: "ex1-node", Action: "submit", Condition: coursegraph.Condition{Type: coursegraph.ConditionEvaluation, Outcome: coursegraph.OutcomeCorrect}, To: "finished"},
	}}
	b, err := s.Compile(map[string]json.RawMessage{"scr-topic": json.RawMessage(`{}`), "scr-exercise": json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if b.Course.TransitionGraph == nil || b.Course.TransitionGraph.Entry != "mat1-node" || len(b.Course.TransitionGraph.Transitions) != 2 {
		t.Fatalf("transition graph not carried into runtime course: %+v", b.Course.TransitionGraph)
	}
}

func TestDefaultCourseTemplateBuildsPhotoOptionalCourse(t *testing.T) {
	s := fixture()
	s.Assembly.Entry = "mat1"
	s.Assembly.UnitGraph = []GraphUnit{{ID: "mat1", Type: "topic", Next: "ex1"}, {ID: "ex1", Type: "exercise"}}
	templateBytes, err := os.ReadFile("../../learning/templates/course-template.json")
	if err != nil {
		t.Fatal(err)
	}
	var template struct {
		Screens map[string]json.RawMessage `json:"screens"`
	}
	if err := json.Unmarshal(templateBytes, &template); err != nil {
		t.Fatal(err)
	}
	bundle, err := s.Compile(template.Screens)
	if err != nil {
		t.Fatal(err)
	}
	if report := CheckQuality(s, &bundle); report.Status != "passed" {
		t.Fatalf("course without media should pass template binding quality gate: %v", report.Errors)
	}
	if _, ok := bundle.Contents["c-mat1"].Data["photo"]; ok {
		t.Fatal("test fixture unexpectedly contains lesson photo")
	}
	if _, ok := bundle.Contents["c-ex1"].Data["photo"]; ok {
		t.Fatal("test fixture unexpectedly contains exercise photo")
	}
}
