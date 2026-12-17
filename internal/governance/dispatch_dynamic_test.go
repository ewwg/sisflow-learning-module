package governance

import "testing"

func TestIsActiveAIAssignee(t *testing.T) {
	org := OrganizationGraph{
		Participants: []Participant{
			{ID: "researcher-agent", Kind: "agent", Status: "active"},
			{ID: "sissy", Kind: "human", Status: "active"},
			{ID: "disabled-agent", Kind: "agent", Status: "inactive"},
		},
		Roles: []Role{{ID: "researcher"}},
		RoleAssignments: []RoleAssignment{
			{ParticipantID: "researcher-agent", RoleID: "researcher", Status: "active"},
			{ParticipantID: "sissy", RoleID: "researcher", Status: "active"},
			{ParticipantID: "disabled-agent", RoleID: "researcher", Status: "active"},
		},
	}
	if !isActiveAIAssignee(org, "researcher-agent", "workflow.management") {
		t.Fatal("active agent with active role was not discovered")
	}
	if isActiveAIAssignee(org, "sissy", "workflow.management") {
		t.Fatal("human participant must not be discovered as an AI executor")
	}
	if isActiveAIAssignee(org, "disabled-agent", "workflow.management") {
		t.Fatal("inactive agent must not be discovered")
	}
}

func TestAssignmentDispatchCanStartIncludesNewlyCreatedQueueItem(t *testing.T) {
	cases := []struct {
		status string
		want   bool
	}{
		{status: "pending", want: true},
		{status: "awaiting_user", want: true},
		{status: "awaiting_rework", want: true},
		{status: "processing", want: false},
		{status: "awaiting_review", want: false},
		{status: "failed", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.status, func(t *testing.T) {
			if got := assignmentDispatchCanStart(tc.status); got != tc.want {
				t.Fatalf("assignmentDispatchCanStart(%q) = %t, want %t", tc.status, got, tc.want)
			}
		})
	}
}
