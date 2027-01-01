package governance

import (
	"encoding/json"
	"os"
	"testing"
)

func loadDepartmentAuthorityExamples(t *testing.T) (OrganizationGraph, PolicyGraph) {
	t.Helper()
	orgRaw, err := os.ReadFile("../../governance/examples/v1/organization-v8.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var org OrganizationGraph
	if err := json.Unmarshal(orgRaw, &org); err != nil {
		t.Fatal(err)
	}
	policyRaw, err := os.ReadFile("../../governance/examples/v1/policy-v24.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var policy PolicyGraph
	if err := json.Unmarshal(policyRaw, &policy); err != nil {
		t.Fatal(err)
	}
	if err := validateOrganization(org); err != nil {
		t.Fatalf("organization v8 invalid: %v", err)
	}
	if err := validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("policy v24 invalid: %v", err)
	}
	return org, policy
}

func TestPolicyV23DepartmentHeadsManageOnlyTheirDepartment(t *testing.T) {
	org, policy := loadDepartmentAuthorityExamples(t)
	org.Participants = append(org.Participants,
		Participant{ID: "methodology-specialist", Kind: "agent", DisplayName: "Methodology Specialist", Status: "active"},
		Participant{ID: "profile-specialist", Kind: "agent", DisplayName: "Profile Specialist", Status: "active"},
	)
	org.Roles = append(org.Roles,
		Role{ID: "methodology_specialist", Name: "Methodology Specialist"},
		Role{ID: "profile_specialist", Name: "Profile Specialist"},
	)
	org.RoleAssignments = append(org.RoleAssignments,
		RoleAssignment{ID: "methodology-specialist-role", ParticipantID: "methodology-specialist", RoleID: "methodology_specialist", Status: "active"},
		RoleAssignment{ID: "profile-specialist-role", ParticipantID: "profile-specialist", RoleID: "profile_specialist", Status: "active"},
	)
	for i := range org.Departments {
		switch org.Departments[i].ID {
		case "methodology":
			org.Departments[i].MemberParticipantIDs = append(org.Departments[i].MemberParticipantIDs, "methodology-specialist")
		case "profile_block":
			org.Departments[i].MemberParticipantIDs = append(org.Departments[i].MemberParticipantIDs, "profile-specialist")
		}
	}

	engine := AuthorityEngine{}
	for participantID, roleID := range map[string]string{
		"methodology-head":              "methodology_head",
		"regime-control-head":           "regime_control_head",
		"profile-block-head":            "profile_block_head",
		"administrative-apparatus-head": "administrative_apparatus_head",
	} {
		for _, resource := range []string{"directive.*", "assignment.*"} {
			principal, err := engine.ResolvePrincipal(org, participantID, resource)
			if err != nil {
				t.Errorf("%s cannot resolve for %s: %v", participantID, resource, err)
				continue
			}
			found := false
			for _, role := range principal.Roles {
				if role == roleID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s missing role %s for %s: %v", participantID, roleID, resource, principal.Roles)
			}
		}
	}
	subjectFacts := DepartmentMembershipAttributes(org, "methodology-head", "subject.department.")
	if got := engine.Authorize(org, policy, "methodology-head", "directive.issue", "directive.*", subjectFacts); !got.Decision.Allowed {
		t.Fatalf("methodology head must issue department directives: %+v", got.Decision)
	}
	if got := engine.AuthorizeForRecipient(org, policy, "methodology-head", "methodology-specialist", "assignment.create", "assignment.*", nil); !got.Decision.Allowed {
		t.Fatalf("methodology head must assign a member of its department: %+v", got.Decision)
	}
	for _, command := range []string{"assignment.resolve_blocker", "assignment.resolve_clarification", "assignment.review_result"} {
		if got := engine.Authorize(org, policy, "methodology-head", command, "assignment.test", map[string]any{"created_by": "methodology-head"}); !got.Decision.Allowed {
			t.Errorf("department head must manage its own assignment with %s: %+v", command, got.Decision)
		}
		if got := engine.Authorize(org, policy, "methodology-head", command, "assignment.test", map[string]any{"created_by": "owner"}); got.Decision.Allowed {
			t.Errorf("department head must not manage another actor's assignment with %s", command)
		}
	}
	if got := engine.AuthorizeForRecipient(org, policy, "methodology-head", "profile-specialist", "assignment.create", "assignment.*", nil); got.Decision.Allowed {
		t.Fatalf("methodology head must not assign another department's member: %+v", got.Decision)
	}
	if got := engine.AuthorizeForRecipient(org, policy, "methodology-head", "methodology-head", "assignment.create", "assignment.*", nil); got.Decision.Allowed {
		t.Fatalf("department head must not assign itself: %+v", got.Decision)
	}
	for _, specialist := range []string{"curator", "trainer", "psychologist", "content-provider"} {
		if got := engine.Authorize(org, policy, specialist, "directive.issue", "directive.*", nil); got.Decision.Allowed {
			t.Errorf("specialist %s unexpectedly retains directive.issue", specialist)
		}
		if got := engine.AuthorizeForRecipient(org, policy, specialist, "methodology-head", "assignment.create", "assignment.*", nil); got.Decision.Allowed {
			t.Errorf("specialist %s unexpectedly retains assignment.create", specialist)
		}
		if got := engine.Authorize(org, policy, specialist, "assignment.review_result", "assignment.test", map[string]any{"created_by": specialist}); got.Decision.Allowed {
			t.Errorf("specialist %s unexpectedly retains authority to review/accept own assignment result", specialist)
		}
	}
	if got := engine.AuthorizeForRecipient(org, policy, "owner", "profile-specialist", "assignment.create", "assignment.*", nil); got.Decision.Allowed {
		t.Fatalf("Owner must not assign directly to a specialist: %+v", got.Decision)
	}
	for _, head := range []string{"methodology-head", "regime-control-head", "profile-block-head", "administrative-apparatus-head"} {
		if got := engine.AuthorizeForRecipient(org, policy, "owner", head, "assignment.create", "assignment.*", nil); !got.Decision.Allowed {
			t.Errorf("Owner must be able to assign to department head %s: %+v", head, got.Decision)
		}
	}
	if got := engine.AuthorizeForRecipient(org, policy, "owner", "sissy", "assignment.create", "assignment.*", nil); !got.Decision.Allowed {
		t.Fatalf("Owner must retain learner assignment authority: %+v", got.Decision)
	}
}

func TestPolicyLookupPathSupportsFlatCanonicalFactKeys(t *testing.T) {
	flat := map[string]any{"subject.department.methodology": true}
	if value, ok := lookupPath(flat, "subject.department.methodology"); !ok || value != true {
		t.Fatalf("flat canonical fact key was not resolved: value=%v found=%v", value, ok)
	}
	nested := map[string]any{"subject": map[string]any{"department": map[string]any{"methodology": true}}}
	if value, ok := lookupPath(nested, "subject.department.methodology"); !ok || value != true {
		t.Fatalf("nested canonical fact path was not resolved: value=%v found=%v", value, ok)
	}
}

func TestDepartmentMembershipAttributesAreFailClosed(t *testing.T) {
	org, _ := loadDepartmentAuthorityExamples(t)
	facts := DepartmentMembershipAttributes(org, "methodology-head", "subject.department.")
	if facts["subject.department.methodology"] != true {
		t.Fatalf("head's own department membership missing: %#v", facts)
	}
	if facts["subject.department.profile_block"] != false {
		t.Fatalf("head must not be a member of another department: %#v", facts)
	}
	inactive := org
	for i := range inactive.Participants {
		if inactive.Participants[i].ID == "methodology-head" {
			inactive.Participants[i].Status = "inactive"
		}
	}
	facts = DepartmentMembershipAttributes(inactive, "methodology-head", "subject.department.")
	if facts["subject.department.methodology"] != false {
		t.Fatalf("inactive participant must not retain department membership: %#v", facts)
	}
}

func TestAssignmentAuthorityMatrixMatchesPolicyV24(t *testing.T) {
	org, policy := loadDepartmentAuthorityExamples(t)
	org.Participants = append(org.Participants, Participant{ID: "profile-specialist", Kind: "agent", DisplayName: "Profile Specialist", Status: "active"})
	org.Roles = append(org.Roles, Role{ID: "profile_specialist", Name: "Profile Specialist"})
	org.RoleAssignments = append(org.RoleAssignments, RoleAssignment{ID: "profile-specialist-role", ParticipantID: "profile-specialist", RoleID: "profile_specialist", Status: "active"})
	for i := range org.Departments {
		if org.Departments[i].ID == "profile_block" {
			org.Departments[i].MemberParticipantIDs = append(org.Departments[i].MemberParticipantIDs, "profile-specialist")
		}
	}
	raw, err := os.ReadFile("../../governance/authorization-matrix-assignment-create.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var matrix struct {
		Operation string `json:"operation"`
		Rows      []struct {
			ActorRole  string            `json:"actor_role"`
			Recipients map[string]string `json:"recipients"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &matrix); err != nil {
		t.Fatal(err)
	}
	if matrix.Operation != "assignment.create" {
		t.Fatalf("unexpected matrix operation %q", matrix.Operation)
	}
	var owner map[string]string
	for _, row := range matrix.Rows {
		if row.ActorRole == "owner" {
			owner = row.Recipients
			break
		}
	}
	if owner == nil {
		t.Fatal("Owner row missing from assignment matrix")
	}
	for _, head := range []struct{ id, role string }{
		{"methodology-head", "methodology_head"},
		{"regime-control-head", "regime_control_head"},
		{"profile-block-head", "profile_block_head"},
		{"administrative-apparatus-head", "administrative_apparatus_head"},
	} {
		if owner[head.role] != "allowed" {
			t.Errorf("matrix does not allow Owner -> %s", head.role)
		}
		if got := (AuthorityEngine{}).AuthorizeForRecipient(org, policy, "owner", head.id, matrix.Operation, "assignment.*", nil); !got.Decision.Allowed {
			t.Errorf("Policy v24 denies Owner -> %s: %+v", head.role, got.Decision)
		}
	}
	if owner["specialists"] != "not_allowed" {
		t.Fatal("matrix must deny Owner -> specialists")
	}
	if got := (AuthorityEngine{}).AuthorizeForRecipient(org, policy, "owner", "profile-specialist", matrix.Operation, "assignment.*", nil); got.Decision.Allowed {
		t.Fatalf("Policy v24 allows Owner -> specialist: %+v", got.Decision)
	}
}
