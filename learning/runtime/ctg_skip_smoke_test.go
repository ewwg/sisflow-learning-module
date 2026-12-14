package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDressesTopic14CTGSkipPath exercises every authored skip edge through the
// real LearningRuntime, including screen resolution and the terminal edge.
func TestDressesTopic14CTGSkipPath(t *testing.T) {
	const courseID = "dresses-topic-1-4_NEW"
	want := []struct{ from, to string }{
		{"lesson-dresses-base", "lesson-dresses-styles"},
		{"lesson-dresses-styles", "lesson-dresses-fabric"},
		{"lesson-dresses-fabric", "lesson-dresses-context"},
		{"lesson-dresses-context", "q-dress-category"},
		{"q-dress-category", "q-shirt-dress"},
		{"q-shirt-dress", "q-lbd"},
		{"q-lbd", "q-sheath"},
		{"q-sheath", "q-wrap"},
		{"q-wrap", "q-slip"},
		{"q-slip", "finished"},
	}

	configDir, err := filepath.Abs("../courses/" + courseID + "/config")
	if err != nil {
		t.Fatal(err)
	}
	registryPath, err := filepath.Abs("../registry.json")
	if err != nil {
		t.Fatal(err)
	}
	registryData, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read registry: %v", err)
	}
	registry, err := LoadRegistry(registryData)
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}

	bundle, err := LoadCourseBundle(filepath.Join(configDir, "default.json"))
	if err != nil {
		t.Fatalf("load course bundle: %v", err)
	}
	unitByID := make(map[string]CourseUnit, len(bundle.Course.Units))
	for _, unit := range bundle.Course.Units {
		unitByID[unit.ID] = unit
	}
	for _, edge := range want {
		unit, ok := unitByID[edge.from]
		if !ok {
			t.Fatalf("skip source unit %q is missing from course bundle", edge.from)
		}
		if unit.Type != "exercise" {
			continue
		}
		screen, ok := bundle.Screens[unit.Screen]
		if !ok {
			t.Fatalf("screen %q for exercise %q is missing", unit.Screen, unit.ID)
		}
		hasSkipButton := false
		for _, element := range screen.Elements {
			if element.ID == "skip" && element.Type == "button" {
				hasSkipButton = true
				break
			}
		}
		if !hasSkipButton {
			t.Fatalf("exercise %q has a CTG skip edge but no skip button in screen %q", unit.ID, unit.Screen)
		}
		hasSkipBinding := false
		for _, binding := range screen.Bindings {
			if binding.Element == "skip" && binding.Property == "data" && binding.Source == "data.skip" {
				hasSkipBinding = true
				break
			}
		}
		if !hasSkipBinding {
			t.Fatalf("exercise %q has a skip button without data.skip binding in screen %q", unit.ID, unit.Screen)
		}
	}

	store := NewFileCourseStore(&CourseIndex{Courses: map[string]CourseIndexEntry{
		courseID: {Path: configDir, Active: true},
	}})
	rt, err := NewLearningRuntime(store, registry, NewMemoryMaterialRepository(nil), nil, courseID)
	if err != nil {
		t.Fatalf("create course runtime: %v", err)
	}

	graph := rt.Course.Course.TransitionGraph
	if graph == nil {
		t.Fatal("course transition_graph is missing")
	}
	if errs := graph.Validate(); len(errs) != 0 {
		t.Fatalf("invalid transition graph: %v", errs)
	}

	nodeByID := make(map[string]struct{ kind, unitRef string }, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodeByID[node.ID] = struct{ kind, unitRef string }{string(node.Kind), node.UnitRef}
	}
	actual := make(map[string]string)
	for _, tr := range graph.Transitions {
		if tr.Action != "skip" {
			continue
		}
		from, fromOK := nodeByID[tr.From]
		to, toOK := nodeByID[tr.To]
		if !fromOK || !toOK {
			t.Fatalf("skip transition %q references unknown node", tr.ID)
		}
		if from.kind != "unit" {
			t.Fatalf("skip transition %q starts at non-unit node %q", tr.ID, tr.From)
		}
		target := to.unitRef
		if to.kind == "terminal" {
			target = "finished"
		}
		if _, duplicate := actual[from.unitRef]; duplicate {
			t.Fatalf("multiple skip transitions from %q", from.unitRef)
		}
		actual[from.unitRef] = target
	}
	if len(actual) != len(want) {
		t.Fatalf("skip transition count = %d, want %d", len(actual), len(want))
	}
	for _, edge := range want {
		if got := actual[edge.from]; got != edge.to {
			t.Fatalf("authored skip edge %s -> %s, want %s", edge.from, got, edge.to)
		}
	}

	for i, edge := range want {
		current, err := rt.Course.CurrentUnit()
		if err != nil {
			t.Fatalf("step %d: read current unit: %v", i+1, err)
		}
		if current.ID != edge.from {
			t.Fatalf("step %d: current unit = %q, want %q", i+1, current.ID, edge.from)
		}

		result, err := rt.HandleAction(ActionSkip, ActionInput{})
		if err != nil {
			t.Fatalf("step %d (%s): skip failed: %v", i+1, edge.from, err)
		}
		if result.Action != ActionSkip {
			t.Fatalf("step %d: returned action = %q, want skip", i+1, result.Action)
		}

		if edge.to == "finished" {
			if rt.State != LearningStateFinished || !rt.Course.IsFinished() {
				t.Fatalf("final skip did not finish course: runtime=%q course=%q", rt.State, rt.Course.State)
			}
			continue
		}
		next, err := rt.Course.CurrentUnit()
		if err != nil {
			t.Fatalf("step %d: read next unit: %v", i+1, err)
		}
		if next.ID != edge.to {
			t.Fatalf("step %d: after skip opened %q, want %q", i+1, next.ID, edge.to)
		}
	}

	snapshot := rt.Progress.SnapshotWithFinished("q-slip", rt.Course.Course.Units, true)
	if snapshot.Skipped != len(want) {
		t.Fatalf("progress skipped count = %d, want %d", snapshot.Skipped, len(want))
	}
}

