package iac

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/sisflow/learning-module/internal/governance"
)

// BuildSnapshot projects the existing, versioned SisFlow contracts into IAC
// catalogs. It does not invent roles or grants: subjects/roles/assignments come
// from Organization Graph; operations from CommandRegistry; grants/denies from
// Policy Graph rules.
func BuildSnapshot(org governance.OrganizationGraph, policy governance.PolicyGraph, commands *governance.CommandRegistry) (Snapshot, error) {
	return BuildSnapshotWithSystemSubjects(org, policy, commands, nil)
}

// BuildSnapshotWithSystemSubjects merges explicitly configured technical
// principals (for example local-user) without turning them into Organization
// Graph participants or implicitly assigning them a role.
func BuildSnapshotWithSystemSubjects(org governance.OrganizationGraph, policy governance.PolicyGraph, commands *governance.CommandRegistry, systemSubjects []Subject) (Snapshot, error) {
	if commands == nil {
		commands = governance.DefaultCommands()
	}
	return BuildSnapshotWithOperationSource(org, policy, GovernanceCommandRegistrySource{Registry: commands}, systemSubjects)
}

// BuildSnapshotWithOperationSource builds the IAC catalog from authoritative
// versioned graphs and an injected operation source. The current production
// source is GovernanceCommandRegistrySource; a future JSON/PostgreSQL source
// can be substituted without changing this projection or the evaluator.
func BuildSnapshotWithOperationSource(org governance.OrganizationGraph, policy governance.PolicyGraph, operationSource OperationSource, systemSubjects []Subject) (Snapshot, error) {
	if operationSource == nil {
		return Snapshot{}, fmt.Errorf("IAC operation source is required")
	}
	operations, err := operationSource.ListOperations()
	if err != nil {
		return Snapshot{}, fmt.Errorf("load IAC operation registry: %w", err)
	}
	commands := governance.NewCommandRegistry()
	operationSeen := make(map[string]bool, len(operations))
	for _, operation := range operations {
		if !validIdentifier(operation.ID) || operation.Description == "" {
			return Snapshot{}, fmt.Errorf("operation source returned invalid operation %q", operation.ID)
		}
		if operationSeen[operation.ID] {
			return Snapshot{}, fmt.Errorf("operation source returned duplicate operation %q", operation.ID)
		}
		operationSeen[operation.ID] = true
		if err := commands.Register(governance.CommandDescriptor{
			ID: operation.ID, Description: operation.Description, ExecutionState: operation.ExecutionState,
		}); err != nil {
			return Snapshot{}, fmt.Errorf("register operation %q for graph validation: %w", operation.ID, err)
		}
	}
	orgDefinition, err := json.Marshal(org)
	if err != nil {
		return Snapshot{}, fmt.Errorf("encode Organization Graph: %w", err)
	}
	orgDoc := governance.Document{ContractVersion: governance.ContractVersion, GraphType: governance.GraphOrganization, ID: org.ID, Version: org.Version, Definition: orgDefinition}
	if err := governance.ValidateDocument(orgDoc, governance.DefaultRegistry(), commands); err != nil {
		return Snapshot{}, fmt.Errorf("validate Organization Graph: %w", err)
	}
	policyDefinition, err := json.Marshal(policy)
	if err != nil {
		return Snapshot{}, fmt.Errorf("encode Policy Graph: %w", err)
	}
	policyDoc := governance.Document{ContractVersion: governance.ContractVersion, GraphType: governance.GraphPolicy, ID: policy.ID, Version: policy.Version, Definition: policyDefinition}
	if err := governance.ValidateDocument(policyDoc, governance.DefaultRegistry(), commands); err != nil {
		return Snapshot{}, fmt.Errorf("validate Policy Graph: %w", err)
	}
	if org.ID == "" || org.Version < 1 || policy.ID == "" || policy.Version < 1 {
		return Snapshot{}, fmt.Errorf("organization and policy graph identities are required")
	}
	s := Snapshot{
		Organization: org, Policy: policy,
		Roles:           append([]governance.Role(nil), org.Roles...),
		RoleAssignments: append([]governance.RoleAssignment(nil), org.RoleAssignments...),
	}

	roleByID := make(map[string]bool, len(org.Roles))
	for _, role := range org.Roles {
		roleByID[role.ID] = true
	}
	for _, p := range org.Participants {
		subject := Subject{ID: p.ID, Kind: p.Kind, DisplayName: p.DisplayName, Status: p.Status, Attributes: p.Attributes}
		for _, assignment := range org.RoleAssignments {
			if assignment.ParticipantID == p.ID && assignment.Status == "active" && roleByID[assignment.RoleID] {
				subject.Roles = append(subject.Roles, assignment.RoleID)
			}
		}
		sort.Strings(subject.Roles)
		s.Subjects = append(s.Subjects, subject)
	}
	seenSubjects := make(map[string]bool, len(s.Subjects))
	for _, subject := range s.Subjects {
		seenSubjects[subject.ID] = true
	}
	for _, subject := range systemSubjects {
		if !validIdentifier(subject.ID) || subject.Kind != "service" || subject.Status != "active" {
			return Snapshot{}, fmt.Errorf("technical subject %q must have a valid ID, kind=service and status=active", subject.ID)
		}
		if seenSubjects[subject.ID] {
			return Snapshot{}, fmt.Errorf("technical subject %q duplicates an Organization Graph participant", subject.ID)
		}
		seenSubjects[subject.ID] = true
		s.Subjects = append(s.Subjects, subject)
	}

	s.Operations = append(s.Operations, operations...)
	sort.Slice(s.Operations, func(i, j int) bool { return s.Operations[i].ID < s.Operations[j].ID })

	typeSeen := map[string]bool{}
	for _, resource := range []string{"subject", "role", "role_assignment"} {
		typeSeen[resource] = true
		s.ObjectTypes = append(s.ObjectTypes, ObjectType{ID: resource, Description: "IAC identity object", Source: "IAC"})
	}
	// Domain objects already represented by SisFlow PostgreSQL tables. Their
	// operations are registered separately by their owning domain services.
	domainObjects := []ObjectType{
		{ID: "conversation", Description: "AI conversation", Source: "public.ai_conversations"},
		{ID: "conversation_message", Description: "Conversation message", Source: "public.ai_conversation_messages"},
		{ID: "memory", Description: "AI memory record", Source: "public.ai_memories"},
		{ID: "intervention", Description: "AI intervention", Source: "public.ai_interventions"},
		{ID: "governance_interaction", Description: "Inter-role Governance interaction", Source: "public.governance_interactions"},
		{ID: "notification", Description: "User notification", Source: "public.notifications"},
		{ID: "policy_document", Description: "Published subject-matter policy document", Source: "public.policy_registry_documents"},
		{ID: "policy_decision", Description: "Subject-matter Policy Engine decision", Source: "public.policy_decisions"},
	}
	for _, item := range domainObjects {
		typeSeen[item.ID] = true
		s.ObjectTypes = append(s.ObjectTypes, item)
	}
	for _, rule := range policy.Rules {
		resource := strings.TrimSpace(rule.Resource)
		if resource == "" || resource == "*" {
			continue
		}
		resource = strings.TrimSuffix(resource, ".*")
		if !validIdentifier(resource) {
			return Snapshot{}, fmt.Errorf("policy rule %q has invalid resource pattern %q", rule.ID, rule.Resource)
		}
		if !typeSeen[resource] {
			typeSeen[resource] = true
			s.ObjectTypes = append(s.ObjectTypes, ObjectType{ID: resource, Description: "Object type referenced by Policy Graph", Source: "Policy Graph"})
		}
	}
	sort.Slice(s.ObjectTypes, func(i, j int) bool { return s.ObjectTypes[i].ID < s.ObjectTypes[j].ID })

	operationSet := map[string]bool{}
	for _, op := range s.Operations {
		operationSet[op.ID] = true
	}
	for _, rule := range policy.Rules {
		if !operationSet[rule.Command] {
			return Snapshot{}, fmt.Errorf("policy rule %q references unregistered operation %q", rule.ID, rule.Command)
		}
		privilege := Privilege{
			ID: rule.ID, RoleID: rule.SubjectRole, OperationID: rule.Command,
			Resource: rule.Resource, Effect: rule.Effect, Priority: rule.Priority,
			TargetRole: rule.TargetRole, TargetKind: rule.TargetKind,
			Conditions: append([]governance.PolicyCondition(nil), rule.Conditions...), SourceRule: rule.ID,
		}
		s.Privileges = append(s.Privileges, privilege)
		s.RolePrivileges = append(s.RolePrivileges, RolePrivilege{RoleID: rule.SubjectRole, PrivilegeID: rule.ID})
	}
	sort.Slice(s.Privileges, func(i, j int) bool { return s.Privileges[i].ID < s.Privileges[j].ID })
	sort.Slice(s.RolePrivileges, func(i, j int) bool {
		if s.RolePrivileges[i].RoleID == s.RolePrivileges[j].RoleID {
			return s.RolePrivileges[i].PrivilegeID < s.RolePrivileges[j].PrivilegeID
		}
		return s.RolePrivileges[i].RoleID < s.RolePrivileges[j].RoleID
	})
	return s, nil
}
