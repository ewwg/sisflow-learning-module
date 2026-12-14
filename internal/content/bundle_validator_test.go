package content

import (
	"strings"
	"testing"

	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/rotation"
)

func validatorBundle() rotation.ContentBundle {
	levels := make([]mastery.EvidenceLevelDefinition, 5)
	for i := range levels {
		levels[i] = mastery.EvidenceLevelDefinition{Level: i + 1, Title: "Level", Description: "Description"}
	}
	concept := mastery.Concept{ID: "c1", Title: "Concept", Definition: mastery.ConceptDefinition{
		Version: "1.0.0", Description: "Description",
		Evidence:          []mastery.EvidenceDefinition{{ID: "e1", Title: "Evidence", Description: "Description", Levels: levels, Sufficiency: mastery.SufficiencyPolicy{Window: 4, MinSuccesses: 3}}},
		RequiredEvidence:  []mastery.RequiredEvidence{{EvidenceID: "e1", RequiredLevel: 2}},
		SuitableMechanics: []string{"m1"}, RequiredMechanics: []string{"m1"},
		MechanicCoverage: []mastery.MechanicCoverageRequirement{{MechanicID: "m1", MinValidAttempts: 2}},
	}}
	return rotation.ContentBundle{
		Concepts:     []mastery.Concept{concept},
		Mechanics:    []rotation.MechanicDefinition{{ID: "m1", Title: "Mechanic", PrimaryOperation: "recognize", Capabilities: []string{"recognize"}}},
		Capabilities: []rotation.MechanicCapability{{MechanicID: "m1", EvidenceID: "e1", MaxLevel: 5, EvaluationMode: "backend"}},
		Variants:     []rotation.Variant{{ID: "v1", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 2, Difficulty: 1, Version: "1.0.0", Status: "published"}},
	}
}

func hasIssue(issues []ValidationIssue, code, pathPart, messagePart string) bool {
	for _, issue := range issues {
		if issue.Code == code && strings.Contains(issue.Path, pathPart) && strings.Contains(issue.Message, messagePart) {
			return true
		}
	}
	return false
}

func TestValidateContentBundleAcceptsCoherentBundle(t *testing.T) {
	if issues := ValidateContentBundle(validatorBundle()); len(issues) != 0 {
		t.Fatalf("unexpected validation issues: %+v", issues)
	}
}

func TestValidateContentBundleSeparatesMissingContentAndCapability(t *testing.T) {
	missingContent := validatorBundle()
	missingContent.Variants[0].Status = "draft"
	if issues := ValidateContentBundle(missingContent); !hasIssue(issues, "ERROR_CONTENT_MISSING", "required_evidence", "no published Variant") {
		t.Fatalf("expected missing content issue, got %+v", issues)
	}
	missingCapability := validatorBundle()
	missingCapability.Capabilities = nil
	issues := ValidateContentBundle(missingCapability)
	if !hasIssue(issues, "ERROR_CAPABILITY_MISSING", "mechanic_id", "no capability") {
		t.Fatalf("expected missing capability issue, got %+v", issues)
	}
	if hasIssue(issues, "ERROR_CONTENT_MISSING", "required_evidence", "") {
		t.Fatalf("capability absence must not be classified as missing content: %+v", issues)
	}
}

func TestValidateContentBundleChecksTargetLevelAndMechanicSuitability(t *testing.T) {
	bundle := validatorBundle()
	bundle.Variants[0].TargetLevel = 6
	if issues := ValidateContentBundle(bundle); !hasIssue(issues, "ERROR_INVALID_TARGET_LEVEL", "target_level", "not defined") {
		t.Fatalf("expected invalid target level, got %+v", issues)
	}
	bundle = validatorBundle()
	bundle.Concepts[0].Definition.SuitableMechanics = nil
	if issues := ValidateContentBundle(bundle); !hasIssue(issues, "ERROR_REQUIRED_MECHANIC_UNSUPPORTED", "required_mechanics", "must exist and be suitable") {
		t.Fatalf("expected unsupported required mechanic, got %+v", issues)
	}
}

func TestValidateContentBundleDetectsReferencesDuplicatesAndCycles(t *testing.T) {
	bundle := validatorBundle()
	second := bundle.Concepts[0]
	second.ID = "c2"
	second.Definition.Prerequisites = []string{"c1"}
	bundle.Concepts[0].Definition.Prerequisites = []string{"c2"}
	bundle.Concepts = append(bundle.Concepts, second)
	bundle.Mechanics = append(bundle.Mechanics, bundle.Mechanics[0])
	bundle.Capabilities = append(bundle.Capabilities, bundle.Capabilities[0])
	bundle.Variants = append(bundle.Variants, bundle.Variants[0])
	issues := ValidateContentBundle(bundle)
	if !hasIssue(issues, "ERROR_PREREQUISITE_CYCLE", "concepts.c1", "cycle") || !hasIssue(issues, "ERROR_PREREQUISITE_CYCLE", "concepts.c2", "cycle") {
		t.Fatalf("expected both cycle nodes, got %+v", issues)
	}
	if !hasIssue(issues, "ERROR_INVALID_REFERENCE", "mechanics[1].id", "duplicate") || !hasIssue(issues, "ERROR_INVALID_REFERENCE", "capabilities[1]", "duplicate capability") || !hasIssue(issues, "ERROR_INVALID_REFERENCE", "variants[1].id", "duplicate") {
		t.Fatalf("expected duplicate reference issues, got %+v", issues)
	}
}

func TestValidateContentBundleAllowsForwardPrerequisiteReference(t *testing.T) {
	bundle := validatorBundle()
	bundle.Concepts[0].Definition.Prerequisites = []string{"c2"}
	second := bundle.Concepts[0]
	second.ID = "c2"
	second.Definition.Prerequisites = nil
	bundle.Concepts = append(bundle.Concepts, second)
	issues := ValidateContentBundle(bundle)
	if hasIssue(issues, "ERROR_INVALID_REFERENCE", "prerequisites", "unknown prerequisite") {
		t.Fatalf("valid forward prerequisite was rejected: %+v", issues)
	}
}
