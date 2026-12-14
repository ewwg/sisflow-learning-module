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
