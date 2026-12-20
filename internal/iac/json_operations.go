package iac

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

// JSONOperationSource loads the declarative operation registry from JSON.
// It is available as the migration target; production continues to use the
// GovernanceCommandRegistrySource until the registry is explicitly migrated.
type JSONOperationSource struct {
	operations []Operation
}

type operationRegistryDocument struct {
	SchemaVersion int         `json:"schema_version"`
	Operations    []Operation `json:"operations"`
}

func NewJSONOperationSource(reader io.Reader) (*JSONOperationSource, error) {
	if reader == nil {
		return nil, fmt.Errorf("operation registry JSON reader is required")
	}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var document operationRegistryDocument
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("decode operation registry JSON: %w", err)
	}
	if document.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported operation registry schema_version %d", document.SchemaVersion)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(document.Operations))
	for _, operation := range document.Operations {
		if !validIdentifier(operation.ID) || operation.Description == "" {
			return nil, fmt.Errorf("operation registry contains invalid operation %q", operation.ID)
		}
		if seen[operation.ID] {
			return nil, fmt.Errorf("operation registry contains duplicate operation %q", operation.ID)
		}
		seen[operation.ID] = true
		if operation.Source == "" {
			operation.Source = "json_operation_registry"
		}
	}
	sort.Slice(document.Operations, func(i, j int) bool {
		return document.Operations[i].ID < document.Operations[j].ID
	})
	return &JSONOperationSource{operations: document.Operations}, nil
}

func (s *JSONOperationSource) ListOperations() ([]Operation, error) {
	if s == nil {
		return nil, fmt.Errorf("JSON operation registry is nil")
	}
	return append([]Operation(nil), s.operations...), nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("operation registry contains multiple JSON values")
		}
		return fmt.Errorf("operation registry trailing data: %w", err)
	}
	return nil
}
