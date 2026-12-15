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

func TestResolveGovernanceAssignmentReviewerMapsLocalUserToOwnerAgent(t *testing.T) {
	org := governance.OrganizationGraph{
		ContractVersion: governance.ContractVersion,
		ID:              "sisflow-organization",
		Version:         9,
		Participants: []governance.Participant{
			{ID: "owner-agent", DisplayName: "Owner Agent", Kind: "agent", Status: "active"},
			{ID: "trainer-agent", DisplayName: "Trainer Agent", Kind: "agent", Status: "active"},
		},
		Roles: []governance.Role{{ID: "owner", Name: "Owner"}, {ID: "trainer", Name: "Trainer"}},
		RoleAssignments: []governance.RoleAssignment{
			{ID: "owner-ra", ParticipantID: "owner-agent", RoleID: "owner", Status: "active"},
			{ID: "trainer-ra", ParticipantID: "trainer-agent", RoleID: "trainer", Status: "active"},
		},
	}
	participantID, roleID, err := resolveGovernanceAssignmentReviewer(org, "local-user", "assignment.test")
	if err != nil {
		t.Fatal(err)
	}
	if participantID != "owner-agent" || roleID != "owner" {
		t.Fatalf("expected owner-agent/owner, got %q/%q", participantID, roleID)
	}
}

func TestResolveGovernanceAssignmentReviewerKeepsAIAssignmentInitiator(t *testing.T) {
	org := governance.OrganizationGraph{
		ContractVersion: governance.ContractVersion,
		ID:              "sisflow-organization",
		Version:         9,
		Participants: []governance.Participant{
			{ID: "curator-agent", DisplayName: "Curator Agent", Kind: "agent", Status: "active"},
		},
		Roles:           []governance.Role{{ID: "curator", Name: "Curator"}},
		RoleAssignments: []governance.RoleAssignment{{ID: "curator-ra", ParticipantID: "curator-agent", RoleID: "curator", Status: "active"}},
	}
	participantID, roleID, err := resolveGovernanceAssignmentReviewer(org, "curator-agent", "assignment.test")
	if err != nil {
		t.Fatal(err)
	}
	if participantID != "curator-agent" || roleID != "curator" {
		t.Fatalf("expected curator-agent/curator, got %q/%q", participantID, roleID)
	}
}
