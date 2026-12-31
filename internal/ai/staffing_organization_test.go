package ai

import (
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
)

func TestBuildStaffingOrganizationGraphAddsDepartmentMember(t *testing.T) {
	base := governance.OrganizationGraph{
		ContractVersion: 1, ID: "sisflow-organization", Version: 8,
		Participants:    []governance.Participant{{ID: "profile-block-head", Kind: "agent", DisplayName: "Profile Head", Status: "active"}},
		Roles:           []governance.Role{{ID: "profile_block_head", Name: "Profile Head", AuthorityLevel: 60}},
		RoleAssignments: []governance.RoleAssignment{{ID: "profile-head-assignment", ParticipantID: "profile-block-head", RoleID: "profile_block_head", Status: "active"}},
		Departments:     []governance.Department{{ID: "profile_block", Name: "Профильный блок", HeadParticipantID: "profile-block-head", HeadRoleID: "profile_block_head", MemberParticipantIDs: []string{"profile-block-head"}, Status: "active"}},
	}
	staffing := CatalogStaffing{Departments: []CatalogDepartment{{ID: "profile_block", Name: "Профильный блок", HeadRoleID: "profile_block_head", Roles: []CatalogStaffRole{{ID: "profile_block_head", Name: "Руководитель Профильного блока", Enabled: true}, {ID: "fitness_trainer", Name: "Фитнес-тренер", Enabled: true}}}}}
	got, err := BuildStaffingOrganizationGraph(base, staffing, 9)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 9 || base.Version != 8 {
		t.Fatalf("versions: got=%d base=%d", got.Version, base.Version)
	}
	if len(got.Participants) != 2 || got.Participants[1].ID != "fitness-trainer" {
		t.Fatalf("participants=%+v", got.Participants)
	}
	if len(got.Departments[0].MemberParticipantIDs) != 2 || got.Departments[0].MemberParticipantIDs[1] != "fitness-trainer" {
		t.Fatalf("members=%+v", got.Departments[0].MemberParticipantIDs)
	}
	if got.Roles[1].Authority != "" || got.Roles[1].AuthorityLevel != 10 {
		t.Fatalf("new role unexpectedly has authority: %+v", got.Roles[1])
	}
	if len(got.Relationships) != 2 {
		t.Fatalf("expected delegation and reporting relationships, got %+v", got.Relationships)
	}
}

func TestBuildStaffingOrganizationGraphRequiresNewVersion(t *testing.T) {
	base := governance.OrganizationGraph{Version: 8}
	_, err := BuildStaffingOrganizationGraph(base, CatalogStaffing{Departments: []CatalogDepartment{{ID: "x"}}}, 8)
	if err == nil {
		t.Fatal("expected immutable version guard")
	}
}

func TestBuildStaffingOrganizationGraphRejectsDisabledHead(t *testing.T) {
	base := governance.OrganizationGraph{
		Version:         8,
		Participants:    []governance.Participant{{ID: "profile-block-head", Kind: "agent", DisplayName: "Head", Status: "active"}},
		Roles:           []governance.Role{{ID: "profile_block_head", Name: "Head", AuthorityLevel: 60}},
		RoleAssignments: []governance.RoleAssignment{{ID: "head-assignment", ParticipantID: "profile-block-head", RoleID: "profile_block_head", Status: "active"}},
		Departments:     []governance.Department{{ID: "profile_block", Name: "Profile", HeadParticipantID: "profile-block-head", HeadRoleID: "profile_block_head", MemberParticipantIDs: []string{"profile-block-head"}, Status: "active"}},
	}
	staffing := CatalogStaffing{Departments: []CatalogDepartment{{ID: "profile_block", Name: "Profile", HeadRoleID: "profile_block_head", Roles: []CatalogStaffRole{{ID: "profile_block_head", Name: "Head", Enabled: false}}}}}
	if _, err := BuildStaffingOrganizationGraph(base, staffing, 9); err == nil {
		t.Fatal("expected disabled department head to be rejected")
	}
}
