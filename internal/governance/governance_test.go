package governance

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func sampleWorkflow() WorkflowGraph {
	return WorkflowGraph{ContractVersion: 1, ID: "sample-workflow", Version: 1, Entry: "start", Nodes: []WorkflowNode{{ID: "start", Kind: "start"}, {ID: "work", Kind: "stage"}, {ID: "done", Kind: "terminal"}}, Transitions: []WorkflowTransition{{ID: "start-work", From: "start", To: "work", Command: "workflow.advance", Condition: TransitionCondition{Type: "always"}}, {ID: "work-done", From: "work", To: "done", Command: "process.complete", Condition: TransitionCondition{Type: "context_equals", Path: "approved", Value: true}}}}
}
func sampleDoc(t *testing.T, kind GraphType, id string, version int, definition any) Document {
	t.Helper()
	raw, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	return Document{ContractVersion: 1, GraphType: kind, ID: id, Version: version, Definition: raw}
}

func TestResolveGovernancePrincipalRejectsLegacyLocalUser(t *testing.T) {
	org := OrganizationGraph{ContractVersion: 1, ID: "org", Version: 7,
		Participants:    []Participant{{ID: "owner", Kind: "agent", DisplayName: "Owner", Status: "active"}},
		Roles:           []Role{{ID: "owner", Name: "Owner", AuthorityLevel: 100}},
		RoleAssignments: []RoleAssignment{{ID: "owner-assignment", ParticipantID: "owner", RoleID: "owner", Status: "active"}},
	}
	if _, err := resolveGovernancePrincipal(org, "local-user", "workflow.test"); err == nil {
		t.Fatal("legacy local-user must not resolve as a Governance principal")
	}
	principal, err := resolveGovernancePrincipal(org, "owner", "workflow.test")
	if err != nil {
		t.Fatalf("active Organization Graph participant should resolve: %v", err)
	}
	if principal.ID != "owner" || principal.Role != "owner" {
		t.Fatalf("unexpected resolved principal: %+v", principal)
	}
}

