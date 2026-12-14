package contentproduction

import (
	"strings"
	"testing"

	"github.com/sisflow/learning-module/learning/coursegraph"
)

func fixture() Spec {
	return Spec{Meta: Metadata{SchemaVersion: "0.1"}, Course: Course{ID: "demo", Version: "1.0.0", Title: "Demo"}, Domain: Domain{ID: "clothing", Title: "Clothing", Purpose: "Identify garments"}, LearningMap: LearningMap{Sections: []Section{{ID: "s1", Title: "Basics", Skills: []Skill{{ID: "identify", Title: "Identify garments", Goal: "Name a garment", Operations: []string{"recognize", "differentiate"}, Evidence: []string{"collar"}}}}}}, Curriculum: Curriculum{Modules: []Module{{ID: "m1", Title: "Module", Purpose: "Learn", Skills: []string{"identify"}, Topics: []Topic{{ID: "t1", Title: "Topic", Context: "ctx1"}}}}}, Contexts: []EducationalContext{{ID: "ctx1", Section: "s1", Skill: "identify", LearningGoal: "Identify a garment", OperationsAllowed: []string{"recognize"}}}, Lessons: []Lesson{{ID: "l1", Title: "Lesson", Context: "ctx1", Materials: []Material{{ID: "mat1", Type: "explanation", Body: "Look at construction."}}}}, ExerciseBank: []Exercise{{ID: "ex1", Context: "ctx1", Skill: "identify", Operation: "recognize", InteractionType: "single_choice", Prompt: "Which is a shirt?", Options: []Option{{ID: "a", Label: "Shirt"}, {ID: "b", Label: "Skirt"}}, AnswerKey: map[string]any{"correct_option": "a"}, RequiredEvidence: []string{"collar"}, Feedback: Feedback{Correct: "Correct", Incorrect: "Look at the collar"}}}, Assembly: Assembly{Template: "learning/templates/course-template.json", Entry: "u1", UnitGraph: []GraphUnit{{ID: "u1", Type: "welcome", Next: "u2"}, {ID: "u2", Type: "assessment"}}}}
}
func TestValidCanonicalSpec(t *testing.T) {
	if e := fixture().Validate(); len(e) > 0 {
		t.Fatalf("unexpected errors: %v", e)
	}
}
func TestRejectsBrokenReferencesAndUnsupportedOperation(t *testing.T) {
	s := fixture()
	s.Curriculum.Modules[0].Topics[0].Context = "missing"
	s.ExerciseBank[0].Operation = "invented"
	s.Assembly.Entry = "missing"
	if e := s.Validate(); len(e) < 3 {
		t.Fatalf("expected validation errors, got %v", e)
	}
}
func TestRejectsAnswerNotInOptions(t *testing.T) {
	s := fixture()
	s.ExerciseBank[0].AnswerKey["correct_option"] = "z"
	if len(s.Validate()) == 0 {
		t.Fatal("expected invalid answer key")
	}
}

func TestRequiresExerciseForEveryContextOperation(t *testing.T) {
	s := fixture()
	s.Contexts[0].OperationsAllowed = []string{"recognize", "differentiate"}
	e := s.Validate()
	found := false
	for _, msg := range e {
		if msg == "educational_context ctx1: no exercise covers operation differentiate" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected missing operation coverage error, got %v", e)
	}
}

func TestRejectsExerciseSkillContextMismatch(t *testing.T) {
	s := fixture()
	s.ExerciseBank[0].Skill = "other-skill"
	e := s.Validate()
	found := false
	for _, msg := range e {
		if msg == "exercise_bank[0]: exercise skill does not match educational context skill" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected skill/context mismatch, got %v", e)
	}
}

func TestRequiresLessonAndExerciseForEverySkill(t *testing.T) {
	s := fixture()
	s.Lessons = nil
	s.ExerciseBank = nil
	e := s.Validate()
	if len(e) < 3 {
		t.Fatalf("expected context, lesson and exercise coverage errors, got %v", e)
	}
}

func TestStagedLessonRequiresCompleteLearningSequence(t *testing.T) {
	s := fixture()
	s.Lessons[0].Materials[0].Stage = "explanation"
	errs := s.Validate()
	found := false
	for _, e := range errs {
		if strings.Contains(e, "missing stage example") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected incomplete staged lesson error, got %v", errs)
	}
}

