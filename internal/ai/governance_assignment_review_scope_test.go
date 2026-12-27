package ai

import (
	"context"
	"testing"
)

func TestGovernanceAssignmentReviewScope(t *testing.T) {
	ctx := WithGovernanceAssignmentReview(context.Background(), "assignment-1")
	cases := []struct {
		name    string
		args    governanceToolArgs
		wantErr bool
	}{
		{name: "approve bound assignment", args: governanceToolArgs{Operation: "assignment_action", AssignmentID: "assignment-1", Action: "approve"}},
		{name: "return bound assignment", args: governanceToolArgs{Operation: "assignment_action", AssignmentID: "assignment-1", Action: "return"}},
		{name: "reject another assignment", args: governanceToolArgs{Operation: "assignment_action", AssignmentID: "assignment-2", Action: "approve"}, wantErr: true},
		{name: "reject submit action", args: governanceToolArgs{Operation: "assignment_action", AssignmentID: "assignment-1", Action: "submit"}, wantErr: true},
		{name: "reject unrelated operation", args: governanceToolArgs{Operation: "send_message"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateGovernanceAssignmentReviewScope(ctx, tc.args)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v wantErr=%t", err, tc.wantErr)
			}
		})
	}
}

func TestGovernanceAssignmentReviewScopeIsAbsentOutsideReview(t *testing.T) {
	if err := validateGovernanceAssignmentReviewScope(context.Background(), governanceToolArgs{
		Operation: "send_message",
	}); err != nil {
		t.Fatalf("ordinary Governance execution must remain unchanged: %v", err)
	}
}
