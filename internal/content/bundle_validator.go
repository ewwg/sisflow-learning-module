package content

import (
	"fmt"
	"sort"

	"github.com/sisflow/learning-module/learning/rotation"
)

// ValidationIssue is a stable, machine-readable Content Contract validation
// result. Paths intentionally match the former @sisflow/validator paths.
type ValidationIssue struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidateContentBundle validates relationships between Concepts, Evidence,
// Mechanics, Capabilities and Variants. Structural field validation remains
// the responsibility of the Go content decoders; this function validates the
// cross-entity rules formerly implemented by packages/validator.
func ValidateContentBundle(bundle rotation.ContentBundle) []ValidationIssue {
	var issues []ValidationIssue
	add := func(code, path, message string) {
		issues = append(issues, ValidationIssue{Code: code, Path: path, Message: message})
	}
	concepts := make(map[string]struct{}, len(bundle.Concepts))
	mechanics := make(map[string]struct{}, len(bundle.Mechanics))
	capabilities := make(map[string]rotation.MechanicCapability, len(bundle.Capabilities))
	evidenceOwners := make(map[string]string)
	variantIDs := make(map[string]struct{}, len(bundle.Variants))
	pairKey := func(mechanicID, evidenceID string) string { return mechanicID + "\x00" + evidenceID }

	for i, concept := range bundle.Concepts {
		if _, exists := concepts[concept.ID]; exists {
			add("ERROR_INVALID_REFERENCE", fmt.Sprintf("concepts[%d].id", i), fmt.Sprintf("duplicate concept id: %s", concept.ID))
		} else {
			concepts[concept.ID] = struct{}{}
		}
		for j, evidence := range concept.Definition.Evidence {
			if owner, exists := evidenceOwners[evidence.ID]; exists {
				add("ERROR_INVALID_REFERENCE", fmt.Sprintf("concepts[%d].definition.evidence[%d].id", i, j), fmt.Sprintf("evidence id %s is ambiguous; already owned by concept %s", evidence.ID, owner))
			} else {
				evidenceOwners[evidence.ID] = concept.ID
			}
		}
	}
	for i, mechanic := range bundle.Mechanics {
		if _, exists := mechanics[mechanic.ID]; exists {
			add("ERROR_INVALID_REFERENCE", fmt.Sprintf("mechanics[%d].id", i), fmt.Sprintf("duplicate mechanic id: %s", mechanic.ID))
		} else {
			mechanics[mechanic.ID] = struct{}{}
		}
	}
	for i, capability := range bundle.Capabilities {
		key := pairKey(capability.MechanicID, capability.EvidenceID)
		if _, exists := capabilities[key]; exists {
			add("ERROR_INVALID_REFERENCE", fmt.Sprintf("capabilities[%d]", i), fmt.Sprintf("duplicate capability for mechanic %s and evidence %s", capability.MechanicID, capability.EvidenceID))
		} else {
			capabilities[key] = capability
		}
		if _, exists := mechanics[capability.MechanicID]; !exists {
			add("ERROR_INVALID_REFERENCE", fmt.Sprintf("capabilities[%d].mechanic_id", i), fmt.Sprintf("unknown mechanic: %s", capability.MechanicID))
		}
		if _, exists := evidenceOwners[capability.EvidenceID]; !exists {
			add("ERROR_INVALID_REFERENCE", fmt.Sprintf("capabilities[%d].evidence_id", i), fmt.Sprintf("unknown evidence: %s", capability.EvidenceID))
		}
	}

	prerequisites := make(map[string][]string, len(bundle.Concepts))
	for i, concept := range bundle.Concepts {
		base := fmt.Sprintf("concepts[%d]", i)
		prerequisites[concept.ID] = concept.Definition.Prerequisites
		for j, mechanicID := range concept.Definition.SuitableMechanics {
			if _, exists := mechanics[mechanicID]; !exists {
				add("ERROR_INVALID_REFERENCE", fmt.Sprintf("%s.definition.suitable_mechanics[%d]", base, j), fmt.Sprintf("unknown mechanic: %s", mechanicID))
			}
		}
		for j, mechanicID := range concept.Definition.RequiredMechanics {
			_, exists := mechanics[mechanicID]
			if !exists || !containsString(concept.Definition.SuitableMechanics, mechanicID) {
				add("ERROR_REQUIRED_MECHANIC_UNSUPPORTED", fmt.Sprintf("%s.definition.required_mechanics[%d]", base, j), fmt.Sprintf("required mechanic %s must exist and be suitable for this concept", mechanicID))
			}
		}
		for j, requirement := range concept.Definition.MechanicCoverage {
			if _, exists := mechanics[requirement.MechanicID]; !exists {
				add("ERROR_INVALID_REFERENCE", fmt.Sprintf("%s.definition.mechanic_coverage[%d].mechanic_id", base, j), fmt.Sprintf("unknown mechanic: %s", requirement.MechanicID))
			} else if !containsString(concept.Definition.SuitableMechanics, requirement.MechanicID) {
				add("ERROR_REQUIRED_MECHANIC_UNSUPPORTED", fmt.Sprintf("%s.definition.mechanic_coverage[%d].mechanic_id", base, j), fmt.Sprintf("coverage mechanic %s is not suitable for this concept", requirement.MechanicID))
			}
		}
	}
	// Prerequisite references are checked after indexing all Concepts, so valid
	// forward references are accepted (unlike the former TS iteration-order bug).
	for i, concept := range bundle.Concepts {
		for j, prerequisiteID := range concept.Definition.Prerequisites {
			if _, exists := concepts[prerequisiteID]; !exists {
				add("ERROR_INVALID_REFERENCE", fmt.Sprintf("concepts[%d].definition.prerequisites[%d]", i, j), fmt.Sprintf("unknown prerequisite concept: %s", prerequisiteID))
			}
		}
	}

	// Detect every Concept participating in a directed prerequisite cycle.
	visiting, visited, cycleNodes := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var visit func(string, []string)
	visit = func(id string, stack []string) {
		if visiting[id] {
			start := 0
			for i, node := range stack {
				if node == id {
					start = i
					break
				}
			}
			for _, node := range stack[start:] {
				cycleNodes[node] = true
			}
			cycleNodes[id] = true
			return
		}
		if visited[id] {
			return
		}
		visiting[id] = true
		next := append(append([]string(nil), stack...), id)
		for _, prerequisiteID := range prerequisites[id] {
			if _, exists := prerequisites[prerequisiteID]; exists {
				visit(prerequisiteID, next)
			}
		}
		delete(visiting, id)
		visited[id] = true
	}
	for id := range prerequisites {
		visit(id, nil)
	}
	cycleIDs := make([]string, 0, len(cycleNodes))
	for id := range cycleNodes {
		cycleIDs = append(cycleIDs, id)
	}
	sort.Strings(cycleIDs)
	for _, id := range cycleIDs {
		add("ERROR_PREREQUISITE_CYCLE", fmt.Sprintf("concepts.%s.definition.prerequisites", id), fmt.Sprintf("prerequisite cycle includes concept %s", id))
	}

	for i, concept := range bundle.Concepts {
		for j, required := range concept.Definition.RequiredEvidence {
			published := false
			for _, variant := range bundle.Variants {
				if variant.Status == "published" && variant.ConceptID == concept.ID && variant.TargetEvidence == required.EvidenceID && variant.TargetLevel >= required.RequiredLevel {
					published = true
					break
				}
			}
			if !published {
				add("ERROR_CONTENT_MISSING", fmt.Sprintf("concepts[%d].definition.required_evidence[%d]", i, j), fmt.Sprintf("no published Variant for required evidence %s in concept %s at required level %d or higher", required.EvidenceID, concept.ID, required.RequiredLevel))
			}
		}
		for j, mechanicID := range concept.Definition.RequiredMechanics {
			published := false
			for _, variant := range bundle.Variants {
				if variant.Status == "published" && variant.ConceptID == concept.ID && variant.MechanicID == mechanicID {
					published = true
					break
				}
			}
			if !published {
				add("ERROR_CONTENT_MISSING", fmt.Sprintf("concepts[%d].definition.required_mechanics[%d]", i, j), fmt.Sprintf("no published Variant for required mechanic %s in concept %s", mechanicID, concept.ID))
			}
		}
	}

	conceptByID := make(map[string]int, len(bundle.Concepts))
	for i, concept := range bundle.Concepts {
		if _, exists := conceptByID[concept.ID]; !exists {
			conceptByID[concept.ID] = i
		}
	}
	for i, variant := range bundle.Variants {
		base := fmt.Sprintf("variants[%d]", i)
		if _, exists := variantIDs[variant.ID]; exists {
			add("ERROR_INVALID_REFERENCE", base+".id", fmt.Sprintf("duplicate variant id: %s", variant.ID))
		}
		variantIDs[variant.ID] = struct{}{}
		conceptIndex, exists := conceptByID[variant.ConceptID]
		if !exists {
			add("ERROR_INVALID_REFERENCE", base+".concept_id", fmt.Sprintf("unknown concept: %s", variant.ConceptID))
			continue
		}
		concept := bundle.Concepts[conceptIndex]
		var evidenceFound bool
		for _, evidence := range concept.Definition.Evidence {
			if evidence.ID == variant.TargetEvidence {
				evidenceFound = true
				levelFound := false
				for _, level := range evidence.Levels {
					if level.Level == variant.TargetLevel {
						levelFound = true
						break
					}
				}
				if !levelFound {
					add("ERROR_INVALID_TARGET_LEVEL", base+".target_level", fmt.Sprintf("target level %d is not defined by evidence %s", variant.TargetLevel, variant.TargetEvidence))
				}
				break
			}
		}
		if !evidenceFound {
			add("ERROR_INVALID_REFERENCE", base+".target_evidence", fmt.Sprintf("evidence %s does not belong to concept %s", variant.TargetEvidence, variant.ConceptID))
			continue
		}
		if _, exists := mechanics[variant.MechanicID]; !exists {
			add("ERROR_INVALID_REFERENCE", base+".mechanic_id", fmt.Sprintf("unknown mechanic: %s", variant.MechanicID))
		} else if !containsString(concept.Definition.SuitableMechanics, variant.MechanicID) {
			add("ERROR_REQUIRED_MECHANIC_UNSUPPORTED", base+".mechanic_id", fmt.Sprintf("mechanic %s is not suitable for concept %s", variant.MechanicID, variant.ConceptID))
		}
		if variant.Status == "published" {
			capability, exists := capabilities[pairKey(variant.MechanicID, variant.TargetEvidence)]
			if !exists || capability.MaxLevel < variant.TargetLevel {
				message := fmt.Sprintf("mechanic %s has no capability for evidence %s", variant.MechanicID, variant.TargetEvidence)
				if exists {
					message = fmt.Sprintf("mechanic %s supports evidence %s only through level %d, below target %d", variant.MechanicID, variant.TargetEvidence, capability.MaxLevel, variant.TargetLevel)
				}
				add("ERROR_CAPABILITY_MISSING", base+".mechanic_id", message)
			}
		}
	}
	return issues
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