func TestWorkflowValidationAndResolve(t *testing.T) {
	g := sampleWorkflow()
	raw, _ := json.Marshal(g)
	doc := Document{ContractVersion: 1, GraphType: GraphWorkflow, ID: g.ID, Version: g.Version, Definition: raw}
	if err := ValidateDocument(doc, nil, nil); err != nil {
		t.Fatalf("valid graph rejected: %v", err)
	}
	tr, err := NewWorkflowRuntime(nil).Resolve(g, "work", "process.complete", map[string]any{"approved": true})
	if err != nil {
		t.Fatal(err)
	}
	if tr.To != "done" {
		t.Fatalf("got target %q", tr.To)
	}
	if _, err = NewWorkflowRuntime(nil).Resolve(g, "work", "workflow.advance", nil); err == nil || !strings.Contains(err.Error(), "no matching workflow transition") {
		t.Fatalf("expected explicit no-fallback error, got %v", err)
	}
}
func TestWorkflowRejectsUnregisteredCommandAndUnreachableNode(t *testing.T) {
	g := sampleWorkflow()
	g.Transitions[0].Command = "shell.exec"
	if err := validateWorkflow(g, DefaultCommands()); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("expected unknown command rejection, got %v", err)
	}
	g = sampleWorkflow()
	g.Nodes = append(g.Nodes, WorkflowNode{ID: "orphan", Kind: "stage"})
	g.Transitions = append(g.Transitions, WorkflowTransition{ID: "orphan-done", From: "orphan", To: "done", Command: "process.complete", Condition: TransitionCondition{Type: "always"}})
	if err := validateWorkflow(g, DefaultCommands()); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("expected unreachable node rejection, got %v", err)
	}
}
func TestDocumentRejectsUnknownFields(t *testing.T) {
	raw := []byte(`{"contract_version":1,"graph_type":"workflow","graph_id":"wf","version":1,"definition":{"contract_version":1,"graph_id":"wf","version":1,"entry":"s","nodes":[],"transitions":[]},"extra":true}`)
	if _, err := DecodeDocument(raw); err == nil {
		t.Fatal("unknown envelope field was accepted")
	}
}
func TestOrganizationReferences(t *testing.T) {
	g := OrganizationGraph{ContractVersion: 1, ID: "org", Version: 1, Participants: []Participant{{ID: "owner", Kind: "human", DisplayName: "Owner", Status: "active"}}, Roles: []Role{{ID: "owner-role", Name: "Owner", AuthorityLevel: 100}}, RoleAssignments: []RoleAssignment{{ID: "owner-assignment", ParticipantID: "owner", RoleID: "owner-role", Status: "active"}}, Relationships: []Relationship{{ID: "r1", From: "owner", To: "missing", Kind: "delegates_to", RoleID: "owner-role"}}}
	if err := validateOrganization(g); err == nil || !strings.Contains(err.Error(), "unknown participant") {
		t.Fatalf("expected bad participant reference, got %v", err)
	}
}
func TestPolicyDefaultDenyPriorityAndSuperuser(t *testing.T) {
	g := PolicyGraph{ContractVersion: 1, ID: "policy", Version: 1, Rules: []PolicyRule{{ID: "allow-report", SubjectRole: "executor", Command: "assignment.report_blocked", Resource: "assignment.*", Effect: "allow", Priority: 10}, {ID: "deny-specific", SubjectRole: "executor", Command: "assignment.report_blocked", Resource: "assignment.secret", Effect: "deny", Priority: 10}}}
	if err := validatePolicy(g, DefaultCommands()); err != nil {
		t.Fatal(err)
	}
	engine := PolicyEngine{}
	trustedExecutor := Principal{Role: "executor", Roles: []string{"executor"}, trusted: true}
	if d := engine.Evaluate(g, trustedExecutor, "assignment.report_blocked", "assignment.123", nil); !d.Allowed {
		t.Fatalf("expected allow, got %+v", d)
	}
	if d := engine.Evaluate(g, trustedExecutor, "assignment.report_blocked", "assignment.secret", nil); d.Allowed || d.RuleID != "deny-specific" {
		t.Fatalf("deny must win priority tie, got %+v", d)
	}
	if d := engine.Evaluate(g, Principal{Role: "unknown", trusted: true}, "assignment.report_blocked", "assignment.123", nil); d.Allowed {
		t.Fatalf("default must deny, got %+v", d)
	}
	invalid := g
	invalid.Rules = append(invalid.Rules, PolicyRule{ID: "bad-rule", SubjectRole: "executor", Command: "not.registered", Resource: "*", Effect: "allow"})
	if d := engine.Evaluate(invalid, trustedExecutor, "assignment.report_blocked", "assignment.123", nil); d.Allowed {
		t.Fatalf("invalid policy must fail closed, got %+v", d)
	}
	if d := engine.Evaluate(g, Principal{Role: "owner", Authority: "superuser", trusted: true}, "anything", "anything", nil); !d.Allowed {
		t.Fatalf("trusted superuser must be allowed, got %+v", d)
	}
}
func TestPolicyWildcardSubjectRoleIsScopedByConditions(t *testing.T) {
	policy := PolicyGraph{ContractVersion: 1, ID: "policy", Version: 1, Rules: []PolicyRule{{
		ID: "agents-read-process", SubjectRole: "*", Command: "process.read", Resource: "workflow.*", Effect: "allow", Priority: 100,
		Conditions: []PolicyCondition{{Path: "actor.kind", Operator: "equals", Value: "agent"}},
	}}}
	if err := validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("wildcard subject role should validate: %v", err)
	}
	principal := Principal{Role: "arbitrary_runtime_role", Roles: []string{"arbitrary_runtime_role"}, trusted: true}
	if decision := (PolicyEngine{}).Evaluate(policy, principal, "process.read", "workflow.management", map[string]any{"actor": map[string]any{"kind": "agent"}}); !decision.Allowed {
		t.Fatalf("dynamic agent role should match scoped wildcard: %+v", decision)
	}
	if decision := (PolicyEngine{}).Evaluate(policy, principal, "process.read", "workflow.management", map[string]any{"actor": map[string]any{"kind": "human"}}); decision.Allowed {
		t.Fatalf("human participant must not match agent-only rule: %+v", decision)
	}
}

