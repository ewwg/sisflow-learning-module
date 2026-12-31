package content

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sisflow/learning-module/learning/mastery"
)

func catalogConcept(id string) mastery.Concept {
	levels := make([]mastery.EvidenceLevelDefinition, 5)
	for i := range levels {
		levels[i] = mastery.EvidenceLevelDefinition{Level: i + 1, Title: "Level", Description: "Description"}
	}
	return mastery.Concept{ID: id, Title: "Concept", Definition: mastery.ConceptDefinition{
		Version: "1", Description: "Definition",
		Evidence:          []mastery.EvidenceDefinition{{ID: "evidence", Title: "Evidence", Description: "Evidence", Levels: levels, Sufficiency: mastery.SufficiencyPolicy{Window: 2, MinSuccesses: 1}}},
		RequiredEvidence:  []mastery.RequiredEvidence{{EvidenceID: "evidence", RequiredLevel: 1}},
		SuitableMechanics: []string{"single_choice"},
	}}
}

func writeCatalogFile(t *testing.T, dir, name string, concepts []mastery.Concept) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"concepts": concepts})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMasteryConcepts(t *testing.T) {
	dir := t.TempDir()
	writeCatalogFile(t, dir, "concepts.json", []mastery.Concept{catalogConcept("concept-a")})
	if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{"version":"1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadMasteryConcepts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["concept-a"].ID != "concept-a" {
		t.Fatalf("unexpected Concept catalog: %#v", got)
	}
}

func TestLoadMasteryConceptsRejectsDuplicateIDs(t *testing.T) {
	dir := t.TempDir()
	writeCatalogFile(t, dir, "one.json", []mastery.Concept{catalogConcept("concept-a")})
	writeCatalogFile(t, dir, "two.json", []mastery.Concept{catalogConcept("concept-a")})
	if _, err := LoadMasteryConcepts(dir); err == nil {
		t.Fatal("expected duplicate Concept ID to be rejected")
	}
}

func TestDressesCourseLearningBindingsResolveAgainstPublishedCatalog(t *testing.T) {
	contentDir := "../../learning/content"
	coursePath := "../../learning/courses/dresses-topic-1-4_NEW/config/default.json"
	if err := ValidateLearningBindings(contentDir, coursePath); err != nil {
		t.Fatalf("dresses course learning bindings are invalid: %v", err)
	}
	bundles, err := LoadAdaptiveBundles(contentDir)
	if err != nil {
		t.Fatalf("load adaptive content bundles: %v", err)
	}
	bundle, ok := bundles["dress_recognition_and_description"]
	if !ok {
		t.Fatal("dresses Concept is missing from adaptive content bundles")
	}
	if len(bundle.Concepts) != 1 || len(bundle.Concepts[0].Definition.Evidence) != 6 || len(bundle.Capabilities) != 6 || len(bundle.Variants) != 6 {
		t.Fatalf("unexpected dresses adaptive bundle sizes: concepts=%d capabilities=%d variants=%d", len(bundle.Concepts), len(bundle.Capabilities), len(bundle.Variants))
	}
	for _, variant := range bundle.Variants {
		if variant.TargetLevel == variant.Difficulty {
			t.Fatalf("Variant %q violates the Content Contract: difficulty must differ from target_level", variant.ID)
		}
	}
}

