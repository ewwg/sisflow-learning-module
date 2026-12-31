package ai

import (
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/internal/governance"
)

// BuildStaffingOrganizationGraph creates a new Organization Graph definition
// from an existing published graph and the declarative AI staffing roster.
// It never mutates the source graph and never creates Policy Registry rules.
func BuildStaffingOrganizationGraph(base governance.OrganizationGraph, staffing CatalogStaffing, targetVersion int) (governance.OrganizationGraph, error) {
	if len(staffing.Departments) == 0 {
		return governance.OrganizationGraph{}, fmt.Errorf("staffing departments are empty")
	}
	if targetVersion <= base.Version {
		return governance.OrganizationGraph{}, fmt.Errorf("target Organization Graph version %d must be greater than source version %d", targetVersion, base.Version)
	}
	out := base
	out.Version = targetVersion
	out.Participants = append([]governance.Participant(nil), base.Participants...)
	out.Roles = append([]governance.Role(nil), base.Roles...)
	out.RoleAssignments = append([]governance.RoleAssignment(nil), base.RoleAssignments...)
	out.Relationships = append([]governance.Relationship(nil), base.Relationships...)
	out.Departments = make([]governance.Department, len(base.Departments))
	for i, department := range base.Departments {
		out.Departments[i] = department
		out.Departments[i].MemberParticipantIDs = append([]string(nil), department.MemberParticipantIDs...)
	}
	participantByID := make(map[string]bool, len(out.Participants))
	roleByID := make(map[string]bool, len(out.Roles))
	ownerParticipantID := ""
	assignmentByID := make(map[string]bool, len(out.RoleAssignments))
	assignedRoleParticipant := make(map[string]bool, len(out.RoleAssignments))
	relationshipByID := make(map[string]bool, len(out.Relationships))
	for _, p := range out.Participants {
		participantByID[p.ID] = true
	}
	for _, r := range out.Roles {
		roleByID[r.ID] = true
	}
	for _, a := range out.RoleAssignments {
		assignmentByID[a.ID] = true
		assignedRoleParticipant[a.ParticipantID+"\x00"+a.RoleID] = true
		if a.RoleID == "owner" && a.Status == "active" {
			ownerParticipantID = a.ParticipantID
		}
	}
	for _, r := range out.Relationships {
		relationshipByID[r.ID] = true
	}

	participantIDForRole := func(roleID string) string { return strings.ReplaceAll(roleID, "_", "-") }
	findDepartment := func(id string) int {
		for i := range out.Departments {
			if out.Departments[i].ID == id {
				return i
			}
		}
		return -1
	}
	findRoleParticipant := func(roleID string) string {
		for _, a := range out.RoleAssignments {
			if a.RoleID == roleID && a.Status == "active" {
				return a.ParticipantID
			}
		}
		return participantIDForRole(roleID)
	}
	addUnique := func(index map[string]bool, id, label string) error {
		if index[id] {
			return fmt.Errorf("staffing %s id %q collides with existing Organization Graph identity", label, id)
		}
		index[id] = true
		return nil
	}

	// Build the set of configured non-head staff participants. Legacy graphs may
	// still contain direct Owner delegation/reporting edges for these agents;
	// the staffing roster now defines their department head as the manager.
	departmentStaff := make(map[string]bool)
	for _, configured := range staffing.Departments {
		headRoleID := strings.TrimSpace(configured.HeadRoleID)
		for _, staffRole := range configured.Roles {
			roleID := strings.TrimSpace(staffRole.ID)
			if roleID == "" || roleID == headRoleID {
				continue
			}
			participantID := participantIDForRole(roleID)
			for _, assignment := range out.RoleAssignments {
				if assignment.RoleID == roleID && assignment.Status == "active" {
					participantID = assignment.ParticipantID
					break
				}
			}
			departmentStaff[participantID] = true
		}
	}
	if ownerParticipantID != "" && len(departmentStaff) > 0 {
		filtered := out.Relationships[:0]
		for _, relationship := range out.Relationships {
			directOwnerDelegation := relationship.Kind == "delegates_to" && relationship.From == ownerParticipantID && departmentStaff[relationship.To]
			directOwnerReporting := relationship.Kind == "reports_to" && relationship.To == ownerParticipantID && departmentStaff[relationship.From]
			if directOwnerDelegation || directOwnerReporting {
				continue
			}
			filtered = append(filtered, relationship)
		}
		out.Relationships = filtered
		relationshipByID = make(map[string]bool, len(out.Relationships))
		for _, relationship := range out.Relationships {
			relationshipByID[relationship.ID] = true
		}
	}

	for _, configured := range staffing.Departments {
		departmentID := strings.TrimSpace(configured.ID)
		headRoleID := strings.TrimSpace(configured.HeadRoleID)
		headParticipantID := findRoleParticipant(headRoleID)
		if !participantByID[headParticipantID] {
			return governance.OrganizationGraph{}, fmt.Errorf("staffing department %q head role %q has no participant in source Organization Graph", departmentID, headRoleID)
		}
		departmentIndex := findDepartment(departmentID)
		if departmentIndex < 0 {
			out.Departments = append(out.Departments, governance.Department{ID: departmentID, Name: strings.TrimSpace(configured.Name), HeadParticipantID: headParticipantID, HeadRoleID: headRoleID, MemberParticipantIDs: []string{headParticipantID}, Status: "active"})
			departmentIndex = len(out.Departments) - 1
		} else {
			department := &out.Departments[departmentIndex]
			if department.HeadRoleID != headRoleID || department.HeadParticipantID != headParticipantID {
				return governance.OrganizationGraph{}, fmt.Errorf("staffing department %q head does not match the published Organization Graph", departmentID)
			}
			if strings.TrimSpace(configured.Name) != "" {
				department.Name = strings.TrimSpace(configured.Name)
			}
		}
		department := &out.Departments[departmentIndex]
		memberSet := make(map[string]bool, len(department.MemberParticipantIDs))
		for _, id := range department.MemberParticipantIDs {
			memberSet[id] = true
		}
		if !memberSet[headParticipantID] {
			department.MemberParticipantIDs = append(department.MemberParticipantIDs, headParticipantID)
			memberSet[headParticipantID] = true
		}

		for _, staffRole := range configured.Roles {
			roleID := strings.TrimSpace(staffRole.ID)
			participantID := findRoleParticipant(roleID)
			isHead := roleID == headRoleID
			if isHead && !staffRole.Enabled {
				return governance.OrganizationGraph{}, fmt.Errorf("staffing department %q head role %q must be enabled", departmentID, roleID)
			}
			if !roleByID[roleID] {
				level := 10
				if isHead {
					level = 60
				}
				out.Roles = append(out.Roles, governance.Role{ID: roleID, Name: strings.TrimSpace(staffRole.Name), AuthorityLevel: level, System: false})
				roleByID[roleID] = true
			}
			participantStatus, assignmentStatus := "inactive", "inactive"
			if staffRole.Enabled {
				participantStatus, assignmentStatus = "active", "active"
			}
			if !participantByID[participantID] {
				if err := addUnique(participantByID, participantID, "participant"); err != nil {
					return governance.OrganizationGraph{}, err
				}
				out.Participants = append(out.Participants, governance.Participant{ID: participantID, Kind: "agent", DisplayName: strings.TrimSpace(staffRole.Name), Status: participantStatus})
			} else {
				for i := range out.Participants {
					if out.Participants[i].ID == participantID {
						out.Participants[i].Status = participantStatus
						if strings.TrimSpace(staffRole.Name) != "" {
							out.Participants[i].DisplayName = strings.TrimSpace(staffRole.Name)
						}
					}
				}
			}
			assignmentID := participantID + "-staffing-assignment"
			roleParticipantKey := participantID + "\x00" + roleID
			if !assignedRoleParticipant[roleParticipantKey] {
				if err := addUnique(assignmentByID, assignmentID, "role assignment"); err != nil {
					return governance.OrganizationGraph{}, err
				}
				out.RoleAssignments = append(out.RoleAssignments, governance.RoleAssignment{ID: assignmentID, ParticipantID: participantID, RoleID: roleID, Status: assignmentStatus})
				assignedRoleParticipant[roleParticipantKey] = true
			} else {
				for i := range out.RoleAssignments {
					if out.RoleAssignments[i].ParticipantID == participantID && out.RoleAssignments[i].RoleID == roleID {
						out.RoleAssignments[i].Status = assignmentStatus
					}
				}
			}
			if !memberSet[participantID] {
				department.MemberParticipantIDs = append(department.MemberParticipantIDs, participantID)
				memberSet[participantID] = true
			}
			if !isHead {
				delegateID := departmentID + "-head-delegates-" + roleID
				if !relationshipByID[delegateID] {
					if err := addUnique(relationshipByID, delegateID, "relationship"); err != nil {
						return governance.OrganizationGraph{}, err
					}
					out.Relationships = append(out.Relationships, governance.Relationship{ID: delegateID, From: headParticipantID, To: participantID, Kind: "delegates_to", RoleID: roleID, Scope: "department." + departmentID})
				}
				reportsID := departmentID + "-" + roleID + "-reports-to-head"
				if !relationshipByID[reportsID] {
					if err := addUnique(relationshipByID, reportsID, "relationship"); err != nil {
						return governance.OrganizationGraph{}, err
					}
					out.Relationships = append(out.Relationships, governance.Relationship{ID: reportsID, From: participantID, To: headParticipantID, Kind: "reports_to"})
				}
			}
		}
	}
	return out, nil
}
