package governance

import (
	"encoding/json"
	"os"
	"testing"
)

func TestWorkflowV4AnalysisDecisionBranches(t *testing.T) {
	raw, err := os.ReadFile("../../governance/examples/v1/workflow-v4.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph WorkflowGraph
	if err = json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	if graph.Version != 4 {
		t.Fatalf("workflow version = %d, want 4", graph.Version)
	}
	runtime := NewWorkflowRuntime(DefaultCommands())
	approved, err := runtime.Resolve(graph, "analysis", "analysis.decide", map[string]any{"analysis": map[string]any{"approved": true}})
	if err != nil {
		t.Fatal(err)
	}
	if approved.To != "directive" {
		t.Fatalf("approved decision target = %q, want directive", approved.To)
	}
	rejected, err := runtime.Resolve(graph, "analysis", "analysis.decide", map[string]any{"analysis": map[string]any{"approved": false}})
	if err != nil {
		t.Fatal(err)
	}
	if rejected.To != "finished" {
		t.Fatalf("rejected decision target = %q, want finished", rejected.To)
	}
	if err = validateWorkflow(graph, DefaultCommands()); err != nil {
		t.Fatalf("invalid Workflow v4: %v", err)
	}
}
