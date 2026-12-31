package governance

import (
	"fmt"
	"sort"
)

// AuthorityEngine resolves active role assignments from an Organization Graph
// and evaluates a Policy Graph. Relationships describe organizational topology;
// they do not grant permissions implicitly.
type AuthorityEngine struct {
	Policy PolicyEngine
}

type AuthorityResult struct {
	Principal Principal      `json:"principal"`
	Decision  PolicyDecision `json:"decision"`
}

// ResolvePrincipal must be called only after the HTTP/application layer has
// resolved participantID from trusted server-side identity. It deliberately
// does not accept a principal or roles from request JSON.
func (e AuthorityEngine) ResolvePrincipal(org OrganizationGraph, participantID, resource string) (Principal, error) {
	if err := validateOrganization(org); err != nil {
		return Principal{}, fmt.Errorf("organization graph is invalid: %w", err)
	}
	var participant *Participant
	for i := range org.Participants {
		if org.Participants[i].ID == participantID {
			participant = &org.Participants[i]
			break
		}
	}
	if participant == nil {
		return Principal{}, fmt.Errorf("participant %q is not present in organization graph", participantID)
	}
	if participant.Status != "active" {
		return Principal{}, fmt.Errorf("participant %q is inactive", participantID)
	}
	rolesByID := make(map[string]Role, len(org.Roles))
	for _, role := range org.Roles {
		rolesByID[role.ID] = role
	}
	principal := Principal{
		ID:                  participantID,
		OrganizationGraphID: org.ID,
		OrganizationVersion: org.Version,
		trusted:             true,
	}
	for _, assignment := range org.RoleAssignments {
		if assignment.ParticipantID != participantID || assignment.Status != "active" {
			continue
		}
		if assignment.Scope != "" && !resourceMatches(assignment.Scope, resource) {
			continue
		}
		role, ok := rolesByID[assignment.RoleID]
		if !ok {
			return Principal{}, fmt.Errorf("active assignment %q references missing role", assignment.ID)
		}
		principal.Roles = append(principal.Roles, role.ID)
		if principal.Role == "" {
			principal.Role = role.ID
		}
		if role.Authority == "superuser" {
			principal.Authority = "superuser"
		}
	}
	if len(principal.Roles) == 0 {
		return Principal{}, fmt.Errorf("participant %q has no active role assignment for resource %q", participantID, resource)
	}
	sort.Strings(principal.Roles)
	return principal, nil
}

// Authorize resolves the principal from the supplied Organization Graph and
// then applies the explicit Policy Graph. No reporting/delegation relationship
// is interpreted as an implicit allow rule.
func (e AuthorityEngine) Authorize(org OrganizationGraph, policy PolicyGraph, participantID, command, resource string, attributes map[string]any) AuthorityResult {
	principal, err := e.ResolvePrincipal(org, participantID, resource)
	if err != nil {
		return AuthorityResult{Decision: PolicyDecision{Reason: "default deny: " + err.Error()}}
	}
	attributes = withDepartmentAuthorizationAttributes(org, participantID, "", attributes)
	decision := e.Policy.Evaluate(policy, principal, command, resource, attributes)
	return AuthorityResult{Principal: principal, Decision: decision}
}

// AuthorizeForRecipient applies policy to a trusted actor and a recipient
// resolved from the same Organization Graph version.
func (e AuthorityEngine) AuthorizeForRecipient(org OrganizationGraph, policy PolicyGraph, participantID, recipientID, command, resource string, attributes map[string]any) AuthorityResult {
	principal, err := e.ResolvePrincipal(org, participantID, resource)
	if err != nil {
		return AuthorityResult{Decision: PolicyDecision{Reason: "default deny: " + err.Error()}}
	}
	var recipient *Participant
	for i := range org.Participants {
		if org.Participants[i].ID == recipientID {
			recipient = &org.Participants[i]
			break
		}
	}
	if recipient == nil || recipient.Status != "active" {
		return AuthorityResult{Principal: principal, Decision: PolicyDecision{Reason: "default deny: recipient is missing or inactive"}}
	}
	roles := activeParticipantRoles(org, recipientID, resource)
	if len(roles) == 0 {
		return AuthorityResult{Principal: principal, Decision: PolicyDecision{Reason: "default deny: recipient has no active role"}}
	}
	attributes = withDepartmentAuthorizationAttributes(org, participantID, recipientID, attributes)
	decision := e.Policy.EvaluateForRecipient(policy, principal, command, resource, attributes, recipient.Kind, roles)
	return AuthorityResult{Principal: principal, Decision: decision}
}

func activeParticipantRoles(org OrganizationGraph, participantID, resource string) []string {
	roles := make([]string, 0)
	for _, assignment := range org.RoleAssignments {
		if assignment.ParticipantID == participantID && assignment.Status == "active" && (assignment.Scope == "" || resourceMatches(assignment.Scope, resource)) {
			roles = append(roles, assignment.RoleID)
		}
	}
	sort.Strings(roles)
	return roles
}

// resolveGovernancePrincipal resolves every Governance actor exclusively from the
// Organization Graph. There are no out-of-graph trusted principals or superuser
// aliases: a caller must identify an active participant with an active role.
func resolveGovernancePrincipal(org OrganizationGraph, participantID, resource string) (Principal, error) {
	return (AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)
}

// DepartmentMembershipAttributes returns trusted membership facts for one
// participant from the supplied, already version-pinned Organization Graph.
// Every active department is represented explicitly as true or false so a
// missing membership cannot accidentally become an allow.
func DepartmentMembershipAttributes(org OrganizationGraph, participantID, prefix string) map[string]any {
	facts := make(map[string]any, len(org.Departments))
	activeParticipant := false
	for _, participant := range org.Participants {
		if participant.ID == participantID && participant.Status == "active" {
			activeParticipant = true
			break
		}
	}
	for _, department := range org.Departments {
		member := false
		if activeParticipant && department.Status == "active" {
			for _, memberID := range department.MemberParticipantIDs {
				if memberID == participantID {
					member = true
					break
				}
			}
		}
		facts[prefix+department.ID] = member
	}
	return facts
}

func withDepartmentAuthorizationAttributes(org OrganizationGraph, actorID, recipientID string, attributes map[string]any) map[string]any {
	result := make(map[string]any, len(attributes)+len(org.Departments)*2+1)
	for key, value := range attributes {
		result[key] = value
	}
	for key, value := range DepartmentMembershipAttributes(org, actorID, "subject.department.") {
		result[key] = value
	}
	for key, value := range DepartmentMembershipAttributes(org, recipientID, "resource.target.department.") {
		result[key] = value
	}
	if recipientID != "" {
		result["resource.target.is_subject"] = actorID == recipientID
	}
	return result
}
