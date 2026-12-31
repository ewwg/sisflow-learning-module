package governance

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPublishedExampleWorkflowDefinesAssignmentLifecycle(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/workflow.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph WorkflowGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	if err := validateWorkflow(graph, DefaultCommands()); err != nil {
		t.Fatalf("workflow example invalid: %v", err)
	}
	runtime := NewWorkflowRuntime(DefaultCommands())
	cases := []struct {
		from, command string
		context       map[string]any
		want          string
	}{
		// Parent Governance Process path.
		{"directive", "assignment.create", nil, "assignment"},
		{"assignment", "workflow.advance", nil, "execution"},
		{"execution", "assignment.submit_result", nil, "report"},
		{"report", "workflow.advance", nil, "evaluation"},
		{"evaluation", "process.complete", nil, "finished"},
		// Assignment's own lifecycle.
		{"assignment", "assignment.create", nil, "assigned"},
		{"assigned", "assignment.report_blocked", nil, "blocked"},
		{"blocked", "assignment.resolve_blocker", nil, "assigned"},
		{"assigned", "assignment.submit_result", nil, "result_submitted"},
		{"result_submitted", "assignment.review_result", map[string]any{"review_action": "approve"}, "completed"},
		{"result_submitted", "assignment.review_result", map[string]any{"review_action": "return"}, "assigned"},
	}
	for _, tc := range cases {
		tr, err := runtime.Resolve(graph, tc.from, tc.command, tc.context)
		if err != nil {
			t.Fatalf("resolve %s/%s: %v", tc.from, tc.command, err)
		}
		if tr.To != tc.want {
			t.Fatalf("resolve %s/%s -> %s, want %s", tc.from, tc.command, tr.To, tc.want)
		}
	}
}

func TestPublishedExamplePolicyAllowsMinimalAssignmentChain(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/policy.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph PolicyGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	definition, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	doc := Document{ContractVersion: ContractVersion, GraphType: GraphPolicy, ID: graph.ID, Version: graph.Version, Definition: definition}
	if err := ValidateDocument(doc, DefaultRegistry(), DefaultCommands()); err != nil {
		t.Fatalf("policy example invalid: %v", err)
	}
}

func TestPublishedExampleOrganizationAssignsSissyAsExecutor(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/organization.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph OrganizationGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	definition, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	doc := Document{ContractVersion: ContractVersion, GraphType: GraphOrganization, ID: graph.ID, Version: graph.Version, Definition: definition}
	if err := ValidateDocument(doc, DefaultRegistry(), DefaultCommands()); err != nil {
		t.Fatalf("organization example invalid: %v", err)
	}
	found := false
	for _, assignment := range graph.RoleAssignments {
		if assignment.ParticipantID == "sissy" && assignment.RoleID == "executor" && assignment.Status == "active" {
			found = true
		}
	}
	if !found {
		t.Fatal("Sissy must be the active Executor participant")
	}
}

func TestWorkflowV3ReturnsParentProcessToExecution(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/workflow-v3.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph WorkflowGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	if err := validateWorkflow(graph, DefaultCommands()); err != nil {
		t.Fatalf("workflow v3 invalid: %v", err)
	}
	runtime := NewWorkflowRuntime(DefaultCommands())
	cases := []struct {
		from, command string
		context       map[string]any
		want          string
	}{
		{"execution", "assignment.submit_result", nil, "report"},
		{"report", "assignment.review_result", map[string]any{"review_action": "return"}, "execution"},
		{"report", "workflow.advance", nil, "evaluation"},
		{"evaluation", "process.complete", nil, "finished"},
	}
	for _, tc := range cases {
		tr, err := runtime.Resolve(graph, tc.from, tc.command, tc.context)
		if err != nil {
			t.Fatalf("resolve v3 %s/%s: %v", tc.from, tc.command, err)
		}
		if tr.To != tc.want {
			t.Fatalf("resolve v3 %s/%s -> %s, want %s", tc.from, tc.command, tr.To, tc.want)
		}
	}
}