// TestExerciseNextRequiresEvaluationOrSkip prevents the generic Next button
// from silently completing an unanswered exercise. Explicit Skip remains valid.
func TestExerciseNextRequiresEvaluationOrSkip(t *testing.T) {
	const courseID = "dresses-topic-1-4_NEW"
	configDir, err := filepath.Abs("../courses/" + courseID + "/config")
	if err != nil {
		t.Fatal(err)
	}
	registryPath, err := filepath.Abs("../registry.json")
	if err != nil {
		t.Fatal(err)
	}
	registryData, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read registry: %v", err)
	}
	registry, err := LoadRegistry(registryData)
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	store := NewFileCourseStore(&CourseIndex{Courses: map[string]CourseIndexEntry{
		courseID: {Path: configDir, Active: true},
	}})
	rt, err := NewLearningRuntime(store, registry, NewMemoryMaterialRepository(nil), nil, courseID)
	if err != nil {
		t.Fatalf("create runtime: %v", err)
	}
	for i := 0; i < 4; i++ {
		if _, err := rt.HandleAction(ActionNext, ActionInput{}); err != nil {
			t.Fatalf("advance theory unit %d: %v", i+1, err)
		}
	}
	before, err := rt.Course.CurrentUnit()
	if err != nil {
		t.Fatal(err)
	}
	if before.Type != "exercise" {
		t.Fatalf("current unit %q has type %q, want exercise", before.ID, before.Type)
	}
	if _, err := rt.HandleAction(ActionNext, ActionInput{}); err == nil {
		t.Fatal("ActionNext unexpectedly advanced an unanswered exercise")
	}
	after, err := rt.Course.CurrentUnit()
	if err != nil {
		t.Fatal(err)
	}
	if after.ID != before.ID {
		t.Fatalf("unit changed after rejected next: %q -> %q", before.ID, after.ID)
	}
	if _, err := rt.HandleAction(ActionSkip, ActionInput{}); err != nil {
		t.Fatalf("explicit skip should remain available: %v", err)
	}
	next, err := rt.Course.CurrentUnit()
	if err != nil {
		t.Fatal(err)
	}
	if next.ID == before.ID {
		t.Fatalf("explicit skip did not leave exercise %q", before.ID)
	}
}