func TestCommandRegistryIsClosed(t *testing.T) {
	r := DefaultCommands()
	if _, ok := r.Lookup("assignment.create"); !ok {
		t.Fatal("expected registered command")
	}
	if _, ok := r.Lookup("arbitrary.exec"); ok {
		t.Fatal("arbitrary command must not be registered")
	}
	if err := r.Register(CommandDescriptor{ID: "assignment.create", Description: "duplicate"}); err == nil {
		t.Fatal("duplicate command must fail")
	}
	if err := r.Register(CommandDescriptor{ID: "custom.command", Description: "bad state", ExecutionState: "auto_execute"}); err == nil {
		t.Fatal("unknown execution state must fail")
	}
	if d, ok := r.Lookup("assignment.create"); !ok || d.ExecutionState != "contract_only" {
		t.Fatalf("business commands must remain contract-only: %+v", d)
	}
	if d, ok := r.Lookup("workflow.advance"); !ok || d.ExecutionState != "runtime_control" {
		t.Fatalf("workflow control command must be runtime-control only: %+v", d)
	}
	if d, ok := r.Lookup("process.policy.reauthorize"); !ok || d.ExecutionState != "contract_only" {
		t.Fatalf("policy reauthorization must be registered as a contract-only command: %+v", d)
	}
	policy := PolicyGraph{ContractVersion: 1, ID: "policy", Version: 1, Rules: []PolicyRule{{
		ID: "owner-can-reauthorize-process-policy", SubjectRole: "owner",
		Command: "process.policy.reauthorize", Resource: "workflow.*", Effect: "allow", Priority: 100,
	}}}
	if err := validatePolicy(policy, r); err != nil {
		t.Fatalf("policy reauthorization rule must validate against the default command registry: %v", err)
	}
}
func TestPolicyConditionAndWildcard(t *testing.T) {
	g := PolicyGraph{ContractVersion: 1, ID: "policy", Version: 1, Rules: []PolicyRule{{ID: "conditional", SubjectRole: "trainer", Command: "assignment.submit_result", Resource: "assignment.*", Effect: "allow", Priority: 5, Conditions: []PolicyCondition{{Path: "assignment.owner", Operator: "equals", Value: "trainer-1"}}}}}
	if err := validatePolicy(g, DefaultCommands()); err != nil {
		t.Fatal(err)
	}
	engine := PolicyEngine{}
	if d := engine.Evaluate(g, Principal{Role: "trainer", trusted: true}, "assignment.submit_result", "assignment.a", map[string]any{"assignment": map[string]any{"owner": "trainer-1"}}); !d.Allowed {
		t.Fatalf("condition should match: %+v", d)
	}
}
func TestAllContractTypesRegistered(t *testing.T) {
	r := DefaultRegistry()
	got := r.Types()
	if len(got) != 3 || got[0] != GraphOrganization || got[1] != GraphPolicy || got[2] != GraphWorkflow {
		t.Fatalf("unexpected graph types: %v", got)
	}
	for _, typ := range got {
		if typ == "" {
			t.Fatal("empty graph type")
		}
	}
}
func TestValidateDocumentChecksEnvelopeMatchesDefinition(t *testing.T) {
	g := sampleWorkflow()
	g.ID = "other"
	doc := sampleDoc(t, GraphWorkflow, "outer", 1, g)
	if err := ValidateDocument(doc, nil, nil); err == nil {
		t.Fatal("envelope/definition identity mismatch must fail")
	}
}

