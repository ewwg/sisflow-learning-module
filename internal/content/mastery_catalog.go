package content

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sisflow/learning-module/learning/mastery"
)

type masteryContentFile struct {
	Concepts []mastery.Concept `json:"concepts"`
}

// LoadMasteryConcepts loads the Concept definitions from the existing learning
// content JSON files. Other content files without a top-level "concepts"
// field are ignored; duplicate Concept IDs are rejected.
func LoadMasteryConcepts(root string) (map[string]mastery.Concept, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read learning content directory %q: %w", root, err)
	}
	concepts := make(map[string]mastery.Concept)
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read learning content %q: %w", path, err)
		}
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(data, &envelope); err != nil {
			return nil, fmt.Errorf("decode learning content %q: %w", path, err)
		}
		rawConcepts, ok := envelope["concepts"]
		if !ok {
			continue
		}
		var file masteryContentFile
		if err := json.Unmarshal(rawConcepts, &file.Concepts); err != nil {
			return nil, fmt.Errorf("decode Concepts in %q: %w", path, err)
		}
		for _, concept := range file.Concepts {
			if strings.TrimSpace(concept.ID) == "" {
				return nil, fmt.Errorf("content %q contains a Concept without an ID", path)
			}
			if _, exists := concepts[concept.ID]; exists {
				return nil, fmt.Errorf("duplicate Concept ID %q in %q", concept.ID, path)
			}
			if _, err := mastery.CreateInitialConceptState(concept, "2000-01-01T00:00:00Z"); err != nil {
				return nil, fmt.Errorf("invalid Concept %q in %q: %w", concept.ID, path, err)
			}
			concepts[concept.ID] = concept
		}
	}
	return concepts, nil
}