func TestSelfCheckRequiresQuestionAndExpectedResponse(t *testing.T) {
	s := fixture()
	s.Lessons[0].Materials[0].Stage = "self_check"
	errs := s.Validate()
	found := false
	for _, e := range errs {
		if strings.Contains(e, "self_check requires") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected self-check completeness error, got %v", errs)
	}
}

func TestExerciseQualityRequiresDiagnosticAndDistractorRationales(t *testing.T) {
	s := fixture()
	s.ExerciseBank[0].Quality = ExerciseQuality{Difficulty: "basic", VariantGroup: "shirt-types", DiagnosticTarget: "collar recognition", Hint: "Compare the neckline", Rationale: "The collar defines the shirt neckline"}
	errs := s.Validate()
	found := false
	for _, e := range errs {
		if strings.Contains(e, "distractor_rationales") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected distractor rationale error, got %v", errs)
	}
	s.ExerciseBank[0].Quality.DistractorRationales = map[string]string{"b": "A skirt is not an upper-body garment"}
	if errs = s.Validate(); len(errs) != 0 {
		t.Fatalf("expected valid quality metadata, got %v", errs)
	}
}

func TestExerciseQualityRejectsUnknownDifficulty(t *testing.T) {
	s := fixture()
	s.ExerciseBank[0].Quality = ExerciseQuality{Difficulty: "expert", VariantGroup: "g", DiagnosticTarget: "d", Hint: "h", Rationale: "r"}
	errs := s.Validate()
	found := false
	for _, e := range errs {
		if strings.Contains(e, "quality.difficulty") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected difficulty error, got %v", errs)
	}
}

func TestMediaAssignmentSupportsTagSelectionWithoutAssetRef(t *testing.T) {
	s := fixture()
	s.MediaAssignments = []MediaAssignment{{ID: "photo1", TargetRef: "mat1", Role: "lesson", Purpose: "example", TagsAll: []string{"cat:top"}, RequiredEvidence: []string{"collar"}}}
	if errs := s.Validate(); len(errs) != 0 {
		t.Fatalf("expected valid tag-based media assignment, got %v", errs)
	}
}

func TestMediaAssignmentRejectsInvalidRoleAndUnprefixedTags(t *testing.T) {
	s := fixture()
	s.MediaAssignments = []MediaAssignment{{ID: "photo1", TargetRef: "mat1", Role: "example", TagsAny: []string{"top"}}}
	errs := s.Validate()
	roleFound, tagFound := false, false
	for _, err := range errs {
		if strings.Contains(err, "role must be lesson or exercise") {
			roleFound = true
		}
		if strings.Contains(err, "invalid media tag") {
			tagFound = true
		}
	}
	if !roleFound || !tagFound {
		t.Fatalf("expected role and tag errors, got %v", errs)
	}
}

func TestMediaAssignmentRoleMustMatchTarget(t *testing.T) {
	s := fixture()
	s.MediaAssignments = []MediaAssignment{{ID: "photo1", TargetRef: "ex1", Role: "lesson", AssetRef: "photo-001"}}
	errs := s.Validate()
	found := false
	for _, err := range errs {
		if strings.Contains(err, "role does not match target_ref type") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected role/target mismatch, got %v", errs)
	}
}

func TestMediaAssignmentEvidenceMustMatchExercise(t *testing.T) {
	s := fixture()
	s.MediaAssignments = []MediaAssignment{{ID: "photo1", TargetRef: "ex1", Role: "exercise", AssetRef: "photo-001", RequiredEvidence: []string{"sleeve"}}}
	errs := s.Validate()
	found := false
	for _, err := range errs {
		if strings.Contains(err, "not required by target exercise") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected evidence mismatch, got %v", errs)
	}
}

func TestMediaAssignmentRequiresWildcardForLikeTags(t *testing.T) {
	s := fixture()
	s.MediaAssignments = []MediaAssignment{{ID: "photo1", TargetRef: "mat1", Role: "lesson", TagsLikeAny: []string{"type:blouse"}}}
	errs := s.Validate()
	found := false
	for _, err := range errs {
		if strings.Contains(err, "tags_like_any entries must contain a % wildcard") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected LIKE wildcard validation error, got %v", errs)
	}
}

func TestMediaAssignmentRejectsInvalidTTL(t *testing.T) {
	s := fixture()
	s.MediaAssignments = []MediaAssignment{{ID: "photo1", TargetRef: "mat1", Role: "lesson", AssetRef: "photo-001", TTL: "later"}}
	errs := s.Validate()
	found := false
	for _, err := range errs {
		if strings.Contains(err, "ttl must be a positive Go duration") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected TTL validation error, got %v", errs)
	}
}

