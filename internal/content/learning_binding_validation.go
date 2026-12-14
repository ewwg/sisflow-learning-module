package content

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type learningVariant struct {
	ID             string `json:"id"`
	ConceptID      string `json:"concept_id"`
	MechanicID     string `json:"mechanic_id"`
	TargetEvidence string `json:"target_evidence"`
	TargetLevel    int    `json:"target_level"`
	Status         string `json:"status"`
	Payload        struct {
		CourseID   string `json:"course_id"`
		ExerciseID string `json:"exercise_id"`
	} `json:"payload"`
}

type learningCapability struct {
	MechanicID     string `json:"mechanic_id"`
	EvidenceID     string `json:"evidence_id"`
	MaxLevel       int    `json:"max_level"`
	EvaluationMode string `json:"evaluation_mode"`
}

type courseLearningEnvelope struct {
	Course struct {
		ID string `json:"id"`
	} `json:"course"`
	Exercises map[string]struct {
		ID       string `json:"id"`
		Learning *struct {
			ConceptID      string `json:"concept_id"`
			EvidenceID     string `json:"evidence_id"`
			VariantID      string `json:"variant_id"`
			TargetLevel    int    `json:"target_level"`
			MechanicID     string `json:"mechanic_id"`
			EvaluationMode string `json:"evaluation_mode"`
		} `json:"learning"`
	} `json:"exercises"`
}

// ValidateLearningBindings checks the authored course-to-Concept/Evidence/Variant
// links against the canonical catalog. It is intentionally a startup/content
// validation step; it does not infer learning metadata from legacy exercise fields.
func ValidateLearningBindings(contentRoot, courseConfigPath string) error {
	entries, err := os.ReadDir(contentRoot)
	if err != nil {
		return fmt.Errorf("read learning content directory %q: %w", contentRoot, err)
	}
	concepts := map[string]map[string]struct{}{}
	catalog := map[string]learningVariant{}
	capabilities := map[string]learningCapability{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		path := filepath.Join(contentRoot, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var raw struct {
			Concepts []struct {
				ID         string `json:"id"`
				Definition struct {
					Evidence []struct {
						ID string `json:"id"`
					} `json:"evidence"`
				} `json:"definition"`
			} `json:"concepts"`
			Variants     []learningVariant    `json:"variants"`
			Capabilities []learningCapability `json:"capabilities"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("decode learning catalog %q: %w", path, err)
		}
		for _, c := range raw.Concepts {
			ids := map[string]struct{}{}
			for _, e := range c.Definition.Evidence {
				ids[e.ID] = struct{}{}
			}
			concepts[c.ID] = ids
		}
		for _, v := range raw.Variants {
			catalog[v.ID] = v
		}
		for _, capability := range raw.Capabilities {
			key := capability.MechanicID + "\x00" + capability.EvidenceID
			if _, exists := capabilities[key]; exists {
				return fmt.Errorf("learning content %q has duplicate capability for mechanic %q and evidence %q", path, capability.MechanicID, capability.EvidenceID)
			}
			capabilities[key] = capability
		}
	}
	data, err := os.ReadFile(courseConfigPath)
	if err != nil {
		return fmt.Errorf("read course config %q: %w", courseConfigPath, err)
	}
	var course courseLearningEnvelope
	if err := json.Unmarshal(data, &course); err != nil {
		return fmt.Errorf("decode course config %q: %w", courseConfigPath, err)
	}
	if strings.TrimSpace(course.Course.ID) == "" {
		return fmt.Errorf("course config %q has no course.id", courseConfigPath)
	}
	seenVariants := map[string]bool{}
	for key, ex := range course.Exercises {
		if ex.Learning == nil {
			continue
		}
		b := ex.Learning
		exerciseID := ex.ID
		if exerciseID == "" {
			exerciseID = key
		}
		if b.ConceptID == "" || b.EvidenceID == "" || b.VariantID == "" || b.TargetLevel < 1 || b.MechanicID == "" {
			return fmt.Errorf("course %q exercise %q has incomplete learning binding", course.Course.ID, exerciseID)
		}
		if b.EvaluationMode != "backend" && b.EvaluationMode != "client" && b.EvaluationMode != "hybrid" {
			return fmt.Errorf("course %q exercise %q has invalid learning evaluation_mode %q", course.Course.ID, exerciseID, b.EvaluationMode)
		}
		evidence, ok := concepts[b.ConceptID]
		if !ok {
			return fmt.Errorf("course %q exercise %q references unknown Concept %q", course.Course.ID, exerciseID, b.ConceptID)
		}
		if _, ok := evidence[b.EvidenceID]; !ok {
			return fmt.Errorf("course %q exercise %q references unknown Evidence %q", course.Course.ID, exerciseID, b.EvidenceID)
		}
		v, ok := catalog[b.VariantID]
		if !ok {
			return fmt.Errorf("course %q exercise %q references unknown Variant %q", course.Course.ID, exerciseID, b.VariantID)
		}
		variant := v
		if variant.Status != "published" || variant.ConceptID != b.ConceptID || variant.TargetEvidence != b.EvidenceID || variant.TargetLevel != b.TargetLevel || variant.MechanicID != b.MechanicID || variant.Payload.CourseID != course.Course.ID || variant.Payload.ExerciseID != exerciseID {
			return fmt.Errorf("course %q exercise %q learning binding does not match published Variant %q", course.Course.ID, exerciseID, b.VariantID)
		}
		capability, ok := capabilities[b.MechanicID+"\x00"+b.EvidenceID]
		if !ok || capability.MaxLevel < b.TargetLevel {
			return fmt.Errorf("course %q exercise %q has no MechanicCapability for mechanic %q and evidence %q at level %d", course.Course.ID, exerciseID, b.MechanicID, b.EvidenceID, b.TargetLevel)
		}
		if capability.EvaluationMode != b.EvaluationMode {
			return fmt.Errorf("course %q exercise %q evaluation_mode %q does not match MechanicCapability mode %q", course.Course.ID, exerciseID, b.EvaluationMode, capability.EvaluationMode)
		}
		if seenVariants[b.VariantID] {
			return fmt.Errorf("course %q binds Variant %q more than once", course.Course.ID, b.VariantID)
		}
		seenVariants[b.VariantID] = true
	}
	for id, variant := range catalog {
		if variant.Status == "published" && variant.Payload.CourseID == course.Course.ID && !seenVariants[id] {
			return fmt.Errorf("published Variant %q targets course %q but has no matching exercise learning binding", id, course.Course.ID)
		}
	}
	return nil
}
