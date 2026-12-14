package learningstore

import (
	"encoding/json"
	"testing"
)

func TestValidateObject(t *testing.T) {
	tests := []struct {
		name, id string
		payload  json.RawMessage
		wantErr  bool
	}{
		{name: "valid object", id: "concept-1", payload: json.RawMessage(`{"concept_id":"concept-1"}`)},
		{name: "empty id", id: " ", payload: json.RawMessage(`{"ok":true}`), wantErr: true},
		{name: "array", id: "concept-1", payload: json.RawMessage(`[]`), wantErr: true},
		{name: "scalar", id: "concept-1", payload: json.RawMessage(`null`), wantErr: true},
		{name: "invalid json", id: "concept-1", payload: json.RawMessage(`{`), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateObject(tt.id, "concept_id", tt.payload)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateObject() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