func TestCourseDefinitionAcceptsTransitionGraphV1(t *testing.T) {
	s := fixture()
	for i := range s.Assembly.UnitGraph {
		s.Assembly.UnitGraph[i].Next = ""
		s.Assembly.UnitGraph[i].OnCorrect = ""
		s.Assembly.UnitGraph[i].OnWrong = ""
		s.Assembly.UnitGraph[i].OnIncomplete = ""
	}
	s.Assembly.TransitionGraph = &coursegraph.Graph{
		Version: 1,
		Entry:   "u1",
		Nodes: []coursegraph.Node{
			{ID: "u1-node", Kind: coursegraph.NodeKindUnit, UnitRef: "u1"},
			{ID: "u2-node", Kind: coursegraph.NodeKindUnit, UnitRef: "u2"},
			{ID: "finished", Kind: coursegraph.NodeKindTerminal, TerminalState: coursegraph.TerminalStateFinished},
		},
		Transitions: []coursegraph.Transition{
			{ID: "u1-next", From: "u1-node", Action: "continue", Condition: coursegraph.Condition{Type: coursegraph.ConditionAlways}, To: "u2-node"},
			{ID: "u2-finish", From: "u2-node", Action: "complete_course", Condition: coursegraph.Condition{Type: coursegraph.ConditionAlways}, To: "finished"},
		},
	}
	// The graph entry is a node ID; the CPS entry remains the referenced runtime unit ID.
	s.Assembly.TransitionGraph.Entry = "u1-node"
	if errs := s.Validate(); len(errs) != 0 {
		t.Fatalf("valid graph-bearing spec rejected: %v", errs)
	}
}

func TestCourseDefinitionRejectsTransitionGraphUnitReferenceMismatch(t *testing.T) {
	s := fixture()
	for i := range s.Assembly.UnitGraph {
		s.Assembly.UnitGraph[i].Next = ""
		s.Assembly.UnitGraph[i].OnCorrect = ""
		s.Assembly.UnitGraph[i].OnWrong = ""
		s.Assembly.UnitGraph[i].OnIncomplete = ""
	}
	s.Assembly.TransitionGraph = &coursegraph.Graph{
		Version: 1,
		Entry:   "u1",
		Nodes: []coursegraph.Node{
			{ID: "u1", Kind: coursegraph.NodeKindUnit, UnitRef: "u1"},
			{ID: "u2", Kind: coursegraph.NodeKindUnit, UnitRef: "missing-unit"},
			{ID: "done", Kind: coursegraph.NodeKindTerminal, TerminalState: coursegraph.TerminalStateFinished},
		},
		Transitions: []coursegraph.Transition{
			{ID: "one", From: "u1", Action: "continue", Condition: coursegraph.Condition{Type: coursegraph.ConditionAlways}, To: "u2"},
			{ID: "two", From: "u2", Action: "complete_course", Condition: coursegraph.Condition{Type: coursegraph.ConditionAlways}, To: "done"},
		},
	}
	joined := strings.Join(s.Validate(), "\n")
	if !strings.Contains(joined, "unresolved assembly.unit_graph reference missing-unit") {
		t.Fatalf("expected unresolved unit_ref error, got:\n%s", joined)
	}
}

func TestCourseDefinitionRejectsCompetingLegacyAndV1Routes(t *testing.T) {
	s := fixture()
	s.Assembly.TransitionGraph = &coursegraph.Graph{
		Version: 1,
		Entry:   "u1",
		Nodes: []coursegraph.Node{
			{ID: "u1", Kind: coursegraph.NodeKindUnit, UnitRef: "u1"},
			{ID: "u2", Kind: coursegraph.NodeKindUnit, UnitRef: "u2"},
			{ID: "done", Kind: coursegraph.NodeKindTerminal, TerminalState: coursegraph.TerminalStateFinished},
		},
		Transitions: []coursegraph.Transition{
			{ID: "one", From: "u1", Action: "continue", Condition: coursegraph.Condition{Type: coursegraph.ConditionAlways}, To: "u2"},
			{ID: "two", From: "u2", Action: "complete_course", Condition: coursegraph.Condition{Type: coursegraph.ConditionAlways}, To: "done"},
		},
	}
	joined := strings.Join(s.Validate(), "\n")
	if !strings.Contains(joined, "legacy transition fields must be empty") {
		t.Fatalf("expected competing route source error, got:\n%s", joined)
	}
}