func TestOrganizationRejectsReportingCycle(t *testing.T) {
	g := OrganizationGraph{ContractVersion: 1, ID: "org", Version: 1,
		Participants:    []Participant{{ID: "a", Kind: "human", DisplayName: "A", Status: "active"}, {ID: "b", Kind: "human", DisplayName: "B", Status: "active"}},
		Roles:           []Role{{ID: "r", Name: "Role", AuthorityLevel: 1}},
		RoleAssignments: []RoleAssignment{{ID: "a-role", ParticipantID: "a", RoleID: "r", Status: "active"}, {ID: "b-role", ParticipantID: "b", RoleID: "r", Status: "active"}},
		Relationships:   []Relationship{{ID: "a-reports-b", From: "a", To: "b", Kind: "reports_to"}, {ID: "b-reports-a", From: "b", To: "a", Kind: "reports_to"}},
	}
	if err := validateOrganization(g); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected reporting cycle rejection, got %v", err)
	}
}

func TestAuthorityEngineResolvesActiveRolesAndFailsClosed(t *testing.T) {
	org := OrganizationGraph{ContractVersion: 1, ID: "org", Version: 3,
		Participants: []Participant{
			{ID: "owner", Kind: "human", DisplayName: "Owner", Status: "active"},
			{ID: "agent", Kind: "agent", DisplayName: "AI Core", Status: "active"},
		},
		Roles: []Role{
			{ID: "owner-superuser", Name: "Owner", AuthorityLevel: 100, Authority: "superuser", System: true},
			{ID: "curator", Name: "Curator", AuthorityLevel: 20},
			{ID: "trainer", Name: "Trainer", AuthorityLevel: 20},
		},
		RoleAssignments: []RoleAssignment{
			{ID: "owner-role", ParticipantID: "owner", RoleID: "owner-superuser", Status: "active"},
			{ID: "agent-curator", ParticipantID: "agent", RoleID: "curator", Status: "active"},
			{ID: "agent-trainer", ParticipantID: "agent", RoleID: "trainer", Status: "active", Scope: "course.*"},
		},
		Relationships: []Relationship{{ID: "agent-reports-owner", From: "agent", To: "owner", Kind: "reports_to"}},
	}
	engine := AuthorityEngine{}
	owner, err := engine.ResolvePrincipal(org, "owner", "anything")
	if err != nil || !owner.IsTrusted() || owner.Authority != "superuser" {
		t.Fatalf("owner should resolve as trusted superuser: principal=%+v err=%v", owner, err)
	}
	agent, err := engine.ResolvePrincipal(org, "agent", "course.123")
	if err != nil || len(agent.Roles) != 2 {
		t.Fatalf("agent should resolve both scoped roles: principal=%+v err=%v", agent, err)
	}
	agent, err = engine.ResolvePrincipal(org, "agent", "assignment.123")
	if err != nil || len(agent.Roles) != 1 || agent.Roles[0] != "curator" {
		t.Fatalf("out-of-scope role must not be resolved: principal=%+v err=%v", agent, err)
	}
	if _, err := engine.ResolvePrincipal(org, "missing", "course.123"); err == nil {
		t.Fatal("unknown participant must be rejected")
	}
	untrusted := Principal{ID: "owner", Role: "owner-superuser", Authority: "superuser"}
	if d := (PolicyEngine{}).Evaluate(PolicyGraph{}, untrusted, "x", "y", nil); d.Allowed {
		t.Fatal("caller-supplied superuser fields must not bypass trusted resolution")
	}
}

func TestOrganizationRejectsSuperuserOnAgent(t *testing.T) {
	g := OrganizationGraph{ContractVersion: 1, ID: "org", Version: 1,
		Participants:    []Participant{{ID: "agent", Kind: "agent", DisplayName: "AI", Status: "active"}},
		Roles:           []Role{{ID: "root", Name: "Root", AuthorityLevel: 100, Authority: "superuser", System: true}},
		RoleAssignments: []RoleAssignment{{ID: "root-assignment", ParticipantID: "agent", RoleID: "root", Status: "active"}},
	}
	if err := validateOrganization(g); err == nil || !strings.Contains(err.Error(), "only be assigned to a human") {
		t.Fatalf("superuser role on an agent must be rejected, got %v", err)
	}
}

