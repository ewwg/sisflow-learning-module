package iac

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
)

func loadExample[T any](t *testing.T, path string) T {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func testService(t *testing.T) (*Service, *MemorySnapshotStore, *MemoryAudit) {
	t.Helper()
	org := loadExample[governance.OrganizationGraph](t, "../../governance/examples/v1/organization-v4.example.json")
	policy := loadExample[governance.PolicyGraph](t, "../../governance/examples/v1/policy-v11.example.json")
	snapshot, err := BuildSnapshot(org, policy, governance.DefaultCommands())
	if err != nil {
		t.Fatal(err)
	}
	store := &MemorySnapshotStore{Current: snapshot}
	objects := MemoryObjectStore{
		"workflow:process-1":      {Ref: ObjectRef{Type: "workflow", ID: "process-1"}},
		"assignment:assignment-1": {Ref: ObjectRef{Type: "assignment", ID: "assignment-1"}},
	}
	audit := &MemoryAudit{}
	resolver := SnapshotObjectResolver{Snapshots: store, Domain: objects}
	permissions := StaticRolePermissions{
		"owner":            {"workflow.advance", "workflow.start", "process.complete", "assignment.create", "governance.message.send"},
		"curator":          {"directive.issue"},
		"trainer":          {"assignment.start"},
		"psychologist":     {"governance.message.send"},
		"content_provider": {"assignment.start"},
	}
	return &Service{Identity: MemoryIdentity("owner"), Snapshots: store, Objects: resolver, Audit: audit, Roles: store, RolePermissions: permissions}, store, audit
}

func TestBuildSnapshotUsesPublishedSisFlowCatalogs(t *testing.T) {
	svc, _, _ := testService(t)
	snapshot, err := svc.Snapshots.LoadSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Subjects) != 7 {
		t.Fatalf("subjects=%d, want 7", len(snapshot.Subjects))
	}
	if len(snapshot.Operations) < 26 {
		t.Fatalf("operations=%d", len(snapshot.Operations))
	}
	if len(snapshot.Roles) != 7 {
		t.Fatalf("roles=%d, want 7", len(snapshot.Roles))
	}
	if len(snapshot.RoleAssignments) != 7 {
		t.Fatalf("role assignments=%d, want 7", len(snapshot.RoleAssignments))
	}
	if len(snapshot.Privileges) != 105 {
		t.Fatalf("privileges=%d, want policy-v11 rules 105", len(snapshot.Privileges))
	}
	if len(snapshot.RolePrivileges) != 105 {
		t.Fatalf("role privilege links=%d", len(snapshot.RolePrivileges))
	}
	found := false
	for _, p := range snapshot.Privileges {
		if p.SourceRule == "owner-cannot-assign-self" && p.Effect == "deny" {
			found = true
		}
	}
	if !found {
		t.Fatal("explicit Owner self-assignment deny was not imported")
	}
}

