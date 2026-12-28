package iac

import (
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
)

func TestDepartmentAssignmentScopeIsMembershipMetadata(t *testing.T) {
	org := loadExample[governance.OrganizationGraph](t, "../../governance/examples/v1/organization-v7.example.json")

	roles := activeRolesForSubject(org, "regime-control-head", "participant.sissy")
	if !contains(roles, "regime_control_head") {
		t.Fatalf("department head role was filtered by its department membership scope: %v", roles)
	}
}

func TestResourceAssignmentScopeStillRestrictsResources(t *testing.T) {
	org := loadExample[governance.OrganizationGraph](t, "../../governance/examples/v1/organization-v7.example.json")
	assignments := org.RoleAssignments
	org.RoleAssignments = nil
	for _, assignment := range assignments {
		if assignment.ParticipantID == "regime-control-head" && assignment.Scope == "interaction.*" {
			org.RoleAssignments = append(org.RoleAssignments, assignment)
		}
	}

	if roles := activeRolesForSubject(org, "regime-control-head", "participant.sissy"); contains(roles, "regime_control_head") {
		t.Fatalf("interaction resource scope unexpectedly granted participant resource: %v", roles)
	}
	if roles := activeRolesForSubject(org, "regime-control-head", "interaction.runtime"); !contains(roles, "regime_control_head") {
		t.Fatalf("interaction resource scope did not match interaction resource: %v", roles)
	}
}