func TestAuthorityEngineAppliesPolicyAcrossResolvedRoles(t *testing.T) {
	org := OrganizationGraph{ContractVersion: 1, ID: "org", Version: 1,
		Participants:    []Participant{{ID: "ai", Kind: "agent", DisplayName: "AI", Status: "active"}},
		Roles:           []Role{{ID: "curator", Name: "Curator", AuthorityLevel: 20}, {ID: "trainer", Name: "Trainer", AuthorityLevel: 20}},
		RoleAssignments: []RoleAssignment{{ID: "a", ParticipantID: "ai", RoleID: "curator", Status: "active"}, {ID: "b", ParticipantID: "ai", RoleID: "trainer", Status: "active"}},
	}
	policy := PolicyGraph{ContractVersion: 1, ID: "policy", Version: 1, Rules: []PolicyRule{{ID: "trainer-can-submit", SubjectRole: "trainer", Command: "assignment.submit_result", Resource: "assignment.*", Effect: "allow", Priority: 10}}}
	result := (AuthorityEngine{}).Authorize(org, policy, "ai", "assignment.submit_result", "assignment.42", nil)
	if !result.Decision.Allowed || result.Decision.RuleID != "trainer-can-submit" {
		t.Fatalf("expected matching one of the resolved roles to authorize: %+v", result)
	}
	denied := (AuthorityEngine{}).Authorize(org, policy, "ai", "assignment.create", "assignment.42", nil)
	if denied.Decision.Allowed || !strings.Contains(denied.Decision.Reason, "default deny") {
		t.Fatalf("unmatched command must be denied: %+v", denied)
	}
}

func TestPolicyRecipientConstraintsAndV3AuthorityModel(t *testing.T) {
	org := OrganizationGraph{
		ContractVersion: 1, ID: "org-v3", Version: 3,
		Participants: []Participant{
			{ID: "owner", Kind: "agent", DisplayName: "Owner", Status: "active"},
			{ID: "trainer", Kind: "agent", DisplayName: "Trainer", Status: "active"},
			{ID: "curator", Kind: "agent", DisplayName: "Curator", Status: "active"},
			{ID: "sissy", Kind: "human", DisplayName: "Сисси", Status: "active"},
		},
		Roles: []Role{
			{ID: "owner", Name: "Owner", AuthorityLevel: 100, System: true},
			{ID: "trainer", Name: "Trainer", AuthorityLevel: 60, System: true},
			{ID: "curator", Name: "Curator", AuthorityLevel: 60, System: true},
			{ID: "learner", Name: "Learner", AuthorityLevel: 10},
		},
		RoleAssignments: []RoleAssignment{
			{ID: "owner-assignment", ParticipantID: "owner", RoleID: "owner", Status: "active"},
			{ID: "trainer-assignment", ParticipantID: "trainer", RoleID: "trainer", Status: "active"},
			{ID: "curator-assignment", ParticipantID: "curator", RoleID: "curator", Status: "active"},
			{ID: "learner-assignment", ParticipantID: "sissy", RoleID: "learner", Status: "active"},
		},
	}
	policy := PolicyGraph{ContractVersion: 1, ID: "policy-v3", Version: 3, Rules: []PolicyRule{
		{ID: "owner-agent-target", SubjectRole: "owner", Command: "assignment.create", Resource: "assignment.*", Effect: "allow", Priority: 100, TargetKind: "agent"},
		{ID: "owner-learner-target", SubjectRole: "owner", Command: "assignment.create", Resource: "assignment.*", Effect: "allow", Priority: 100, TargetRole: "learner"},
		{ID: "owner-no-self", SubjectRole: "owner", Command: "assignment.create", Resource: "assignment.*", Effect: "deny", Priority: 200, TargetRole: "owner"},
		{ID: "trainer-agent-target", SubjectRole: "trainer", Command: "assignment.create", Resource: "assignment.*", Effect: "allow", Priority: 100, TargetKind: "agent"},
		{ID: "trainer-learner-target", SubjectRole: "trainer", Command: "assignment.create", Resource: "assignment.*", Effect: "allow", Priority: 100, TargetRole: "learner"},
		{ID: "trainer-no-owner", SubjectRole: "trainer", Command: "assignment.create", Resource: "assignment.*", Effect: "deny", Priority: 200, TargetRole: "owner"},
	}}
	if err := validateOrganization(org); err != nil {
		t.Fatalf("organization invalid: %v", err)
	}
	if err := validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("policy invalid: %v", err)
	}
	engine := AuthorityEngine{}
	owner, err := engine.ResolvePrincipal(org, "owner", "assignment.123")
	if err != nil {
		t.Fatal(err)
	}
	if owner.Authority == "superuser" {
		t.Fatal("v3 Owner must use explicit policy rules, not superuser bypass")
	}
	cases := []struct {
		actor, recipient string
		want             bool
	}{
		{"owner", "trainer", true}, {"owner", "sissy", true},
		{"trainer", "curator", true}, {"trainer", "sissy", true},
		{"trainer", "owner", false}, {"owner", "owner", false},
	}
	for _, tc := range cases {
		result := engine.AuthorizeForRecipient(org, policy, tc.actor, tc.recipient, "assignment.create", "assignment.123", nil)
		if result.Decision.Allowed != tc.want {
			t.Errorf("%s -> %s: allowed=%v, want %v (%s)", tc.actor, tc.recipient, result.Decision.Allowed, tc.want, result.Decision.Reason)
		}
	}
}

