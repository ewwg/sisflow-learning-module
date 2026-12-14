package content

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/rotation"
)

// LoadAdaptiveBundles loads the authoritative Concept/Mechanic/Capability/
// Variant definitions used by Go adaptive selection. Each Concept receives a
// scoped bundle so selection cannot cross Concept boundaries.
func LoadAdaptiveBundles(root string) (map[string]rotation.ContentBundle, error) {
	validatedConcepts, err := LoadMasteryConcepts(root)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read adaptive content directory %q: %w", root, err)
	}
	result := make(map[string]rotation.ContentBundle, len(validatedConcepts))
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read adaptive content %q: %w", path, err)
		}
		if issues := ValidateContentBundleJSON(data); len(issues) > 0 {
			return nil, fmt.Errorf("invalid adaptive content %q: %s: %s at %s", path, issues[0].Code, issues[0].Message, issues[0].Path)
		}
		var source rotation.ContentBundle
		if err := json.Unmarshal(data, &source); err != nil {
			return nil, fmt.Errorf("decode adaptive content %q: %w", path, err)
		}
		if issues := ValidateContentBundle(source); len(issues) > 0 {
			return nil, fmt.Errorf("invalid adaptive content %q: %s: %s at %s", path, issues[0].Code, issues[0].Message, issues[0].Path)
		}
		for _, concept := range source.Concepts {
			if _, exists := result[concept.ID]; exists {
				return nil, fmt.Errorf("duplicate adaptive Concept %q in %q", concept.ID, path)
			}
			validated, exists := validatedConcepts[concept.ID]
			if !exists {
				return nil, fmt.Errorf("adaptive content %q contains unvalidated Concept %q", path, concept.ID)
			}
			evidenceIDs := make(map[string]bool, len(validated.Definition.Evidence))
			for _, evidence := range validated.Definition.Evidence {
				evidenceIDs[evidence.ID] = true
			}
			bundle := rotation.ContentBundle{Concepts: []mastery.Concept{validated}, Mechanics: append([]rotation.MechanicDefinition(nil), source.Mechanics...)}
			for _, capability := range source.Capabilities {
				if evidenceIDs[capability.EvidenceID] {
					bundle.Capabilities = append(bundle.Capabilities, capability)
				}
			}
			for _, variant := range source.Variants {
				if variant.ConceptID == concept.ID {
					bundle.Variants = append(bundle.Variants, variant)
				}
			}
			result[concept.ID] = bundle
		}
	}
	if len(result) != len(validatedConcepts) {
		return nil, fmt.Errorf("adaptive content bundles cover %d of %d validated Concepts", len(result), len(validatedConcepts))
	}
	return result, nil
}
