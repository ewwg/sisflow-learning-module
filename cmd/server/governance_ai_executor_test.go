package main

import (
	"encoding/json"
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
)

func TestResolveGovernanceAIAssigneeRoleIsDynamic(t *testing.T) {
	org := governance.OrganizationGraph{
		ContractVersion: governance.ContractVersion,
		ID:              "sisflow-organization",
		Version:         9,
		Participants: []governance.Participant{
			{
				ID:          "researcher-agent",
				DisplayName: "Researcher Agent",
				Kind:        "agent",
				Status:      "active",
			},
		},
		Roles:           []governance.Role{{ID: "researcher", Name: "Researcher"}},
		RoleAssignments: []governance.RoleAssignment{{ID: "ra-1", ParticipantID: "researcher-agent", RoleID: "researcher", Status: "active"}},
	}
	roleID, err := resolveGovernanceAIAssigneeRole(org, "researcher-agent", "workflow.management")
	if err != nil {
		t.Fatal(err)
	}
	if roleID != "researcher" {
		t.Fatalf("expected dynamic role researcher, got %q", roleID)
	}
}

func TestResolveGovernanceAIAssigneeRoleRejectsHuman(t *testing.T) {
	org := governance.OrganizationGraph{
		ContractVersion: governance.ContractVersion, ID: "sisflow-organization", Version: 9,
		Participants:    []governance.Participant{{ID: "sissy", Kind: "human", Status: "active"}},
		Roles:           []governance.Role{{ID: "learner"}},
		RoleAssignments: []governance.RoleAssignment{{ID: "ra-1", ParticipantID: "sissy", RoleID: "learner", Status: "active"}},
	}
	if _, err := resolveGovernanceAIAssigneeRole(org, "sissy", "workflow.management"); err == nil {
		t.Fatal("expected human participant to be rejected")
	}
}

func TestNormalizeGovernanceAIResult(t *testing.T) {
	got, err := normalizeGovernanceAIResult("```json\n{\"ok\":true}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(got) || string(got) != "{\"ok\":true}" {
		t.Fatalf("unexpected normalized JSON: %s", got)
	}
	got, err = normalizeGovernanceAIResult("plain response")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "{\"content\":\"plain response\"}" {
		t.Fatalf("unexpected wrapped response: %s", got)
	}
}
