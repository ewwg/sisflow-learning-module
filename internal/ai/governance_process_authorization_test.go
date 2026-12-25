package ai

import "testing"

func TestGovernanceResourceMatches(t *testing.T) {
	tests := []struct {
		pattern  string
		resource string
		want     bool
	}{
		{pattern: "*", resource: "assignment.123", want: true},
		{pattern: "assignment.*", resource: "assignment.123", want: true},
		{pattern: "workflow.*", resource: "assignment.123", want: false},
		{pattern: "department.methodology", resource: "department.methodology", want: true},
		{pattern: "department.*", resource: "department.methodology", want: true},
		{pattern: "owner", resource: "owner", want: true},
		{pattern: "owner", resource: "workflow.owner", want: false},
	}
	for _, tt := range tests {
		if got := governanceResourceMatches(tt.pattern, tt.resource); got != tt.want {
			t.Errorf("governanceResourceMatches(%q, %q) = %v, want %v", tt.pattern, tt.resource, got, tt.want)
		}
	}
}