func TestV3ExampleGraphsValidateAndAuthorizeRecipients(t *testing.T) {
	orgBytes, err := os.ReadFile("../../governance/examples/v1/organization-v3.example.json")
	if err != nil {
		t.Fatal(err)
	}
	policyBytes, err := os.ReadFile("../../governance/examples/v1/policy-v3.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var org OrganizationGraph
	var policy PolicyGraph
	if err = json.Unmarshal(orgBytes, &org); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(policyBytes, &policy); err != nil {
		t.Fatal(err)
	}
	if err = validateOrganization(org); err != nil {
		t.Fatalf("Organization v3: %v", err)
	}
	if err = validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("Policy v3: %v", err)
	}
	for _, tc := range []struct {
		actor, recipient, command string
		allowed                   bool
	}{
		{"owner", "trainer", "assignment.create", true},
		{"owner", "sissy", "assignment.create", true},
		{"trainer", "curator", "assignment.create", true},
		{"trainer", "sissy", "assignment.create", true},
		{"trainer", "owner", "assignment.create", false},
		{"owner", "owner", "assignment.create", false},
		{"trainer", "owner", "governance.message.send", true},
		{"sissy", "trainer", "assignment.create", false},
	} {
		result := (AuthorityEngine{}).AuthorizeForRecipient(org, policy, tc.actor, tc.recipient, tc.command, "assignment.*", nil)
		if result.Decision.Allowed != tc.allowed {
			t.Errorf("%s -> %s (%s): allowed=%v, want %v; %s", tc.actor, tc.recipient, tc.command, result.Decision.Allowed, tc.allowed, result.Decision.Reason)
		}
	}
	owner, err := (AuthorityEngine{}).ResolvePrincipal(org, "owner", "assignment.123")
	if err != nil {
		t.Fatal(err)
	}
	if owner.Authority == "superuser" {
		t.Fatal("v3 Owner must be authorized by explicit policy, not superuser bypass")
	}
}

