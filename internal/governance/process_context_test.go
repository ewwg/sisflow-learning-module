package governance

import "testing"

func TestValidateProcessContextInput(t *testing.T) {
	tests := []struct {
		name    string
		input   map[string]any
		wantErr bool
	}{
		{name: "ordinary context", input: map[string]any{"request": "review this order"}},
		{name: "nested approved decision", input: map[string]any{"analysis": map[string]any{"approved": true}}, wantErr: true},
		{name: "flat approved decision", input: map[string]any{"analysis.approved": true}, wantErr: true},
		{name: "analysis namespace replacement", input: map[string]any{"analysis": map[string]any{"notes": "text"}}, wantErr: true},
		{name: "nil context", input: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateProcessContextInput(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error=%v, wantErr=%t", err, tt.wantErr)
			}
		})
	}
}