func TestAuthorizeOwnerWorkflowAndDefaultDeny(t *testing.T) {
	svc, _, audit := testService(t)
	allow, err := svc.Authorize(context.Background(), AccessRequest{Operation: Operation{ID: "workflow.advance"}, Object: ObjectRef{Type: "workflow", ID: "process-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if allow.Effect != EffectAllow {
		t.Fatalf("decision=%+v", allow)
	}
	deny, err := svc.Authorize(context.Background(), AccessRequest{Operation: Operation{ID: "identity.role.assign"}, Object: ObjectRef{Type: "role_assignment", ID: "sissy.trainer"}})
	if err != nil {
		t.Fatal(err)
	}
	if deny.Effect != EffectDeny {
		t.Fatalf("unconfigured role assignment must default deny: %+v", deny)
	}
	if len(audit.Decisions) != 2 {
		t.Fatalf("audit decisions=%d", len(audit.Decisions))
	}
}

func TestAuthorizeUsesServerIdentityNotRequestActor(t *testing.T) {
	svc, _, _ := testService(t)
	svc.Identity = MemoryIdentity("sissy")
	decision, err := svc.Authorize(context.Background(), AccessRequest{Operation: Operation{ID: "workflow.advance"}, Object: ObjectRef{Type: "workflow", ID: "process-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != EffectDeny {
		t.Fatalf("learner must not advance workflow: %+v", decision)
	}
}

func TestAuthorizeRejectsUnknownObject(t *testing.T) {
	svc, _, _ := testService(t)
	decision, err := svc.Authorize(context.Background(), AccessRequest{Operation: Operation{ID: "workflow.advance"}, Object: ObjectRef{Type: "workflow", ID: "not-found"}})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != EffectDeny {
		t.Fatalf("unknown object must deny: %+v", decision)
	}
}

func TestRoleChangeRequiresExplicitPolicyGrant(t *testing.T) {
	svc, _, _ := testService(t)
	if err := svc.AssignRole(context.Background(), "sissy", "trainer", "", "owner"); err == nil {
		t.Fatal("role assignment must not be possible without an explicit Policy Graph privilege")
	}
}

func TestAuthorizeResolvesRecipientFromOrganizationGraph(t *testing.T) {
	svc, _, _ := testService(t)
	allowed, err := svc.Authorize(context.Background(), AccessRequest{
		Operation: Operation{ID: "assignment.create"},
		Object:    ObjectRef{Type: "assignment", ID: "assignment-1"},
		Context:   AccessContext{TargetSubjectID: "trainer"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if allowed.Effect != EffectAllow {
		t.Fatalf("Owner should be allowed to assign active agent: %+v", allowed)
	}

	denied, err := svc.Authorize(context.Background(), AccessRequest{
		Operation: Operation{ID: "assignment.create"},
		Object:    ObjectRef{Type: "assignment", ID: "assignment-1"},
		Context:   AccessContext{TargetSubjectID: "owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if denied.Effect != EffectDeny || denied.PolicyRuleID != "owner-cannot-assign-self" {
		t.Fatalf("Owner self-assignment must match explicit deny: %+v", denied)
	}
}

func TestAuthorizeEnforcesRoleAssignmentScope(t *testing.T) {
	svc, store, _ := testService(t)
	org := store.Current.Organization
	for i := range org.RoleAssignments {
		if org.RoleAssignments[i].ParticipantID == "owner" {
			org.RoleAssignments[i].Scope = "workflow.other"
		}
	}
	store.Current.Organization = org
	decision, err := svc.Authorize(context.Background(), AccessRequest{
		Operation: Operation{ID: "workflow.advance"},
		Object:    ObjectRef{Type: "workflow", ID: "process-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != EffectDeny {
		t.Fatalf("out-of-scope role assignment must deny: %+v", decision)
	}
}

func TestPinnedGraphVersionsAreRequiredWhenSupplied(t *testing.T) {
	svc, _, _ := testService(t)
	decision, err := svc.Authorize(context.Background(), AccessRequest{
		Operation: Operation{ID: "workflow.advance"},
		Object:    ObjectRef{Type: "workflow", ID: "process-1"},
		Context: AccessContext{
			OrganizationGraphID: "sisflow-organization", OrganizationVersion: 3,
			PolicyGraphID: "sisflow-ai-governance-policy", PolicyVersion: 11,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != EffectIndeterminate {
		t.Fatalf("unavailable pinned graph version must be indeterminate: %+v", decision)
	}
}

func TestDomainCatalogRegistrationDoesNotGrantPrivilege(t *testing.T) {
	svc, _, _ := testService(t)
	catalog := NewCatalogRegistry()
	if err := catalog.RegisterObjectType(ObjectType{ID: "conversation", Description: "SisFlow conversation"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.RegisterOperation(Operation{ID: "conversation.read", Description: "Read a conversation"}); err != nil {
		t.Fatal(err)
	}
	svc.Catalog = catalog
	svc.Objects = MemoryObjectStore{"conversation:conv-1": {Ref: ObjectRef{Type: "conversation", ID: "conv-1"}}}
	decision, err := svc.Authorize(context.Background(), AccessRequest{
		Operation: Operation{ID: "conversation.read"},
		Object:    ObjectRef{Type: "conversation", ID: "conv-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != EffectDeny {
		t.Fatalf("registration alone must not grant access: %+v", decision)
	}
}

func TestTechnicalPrincipalIsExplicitAndGetsNoImplicitRole(t *testing.T) {
	org := loadExample[governance.OrganizationGraph](t, "../../governance/examples/v1/organization-v4.example.json")
	policy := loadExample[governance.PolicyGraph](t, "../../governance/examples/v1/policy-v11.example.json")
	snapshot, err := BuildSnapshotWithSystemSubjects(org, policy, governance.DefaultCommands(), []Subject{
		{ID: "local-user", Kind: "service", DisplayName: "Local Governance API", Status: "active"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var found *Subject
	for i := range snapshot.Subjects {
		if snapshot.Subjects[i].ID == "local-user" {
			found = &snapshot.Subjects[i]
			break
		}
	}
	if found == nil {
		t.Fatal("configured technical principal was not registered")
	}
	if len(found.Roles) != 0 {
		t.Fatalf("technical principal received implicit roles: %v", found.Roles)
	}
}

func TestCallerCannotSpoofActorOrTargetAttributes(t *testing.T) {
	svc, _, _ := testService(t)
	svc.Identity = MemoryIdentity("sissy")
	decision, err := svc.Authorize(context.Background(), AccessRequest{
		Operation: Operation{ID: "assignment.create"},
		Object:    ObjectRef{Type: "assignment", ID: "assignment-1"},
		Context: AccessContext{Attributes: map[string]any{
			"actor":  map[string]any{"kind": "agent"},
			"target": map[string]any{"kind": "agent", "roles": []string{"trainer"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != EffectDeny {
		t.Fatalf("forged actor/target facts must not authorize: %+v", decision)
	}
}

func TestIACRoleManagementHasNoImplicitPolicyGrant(t *testing.T) {
	svc, _, _ := testService(t)
	svc.Identity = MemoryIdentity("sissy")
	decision, err := svc.Authorize(context.Background(), AccessRequest{
		Operation: Operation{ID: "identity.role.assign"},
		Object:    ObjectRef{Type: "subject", ID: "sissy"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != EffectDeny || decision.Reason != ErrOperationNotRegistered.Error() {
		t.Fatalf("no policy grant must default deny: %+v", decision)
	}
}

func TestContextIdentitySourceRequiresTrustedServerContext(t *testing.T) {
	source := ContextIdentitySource{}
	if _, err := source.ResolveSubjectID(context.Background()); err == nil {
		t.Fatal("missing trusted identity must fail")
	}
	ctx := WithTrustedSubjectID(context.Background(), "owner")
	id, err := source.ResolveSubjectID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if id != "owner" {
		t.Fatalf("subject=%q", id)
	}
}

func TestOperationRegistryCanBeReplacedByJSONSource(t *testing.T) {
	org := loadExample[governance.OrganizationGraph](t, "../../governance/examples/v1/organization-v4.example.json")
	policy := loadExample[governance.PolicyGraph](t, "../../governance/examples/v1/policy-v11.example.json")

	current, err := (GovernanceCommandRegistrySource{Registry: governance.DefaultCommands()}).ListOperations()
	if err != nil {
		t.Fatal(err)
	}
	document, err := json.Marshal(operationRegistryDocument{SchemaVersion: 1, Operations: current})
	if err != nil {
		t.Fatal(err)
	}
	jsonSource, err := NewJSONOperationSource(strings.NewReader(string(document)))
	if err != nil {
		t.Fatal(err)
	}
	jsonSnapshot, err := BuildSnapshotWithOperationSource(org, policy, jsonSource, nil)
	if err != nil {
		t.Fatalf("JSON operation source should validate the same Policy Graph: %v", err)
	}
	commandSnapshot, err := BuildSnapshot(org, policy, governance.DefaultCommands())
	if err != nil {
		t.Fatal(err)
	}
	if len(jsonSnapshot.Operations) != len(commandSnapshot.Operations) {
		t.Fatalf("JSON operation count=%d, CommandRegistry count=%d", len(jsonSnapshot.Operations), len(commandSnapshot.Operations))
	}

	incomplete, err := NewJSONOperationSource(strings.NewReader(`{
		"schema_version": 1,
		"operations": [
			{"id":"workflow.start","description":"Start workflow","execution_state":"runtime_control"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildSnapshotWithOperationSource(org, policy, incomplete, nil); err == nil {
		t.Fatal("incomplete operation registry must fail when Policy Graph references unknown operations")
	}
}

func TestJSONOperationSourceRejectsDuplicateIDs(t *testing.T) {
	_, err := NewJSONOperationSource(strings.NewReader(`{
		"schema_version": 1,
		"operations": [
			{"id":"workflow.start","description":"one"},
			{"id":"workflow.start","description":"two"}
		]
	}`))
	if err == nil {
		t.Fatal("duplicate operation IDs must be rejected")
	}
}

func TestGovernanceAdapterUsesTrustedActorAndPinnedGraphs(t *testing.T) {
	svc, _, audit := testService(t)
	svc.Identity = ContextIdentitySource{}
	adapter := &GovernanceAuthorizer{Service: svc}
	decision, err := adapter.AuthorizeGovernance(context.Background(), governance.IACAccessRequest{
		SubjectID: "owner", OperationID: "workflow.advance",
		ObjectType: "workflow", ObjectID: "process-1", Resource: "workflow.management-assignment-lifecycle",
		Attributes:          map[string]any{"process_id": "process-1"},
		OrganizationGraphID: "sisflow-organization", OrganizationVersion: 4,
		PolicyGraphID: "sisflow-ai-governance-policy", PolicyVersion: 11,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || decision.Effect != string(EffectAllow) {
		t.Fatalf("IAC decision=%+v, want allow", decision)
	}
	if len(audit.Decisions) != 1 || audit.Decisions[0].SubjectID != "owner" || audit.Decisions[0].OrganizationVersion != 4 || audit.Decisions[0].PolicyVersion != 11 {
		t.Fatalf("IAC audit did not preserve trusted actor and pinned versions: %+v", audit.Decisions)
	}
}

func TestGovernanceAdapterChecksRecipientAgainstPolicy(t *testing.T) {
	svc, _, _ := testService(t)
	svc.Identity = ContextIdentitySource{}
	adapter := &GovernanceAuthorizer{Service: svc}
	decision, err := adapter.AuthorizeGovernance(context.Background(), governance.IACAccessRequest{
		SubjectID: "owner", OperationID: "assignment.create", ObjectType: "workflow", ObjectID: "process-1",
		Resource: "assignment.new", TargetSubjectID: "trainer",
		Attributes:          map[string]any{"assignee_id": "trainer"},
		OrganizationGraphID: "sisflow-organization", OrganizationVersion: 4,
		PolicyGraphID: "sisflow-ai-governance-policy", PolicyVersion: 11,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("Owner assignment to active AI participant should be allowed: %+v", decision)
	}
}

func TestGovernanceAdapterAuthorizesInterRoleInteraction(t *testing.T) {
	svc, _, _ := testService(t)
	svc.Identity = ContextIdentitySource{}
	objects := svc.Objects.(SnapshotObjectResolver)
	objects.Domain = MemoryDomainObjects{"governance_interaction:runtime": {Ref: ObjectRef{Type: "governance_interaction", ID: "runtime"}}}
	svc.Objects = objects
	adapter := &GovernanceAuthorizer{Service: svc}
	decision, err := adapter.AuthorizeGovernance(context.Background(), governance.IACAccessRequest{
		SubjectID: "owner", OperationID: "governance.message.send", ObjectType: "governance_interaction", ObjectID: "runtime",
		Resource: "interaction.*", TargetSubjectID: "trainer", Attributes: map[string]any{"recipient_id": "trainer", "interaction_type": "message"},
		OrganizationGraphID: "sisflow-organization", OrganizationVersion: 4,
		PolicyGraphID: "sisflow-ai-governance-policy", PolicyVersion: 11,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatalf("Owner message to active Trainer should be allowed: %+v", decision)
	}
}
