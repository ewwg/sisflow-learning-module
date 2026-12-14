package coursegraph

import (
	"strings"
	"testing"
)

func validGraph() Graph {
	return Graph{
		Version: 1,
		Entry:   "question",
		Nodes: []Node{
			{ID: "question", Kind: NodeKindUnit, UnitRef: "question"},
			{ID: "remedial", Kind: NodeKindUnit, UnitRef: "remedial"},
			{ID: "done", Kind: NodeKindTerminal, TerminalState: TerminalStateFinished},
		},
		Transitions: []Transition{
			{ID: "answer-ok", From: "question", Action: "submit", Condition: Condition{Type: ConditionEvaluation, Outcome: OutcomeCorrect}, To: "done"},
			{ID: "answer-wrong", From: "question", Action: "submit", Condition: Condition{Type: ConditionEvaluation, Outcome: OutcomeIncorrect}, To: "remedial"},
			{ID: "remedial-finish", From: "remedial", Action: "complete_course", Condition: Condition{Type: ConditionAlways}, To: "done"},
		},
	}
}

func TestValidGraph(t *testing.T) {
	if errs := validGraph().Validate(); len(errs) != 0 {
		t.Fatalf("valid graph rejected: %v", errs)
	}
}

func TestRejectsUnknownTargetAndUnreachableNode(t *testing.T) {
	g := validGraph()
	g.Transitions[0].To = "missing"
	g.Nodes = append(g.Nodes, Node{ID: "orphan", Kind: NodeKindTerminal, TerminalState: TerminalStateFinished})
	errs := strings.Join(g.Validate(), "\n")
	if !strings.Contains(errs, "unknown node missing") || !strings.Contains(errs, "unreachable from entry: orphan") {
		t.Fatalf("expected target and reachability errors, got:\n%s", errs)
	}
}

func TestRejectsImplicitOrAmbiguousActionConditions(t *testing.T) {
	g := validGraph()
	g.Transitions = append(g.Transitions, Transition{
		ID: "answer-always", From: "question", Action: "submit",
		Condition: Condition{Type: ConditionAlways}, To: "done",
	})
	errs := strings.Join(g.Validate(), "\n")
	if !strings.Contains(errs, "always condition cannot coexist") {
		t.Fatalf("expected ambiguous always condition error, got:\n%s", errs)
	}
}

func TestRejectsTerminalOutgoingTransition(t *testing.T) {
	g := validGraph()
	g.Transitions = append(g.Transitions, Transition{
		ID: "after-done", From: "done", Action: "continue",
		Condition: Condition{Type: ConditionAlways}, To: "question",
	})
	errs := strings.Join(g.Validate(), "\n")
	if !strings.Contains(errs, "terminal nodes cannot have outgoing transitions") {
		t.Fatalf("expected terminal outgoing transition error, got:\n%s", errs)
	}
}

func TestDecodeRejectsUnknownFields(t *testing.T) {
	data := `{"version":1,"entry":"start","nodes":[{"id":"start","kind":"unit","unit_ref":"start"},{"id":"done","kind":"terminal","terminal_state":"finished"}],"transitions":[{"id":"finish","from":"start","action":"complete_course","condition":{"type":"always"},"to":"done"}],"unexpected":true}`
	if _, err := Decode([]byte(data)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected unknown field rejection, got %v", err)
	}
}

func TestDecodeValidGraph(t *testing.T) {
	data := `{"version":1,"entry":"start","nodes":[{"id":"start","kind":"unit","unit_ref":"start"},{"id":"done","kind":"terminal","terminal_state":"finished"}],"transitions":[{"id":"finish","from":"start","action":"complete_course","condition":{"type":"always"},"to":"done"}]}`
	if _, err := Decode([]byte(data)); err != nil {
		t.Fatalf("valid graph failed to decode: %v", err)
	}
}

func TestRejectsReachableCycleWithoutExitToTerminal(t *testing.T) {
	g := validGraph()
	g.Transitions = []Transition{
		{ID: "question-loop", From: "question", Action: "submit", Condition: Condition{Type: ConditionAlways}, To: "remedial"},
		{ID: "remedial-loop", From: "remedial", Action: "retry", Condition: Condition{Type: ConditionAlways}, To: "question"},
	}
	errs := strings.Join(g.Validate(), "\n")
	if !strings.Contains(errs, "no path to a terminal node from: question, remedial") {
		t.Fatalf("expected trapped cycle error, got:\n%s", errs)
	}
}