func TestOrganizationV5IncludesMethodologyDepartmentAndPreservesV4Participants(t *testing.T) {
	orgRaw, err := os.ReadFile("../../governance/examples/v1/organization-v5.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var org OrganizationGraph
	if err := json.Unmarshal(orgRaw, &org); err != nil {
		t.Fatal(err)
	}
	if err := validateOrganization(org); err != nil {
		t.Fatalf("organization v5 invalid: %v", err)
	}
	if org.Version != 5 {
		t.Fatalf("expected organization v5, got %d", org.Version)
	}
	for _, id := range []string{"owner", "curator", "trainer", "psychologist", "content-provider", "girlfriend", "sissy", "methodology-head"} {
		found := false
		for _, participant := range org.Participants {
			if participant.ID == id {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("participant %q was not preserved/added", id)
		}
	}
	if len(org.Departments) != 1 || org.Departments[0].ID != "methodology" {
		t.Fatalf("unexpected departments: %+v", org.Departments)
	}
	if org.Departments[0].HeadParticipantID != "methodology-head" {
		t.Fatalf("wrong department head: %+v", org.Departments[0])
	}
}

func TestMethodologyPolicyIsDepartmentScopedAndOwnerRetainsOverride(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/policy-v12.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var policy PolicyGraph
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	if err := validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("policy v12 invalid: %v", err)
	}
	engine := PolicyEngine{}
	head := Principal{ID: "methodology-head", Role: "methodology_head", trusted: true}
	if d := engine.Evaluate(policy, head, "methodology.standard.set", "department.methodology", nil); !d.Allowed {
		t.Fatalf("department head should set standards in own department: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "methodology.standard.set", "department.other", nil); d.Allowed {
		t.Fatalf("department head must not act in another department: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "methodology.department.override", "department.methodology", nil); d.Allowed {
		t.Fatalf("department head must not override own decisions: %+v", d)
	}
	owner := Principal{ID: "owner", Role: "owner", trusted: true}
	if d := engine.Evaluate(policy, owner, "methodology.department.override", "department.methodology", nil); !d.Allowed {
		t.Fatalf("Owner must retain override authority: %+v", d)
	}
}

func TestOrganizationV6ContainsFourPeerDepartmentsAndDirectOwnerReporting(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/organization-v6.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var org OrganizationGraph
	if err := json.Unmarshal(raw, &org); err != nil {
		t.Fatal(err)
	}
	if err := validateOrganization(org); err != nil {
		t.Fatalf("organization v6 invalid: %v", err)
	}
	if org.Version != 6 {
		t.Fatalf("expected organization v6, got %d", org.Version)
	}
	want := map[string]string{"regime_control": "regime-control-head", "methodology": "methodology-head", "profile_block": "profile-block-head", "administrative_apparatus": "administrative-apparatus-head"}
	if len(org.Departments) != len(want) {
		t.Fatalf("expected four departments, got %d", len(org.Departments))
	}
	reportsToOwner := map[string]bool{}
	for _, rel := range org.Relationships {
		if rel.Kind == "reports_to" && rel.To == "owner" {
			reportsToOwner[rel.From] = true
		}
	}
	for dept, head := range want {
		found := false
		for _, d := range org.Departments {
			if d.ID == dept && d.HeadParticipantID == head {
				found = true
				if d.ParentDepartmentID != nil {
					t.Errorf("department %s must not have an intermediate parent", dept)
				}
			}
		}
		if !found {
			t.Errorf("department %s with head %s missing", dept, head)
		}
		if !reportsToOwner[head] {
			t.Errorf("department head %s must report directly to Owner", head)
		}
	}
}

func TestRegimeControlPolicyScopeAndOwnerOverride(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/policy-v13.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var policy PolicyGraph
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	if err := validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("policy v13 invalid: %v", err)
	}
	engine := PolicyEngine{}
	head := Principal{ID: "regime-control-head", Role: "regime_control_head", trusted: true}
	if d := engine.Evaluate(policy, head, "regime_control.violation.review", "code.violation.rule-1", nil); !d.Allowed {
		t.Fatalf("control head must review Code violations: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "regime_control.violation.review", "other.department", nil); d.Allowed {
		t.Fatalf("control head must not review outside Code violation scope: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "regime_control.sanction.issue", "code.violation.rule-1", nil); !d.Allowed {
		t.Fatalf("control head must issue Code-prescribed sanctions: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "regime_control.violation.escalate", "uncodified.violation.custom", nil); !d.Allowed {
		t.Fatalf("control head must escalate uncodified violations to Owner: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "regime_control.decision.override", "department.regime_control", nil); d.Allowed {
		t.Fatalf("control head must not override its own decisions: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "regime_control.code.approve", "code.amendment-1", nil); d.Allowed {
		t.Fatalf("control head must not approve Code changes: %+v", d)
	}
	if d := engine.Evaluate(policy, head, "department.decision.override", "department.regime_control", nil); d.Allowed {
		t.Fatalf("control head must not override any department decision: %+v", d)
	}
	owner := Principal{ID: "owner", Role: "owner", trusted: true}
	if d := engine.Evaluate(policy, owner, "regime_control.decision.override", "department.regime_control", nil); !d.Allowed {
		t.Fatalf("Owner must retain override authority: %+v", d)
	}
	if d := engine.Evaluate(policy, owner, "regime_control.code.approve", "code.amendment-1", nil); !d.Allowed {
		t.Fatalf("Owner must approve Code changes: %+v", d)
	}
	if d := engine.Evaluate(policy, owner, "department.decision.override", "department.profile_block", nil); !d.Allowed {
		t.Fatalf("Owner must retain override authority over every department: %+v", d)
	}
}

func TestDepartmentHeadsCanExchangeGovernanceRequestsWithoutDepartmentAuthority(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/policy-v14.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var policy PolicyGraph
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	if policy.Version != 14 {
		t.Fatalf("expected policy v14, got %d", policy.Version)
	}
	if err := validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("policy v14 invalid: %v", err)
	}
	engine := PolicyEngine{}
	roles := []string{"methodology_head", "regime_control_head", "profile_block_head", "administrative_apparatus_head"}
	for _, sourceRole := range roles {
		principal := Principal{Role: sourceRole, Roles: []string{sourceRole}, trusted: true}
		for _, targetRole := range roles {
			if sourceRole == targetRole {
				continue
			}
			for _, command := range []string{"governance.request.send", "governance.report.submit"} {
				if decision := engine.EvaluateForRecipient(policy, principal, command, "interaction.peer", nil, "agent", []string{targetRole}); !decision.Allowed {
					t.Errorf("role %s must be allowed %s to peer role %s: %+v", sourceRole, command, targetRole, decision)
				}
			}
		}
		for _, command := range []string{"assignment.create", "directive.issue", "governance.message.send", "governance.consultation.open"} {
			if decision := engine.EvaluateForRecipient(policy, principal, command, "interaction.peer", nil, "agent", []string{"profile_block_head"}); decision.Allowed {
				t.Errorf("role %s must not receive %s through policy v14", sourceRole, command)
			}
		}
		if decision := engine.EvaluateForRecipient(policy, principal, "governance.request.send", "interaction.peer", nil, "agent", []string{"trainer"}); decision.Allowed {
			t.Errorf("role %s must not send department requests to non-head role trainer", sourceRole)
		}
	}
}

func TestOrganizationV7DepartmentHeadsResolveForGovernanceInteractions(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/organization-v7.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var org OrganizationGraph
	if err := json.Unmarshal(raw, &org); err != nil {
		t.Fatal(err)
	}
	if err := validateOrganization(org); err != nil {
		t.Fatalf("organization v7 invalid: %v", err)
	}
	if org.Version != 7 {
		t.Fatalf("expected organization v7, got %d", org.Version)
	}
	want := map[string]string{
		"methodology-head":              "methodology_head",
		"regime-control-head":           "regime_control_head",
		"profile-block-head":            "profile_block_head",
		"administrative-apparatus-head": "administrative_apparatus_head",
	}
	policyRaw, err := os.ReadFile("../../governance/examples/v1/policy-v14.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var policy PolicyGraph
	if err := json.Unmarshal(policyRaw, &policy); err != nil {
		t.Fatal(err)
	}
	decision := (AuthorityEngine{}).AuthorizeForRecipient(org, policy, "owner", "profile-block-head", "governance.request.send", "interaction.*", map[string]any{"interaction_type": "request", "recipient_id": "profile-block-head"})
	if !decision.Decision.Allowed {
		t.Fatalf("Owner must be able to send a Governance request to the Profile Block head: %+v", decision.Decision)
	}

	for participantID, roleID := range want {
		principal, err := (AuthorityEngine{}).ResolvePrincipal(org, participantID, "interaction.*")
		if err != nil {
			t.Errorf("department head %q must resolve for Governance interactions: %v", participantID, err)
			continue
		}
		found := false
		for _, assignedRole := range principal.Roles {
			if assignedRole == roleID {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("participant %q resolved without expected role %q: %v", participantID, roleID, principal.Roles)
		}
	}
}
