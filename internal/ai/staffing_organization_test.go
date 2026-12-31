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

func TestBuildStaffingOrganizationGraphRemovesLegacyDirectOwnerStaffingEdges(t *testing.T) {
	base := governance.OrganizationGraph{
		ContractVersion: 1,
		ID:              "sisflow-organization",
		Version:         9,
		Participants: []governance.Participant{
			{ID: "owner", Kind: "agent", DisplayName: "Owner", Status: "active"},
			{ID: "methodology-head", Kind: "agent", DisplayName: "Methodology Head", Status: "active"},
			{ID: "curator", Kind: "agent", DisplayName: "Curator", Status: "active"},
			{ID: "trainer", Kind: "agent", DisplayName: "Trainer", Status: "active"},
		},
		Roles: []governance.Role{
			{ID: "owner", Name: "Owner", AuthorityLevel: 100},
			{ID: "methodology_head", Name: "Methodology Head", AuthorityLevel: 60},
			{ID: "curator", Name: "Curator", AuthorityLevel: 10},
			{ID: "trainer", Name: "Trainer", AuthorityLevel: 10},
		},
		RoleAssignments: []governance.RoleAssignment{
			{ID: "owner-assignment", ParticipantID: "owner", RoleID: "owner", Status: "active"},
			{ID: "methodology-head-assignment", ParticipantID: "methodology-head", RoleID: "methodology_head", Status: "active"},
			{ID: "curator-assignment", ParticipantID: "curator", RoleID: "curator", Status: "active"},
			{ID: "trainer-assignment", ParticipantID: "trainer", RoleID: "trainer", Status: "active"},
		},
		Departments: []governance.Department{{ID: "methodology", Name: "Methodology", HeadParticipantID: "methodology-head", HeadRoleID: "methodology_head", MemberParticipantIDs: []string{"methodology-head", "curator"}, Status: "active"}},
		Relationships: []governance.Relationship{
			{ID: "owner-delegates-methodology-head", From: "owner", To: "methodology-head", Kind: "delegates_to", RoleID: "methodology_head"},
			{ID: "methodology-head-reports-owner", From: "methodology-head", To: "owner", Kind: "reports_to"},
			{ID: "owner-delegates-curator", From: "owner", To: "curator", Kind: "delegates_to", RoleID: "curator"},
			{ID: "curator-reports-owner", From: "curator", To: "owner", Kind: "reports_to"},
			{ID: "curator-coordinates-trainer", From: "curator", To: "trainer", Kind: "coordinates_with"},
		},
	}
	staffing := CatalogStaffing{Departments: []CatalogDepartment{{
		ID: "methodology", Name: "Methodology", HeadRoleID: "methodology_head",
		Roles: []CatalogStaffRole{
			{ID: "methodology_head", Name: "Methodology Head", Enabled: true},
			{ID: "curator", Name: "Curator", Enabled: true},
		},
	}}}

	got, err := BuildStaffingOrganizationGraph(base, staffing, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 10 || base.Version != 9 {
		t.Fatalf("versions: got=%d base=%d", got.Version, base.Version)
	}
	if len(base.Relationships) != 5 || base.Relationships[2].ID != "owner-delegates-curator" {
		t.Fatalf("source graph was mutated: relationships=%+v", base.Relationships)
	}
	for _, relationship := range got.Relationships {
		if relationship.Kind == "delegates_to" && relationship.From == "owner" && relationship.To == "curator" {
			t.Fatalf("legacy direct Owner delegation survived: %+v", relationship)
		}
		if relationship.Kind == "reports_to" && relationship.From == "curator" && relationship.To == "owner" {
			t.Fatalf("legacy direct Owner reporting survived: %+v", relationship)
		}
	}
	want := map[string]bool{
		"owner-delegates-methodology-head":    false,
		"methodology-head-reports-owner":      false,
		"methodology-head-delegates-curator":  false,
		"methodology-curator-reports-to-head": false,
		"curator-coordinates-trainer":         false,
	}
	for _, relationship := range got.Relationships {
		if _, ok := want[relationship.ID]; ok {
			want[relationship.ID] = true
		}
	}
	for id, found := range want {
		if !found {
			t.Errorf("expected relationship %q to be preserved or generated", id)
		}
	}
}