func TestValidateLearningBindingsAcceptsMatchingPublishedVariant(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	courseDir := filepath.Join(root, "course")
	if err := os.MkdirAll(contentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(courseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog := `{"concepts":[{"id":"concept-a","definition":{"evidence":[{"id":"evidence-a"}]}}],"capabilities":[{"mechanic_id":"single_choice","evidence_id":"evidence-a","max_level":1,"evaluation_mode":"backend"}],"variants":[{"id":"variant-a","concept_id":"concept-a","mechanic_id":"single_choice","target_evidence":"evidence-a","target_level":1,"status":"published","payload":{"course_id":"course-a","exercise_id":"exercise-a"}}]}`
	if err := os.WriteFile(filepath.Join(contentDir, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	course := `{"course":{"id":"course-a"},"exercises":{"exercise-a":{"id":"exercise-a","learning":{"concept_id":"concept-a","evidence_id":"evidence-a","variant_id":"variant-a","target_level":1,"mechanic_id":"single_choice","evaluation_mode":"backend"}}}}`
	coursePath := filepath.Join(courseDir, "default.json")
	if err := os.WriteFile(coursePath, []byte(course), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLearningBindings(contentDir, coursePath); err != nil {
		t.Fatalf("expected matching binding, got %v", err)
	}
}

func TestValidateLearningBindingsRejectsVariantMismatch(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	courseDir := filepath.Join(root, "course")
	if err := os.MkdirAll(contentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(courseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog := `{"concepts":[{"id":"concept-a","definition":{"evidence":[{"id":"evidence-a"}]}}],"capabilities":[{"mechanic_id":"single_choice","evidence_id":"evidence-a","max_level":1,"evaluation_mode":"backend"}],"variants":[{"id":"variant-a","concept_id":"concept-a","mechanic_id":"single_choice","target_evidence":"evidence-a","target_level":1,"status":"published","payload":{"course_id":"course-a","exercise_id":"exercise-a"}}]}`
	if err := os.WriteFile(filepath.Join(contentDir, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	course := `{"course":{"id":"course-a"},"exercises":{"exercise-a":{"id":"exercise-a","learning":{"concept_id":"concept-a","evidence_id":"evidence-a","variant_id":"variant-a","target_level":2,"mechanic_id":"single_choice","evaluation_mode":"backend"}}}}`
	coursePath := filepath.Join(courseDir, "default.json")
	if err := os.WriteFile(coursePath, []byte(course), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLearningBindings(contentDir, coursePath); err == nil {
		t.Fatal("expected mismatched target level to be rejected")
	}
}

func TestLoadAdaptiveBundlesScopesVariantsAndCapabilitiesByConcept(t *testing.T) {
	dir := t.TempDir()
	concept := catalogConcept("concept-a")
	bundle := map[string]any{
		"concepts":     []mastery.Concept{concept},
		"mechanics":    []map[string]any{{"id": "single_choice", "title": "Single choice", "primary_operation": "recognize", "capabilities": []string{"recognize"}}},
		"capabilities": []map[string]any{{"mechanic_id": "single_choice", "evidence_id": "evidence", "max_level": 1, "evaluation_mode": "backend"}},
		"variants":     []map[string]any{{"id": "variant-a", "concept_id": "concept-a", "mechanic_id": "single_choice", "target_evidence": "evidence", "target_level": 1, "difficulty": 1, "payload": map[string]any{}, "version": "1.0", "status": "published"}},
	}
	data, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bundle.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadAdaptiveBundles(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, ok := got["concept-a"]
	if !ok {
		t.Fatalf("adaptive bundle missing Concept: %#v", got)
	}
	if len(loaded.Concepts) != 1 || len(loaded.Mechanics) != 1 || len(loaded.Capabilities) != 1 || len(loaded.Variants) != 1 {
		t.Fatalf("unexpected scoped bundle: %#v", loaded)
	}
}

func TestLoadAdaptiveBundlesLoadsFirstPublishedConcept(t *testing.T) {
	bundles, err := LoadAdaptiveBundles("../../learning/content")
	if err != nil {
		t.Fatal(err)
	}
	bundle, ok := bundles["skirt_silhouette_identification"]
	if !ok {
		t.Fatal("first Concept is missing from adaptive content catalog")
	}
	if len(bundle.Concepts) != 1 || len(bundle.Concepts[0].Definition.Evidence) != 2 || len(bundle.Variants) != 4 || len(bundle.Capabilities) != 2 {
		t.Fatalf("unexpected first Concept adaptive bundle: %#v", bundle)
	}

	variantLevels := make(map[string]int, len(bundle.Variants))
	for _, variant := range bundle.Variants {
		variantLevels[variant.ID] = variant.TargetLevel
	}
	for id, level := range map[string]int{
		"ex-a-line":          1,
		"ex-straight":        1,
		"ex-a-line-level2":   2,
		"ex-straight-level2": 2,
	} {
		if got := variantLevels[id]; got != level {
			t.Errorf("variant %q target level = %d, want %d", id, got, level)
		}
	}

	capabilityLevels := make(map[string]int, len(bundle.Capabilities))
	for _, capability := range bundle.Capabilities {
		capabilityLevels[capability.EvidenceID] = capability.MaxLevel
	}
	for _, evidenceID := range []string{"identify_a_line_silhouette", "identify_straight_silhouette"} {
		if got := capabilityLevels[evidenceID]; got != 2 {
			t.Errorf("MechanicCapability for %q max_level = %d, want 2", evidenceID, got)
		}
	}
}

func TestValidateLearningBindingsRejectsEvaluationModeMismatch(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	courseDir := filepath.Join(root, "course")
	if err := os.MkdirAll(contentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(courseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog := `{"concepts":[{"id":"concept-a","definition":{"evidence":[{"id":"evidence-a"}]}}],"capabilities":[{"mechanic_id":"single_choice","evidence_id":"evidence-a","max_level":1,"evaluation_mode":"client"}],"variants":[{"id":"variant-a","concept_id":"concept-a","mechanic_id":"single_choice","target_evidence":"evidence-a","target_level":1,"status":"published","payload":{"course_id":"course-a","exercise_id":"exercise-a"}}]}`
	if err := os.WriteFile(filepath.Join(contentDir, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	course := `{"course":{"id":"course-a"},"exercises":{"exercise-a":{"id":"exercise-a","learning":{"concept_id":"concept-a","evidence_id":"evidence-a","variant_id":"variant-a","target_level":1,"mechanic_id":"single_choice","evaluation_mode":"backend"}}}}`
	coursePath := filepath.Join(courseDir, "default.json")
	if err := os.WriteFile(coursePath, []byte(course), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLearningBindings(contentDir, coursePath); err == nil {
		t.Fatal("expected course evaluation_mode to match the canonical MechanicCapability")
	}
}

func TestValidateLearningBindingsRejectsMissingOrInsufficientCapability(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	courseDir := filepath.Join(root, "course")
	if err := os.MkdirAll(contentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(courseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog := `{"concepts":[{"id":"concept-a","definition":{"evidence":[{"id":"evidence-a"}]}}],"capabilities":[{"mechanic_id":"single_choice","evidence_id":"evidence-a","max_level":1,"evaluation_mode":"backend"}],"variants":[{"id":"variant-a","concept_id":"concept-a","mechanic_id":"single_choice","target_evidence":"evidence-a","target_level":2,"status":"published","payload":{"course_id":"course-a","exercise_id":"exercise-a"}}]}`
	if err := os.WriteFile(filepath.Join(contentDir, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	course := `{"course":{"id":"course-a"},"exercises":{"exercise-a":{"id":"exercise-a","learning":{"concept_id":"concept-a","evidence_id":"evidence-a","variant_id":"variant-a","target_level":2,"mechanic_id":"single_choice","evaluation_mode":"backend"}}}}`
	coursePath := filepath.Join(courseDir, "default.json")
	if err := os.WriteFile(coursePath, []byte(course), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLearningBindings(contentDir, coursePath); err == nil {
		t.Fatal("expected capability max_level below target_level to be rejected")
	}
}

func TestValidateLearningBindingsAcceptsCurrentSkirtSilhouetteCourse(t *testing.T) {
	if err := ValidateLearningBindings("../../learning/content", "../../learning/courses/skirt-silhouette-mvp/config/default.json"); err != nil {
		t.Fatalf("current skirt silhouette course has an invalid learning binding: %v", err)
	}
}
