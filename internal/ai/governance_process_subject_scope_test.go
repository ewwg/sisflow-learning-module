package ai

import "testing"

func TestGovernanceSubjectRoleResourceUsesOperationAuthorityDomain(t *testing.T) {
	tests := []struct {
		name       string
		operation  string
		workflowID string
		want       string
	}{
		{name: "assignment operation", operation: "assignment.create", workflowID: "management-assignment-lifecycle", want: "assignment.*"},
		{name: "assignment lifecycle operation", operation: "assignment.review_result", workflowID: "management-assignment-lifecycle", want: "assignment.*"},
		{name: "directive operation", operation: "directive.issue", workflowID: "management-assignment-lifecycle", want: "directive.*"},
		{name: "workflow operation", operation: "workflow.advance", workflowID: "management-assignment-lifecycle", want: "workflow.management-assignment-lifecycle"},
		{name: "process operation", operation: "analysis.decide", workflowID: "management-assignment-lifecycle", want: "workflow.management-assignment-lifecycle"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := governanceSubjectRoleResource(tt.operation, tt.workflowID); got != tt.want {
				t.Fatalf("governanceSubjectRoleResource(%q, %q) = %q, want %q", tt.operation, tt.workflowID, got, tt.want)
			}
		})
	}
}
