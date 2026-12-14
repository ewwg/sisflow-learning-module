// Package coursegraph defines the versioned, authoring-independent course
// transition graph contract. It intentionally contains no runtime or content
// production dependencies.
package coursegraph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

const Version = 1

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

type NodeKind string

const (
	NodeKindUnit     NodeKind = "unit"
	NodeKindTerminal NodeKind = "terminal"
)

type TerminalState string

const TerminalStateFinished TerminalState = "finished"

type ConditionType string

const (
	ConditionAlways     ConditionType = "always"
	ConditionEvaluation ConditionType = "evaluation"
)

type EvaluationOutcome string

const (
	OutcomeCorrect    EvaluationOutcome = "correct"
	OutcomeIncorrect  EvaluationOutcome = "incorrect"
	OutcomeIncomplete EvaluationOutcome = "incomplete"
)

// Graph is the canonical navigation model for a course definition.
// Node order and transition order have no execution semantics.
type Graph struct {
	Version     int          `json:"version"`
	Entry       string       `json:"entry"`
	Nodes       []Node       `json:"nodes"`
	Transitions []Transition `json:"transitions"`
}

type Node struct {
	ID            string        `json:"id"`
	Kind          NodeKind      `json:"kind"`
	UnitRef       string        `json:"unit_ref,omitempty"`
	TerminalState TerminalState `json:"terminal_state,omitempty"`
}

type Transition struct {
	ID        string    `json:"id"`
	From      string    `json:"from"`
	Action    string    `json:"action"`
	Condition Condition `json:"condition"`
	To        string    `json:"to"`
}

// Condition is a deliberately small, closed v1 condition language.
// Always has no outcome; evaluation requires one of the three outcomes.
type Condition struct {
	Type    ConditionType     `json:"type"`
	Outcome EvaluationOutcome `json:"outcome,omitempty"`
}

// Validate checks graph-internal invariants. Cross-references from unit_ref to
// the content bundle are checked by the Course Definition/Builder layer.
// Decode parses one graph JSON document, rejects unknown fields, and validates
// both the v1 shape and graph invariants.
func Decode(data []byte) (Graph, error) {
	var graph Graph
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&graph); err != nil {
		return Graph{}, fmt.Errorf("decode course transition graph: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return Graph{}, fmt.Errorf("decode course transition graph: multiple JSON values")
		}
		return Graph{}, fmt.Errorf("decode course transition graph trailing data: %w", err)
	}
	if errs := graph.Validate(); len(errs) > 0 {
		return Graph{}, fmt.Errorf("invalid course transition graph: %s", strings.Join(errs, "; "))
	}
	return graph, nil
}

func (g Graph) Validate() []string {
	var errs []string
	if g.Version != Version {
		errs = append(errs, fmt.Sprintf("version: must be %d", Version))
	}
	if !validID(g.Entry) {
		errs = append(errs, "entry: must be a non-empty ID matching ^[a-z0-9][a-z0-9._-]*$")
	}
	if len(g.Nodes) == 0 {
		errs = append(errs, "nodes: at least one node is required")
	}

	nodes := make(map[string]Node, len(g.Nodes))
	unitRefs := make(map[string]string)
	for i, n := range g.Nodes {
		p := fmt.Sprintf("nodes[%d]", i)
		if !validID(n.ID) {
			errs = append(errs, p+".id: invalid ID")
		}
		if _, exists := nodes[n.ID]; exists {
			errs = append(errs, p+".id: duplicate node ID "+n.ID)
		}
		nodes[n.ID] = n
		switch n.Kind {
		case NodeKindUnit:
			if !validID(n.UnitRef) {
				errs = append(errs, p+".unit_ref: required for unit nodes and must be a valid ID")
			}
			if n.TerminalState != "" {
				errs = append(errs, p+".terminal_state: forbidden for unit nodes")
			}
			if n.UnitRef != "" {
				if prior, exists := unitRefs[n.UnitRef]; exists {
					errs = append(errs, p+".unit_ref: already used by node "+prior)
				}
				unitRefs[n.UnitRef] = n.ID
			}
		case NodeKindTerminal:
			if n.UnitRef != "" {
				errs = append(errs, p+".unit_ref: forbidden for terminal nodes")
			}
			if n.TerminalState != TerminalStateFinished {
				errs = append(errs, p+".terminal_state: must be finished for terminal nodes")
			}
		default:
			errs = append(errs, p+".kind: must be unit or terminal")
		}
	}

	entry, entryExists := nodes[g.Entry]
	if validID(g.Entry) && !entryExists {
		errs = append(errs, "entry: references unknown node "+g.Entry)
	} else if entryExists && entry.Kind != NodeKindUnit {
		errs = append(errs, "entry: must reference a unit node")
	}

	transitionIDs := map[string]bool{}
	outgoing := map[string]int{}
	conditionKeys := map[string]bool{}
	actionConditions := map[string][]Condition{}
	adjacency := map[string][]string{}
	reverseAdjacency := map[string][]string{}
	terminalCount := 0
	for _, n := range g.Nodes {
		if n.Kind == NodeKindTerminal {
			terminalCount++
		}
	}
	for i, tr := range g.Transitions {
		p := fmt.Sprintf("transitions[%d]", i)
		if !validID(tr.ID) {
			errs = append(errs, p+".id: invalid ID")
		}
		if transitionIDs[tr.ID] {
			errs = append(errs, p+".id: duplicate transition ID "+tr.ID)
		}
		transitionIDs[tr.ID] = true
		if !validID(tr.From) {
			errs = append(errs, p+".from: invalid node ID")
		}
		from, fromOK := nodes[tr.From]
		if !fromOK && validID(tr.From) {
			errs = append(errs, p+".from: unknown node "+tr.From)
		}
		if fromOK && from.Kind == NodeKindTerminal {
			errs = append(errs, p+".from: terminal nodes cannot have outgoing transitions")
		}
		if !validID(tr.To) {
			errs = append(errs, p+".to: invalid node ID")
		}
		if _, ok := nodes[tr.To]; !ok && validID(tr.To) {
			errs = append(errs, p+".to: unknown node "+tr.To)
		}
		if !validID(tr.Action) {
			errs = append(errs, p+".action: invalid action ID")
		}
		if fromOK && from.Kind == NodeKindUnit {
			outgoing[tr.From]++
		}
		if fromOK {
			adjacency[tr.From] = append(adjacency[tr.From], tr.To)
			reverseAdjacency[tr.To] = append(reverseAdjacency[tr.To], tr.From)
		}
		if conditionErr := tr.Condition.validate(); conditionErr != "" {
			errs = append(errs, p+".condition: "+conditionErr)
		}
		key := tr.From + "\x00" + tr.Action + "\x00" + string(tr.Condition.Type) + "\x00" + string(tr.Condition.Outcome)
		if conditionKeys[key] {
			errs = append(errs, p+".condition: duplicate condition for the same source and action")
		}
		conditionKeys[key] = true
		actionKey := tr.From + "\x00" + tr.Action
		actionConditions[actionKey] = append(actionConditions[actionKey], tr.Condition)
	}
	actionKeys := make([]string, 0, len(actionConditions))
	for key := range actionConditions {
		actionKeys = append(actionKeys, key)
	}
	sort.Strings(actionKeys)
	for _, key := range actionKeys {
		conditions := actionConditions[key]
		if len(conditions) < 2 {
			continue
		}
		for _, condition := range conditions {
			if condition.Type == ConditionAlways {
				errs = append(errs, "transitions: always condition cannot coexist with another condition for the same source and action "+strings.ReplaceAll(key, "\x00", "/"))
				break
			}
		}
	}

	for _, n := range g.Nodes {
		if n.Kind == NodeKindUnit && outgoing[n.ID] == 0 {
			errs = append(errs, "nodes."+n.ID+": unit node has no outgoing transition; use an explicit transition to a terminal node")
		}
	}
	if terminalCount == 0 {
		errs = append(errs, "nodes: at least one terminal node is required")
	}
	if entryExists {
		reachable := map[string]bool{}
		queue := []string{g.Entry}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			if reachable[id] {
				continue
			}
			reachable[id] = true
			queue = append(queue, adjacency[id]...)
		}
		unreachable := make([]string, 0)
		terminalReachable := false
		for id, n := range nodes {
			if !reachable[id] {
				unreachable = append(unreachable, id)
			}
			if reachable[id] && n.Kind == NodeKindTerminal {
				terminalReachable = true
			}
		}
		sort.Strings(unreachable)
		if len(unreachable) > 0 {
			errs = append(errs, "nodes: unreachable from entry: "+strings.Join(unreachable, ", "))
		}
		if !terminalReachable {
			errs = append(errs, "entry: no terminal node is reachable")
		}
		canReachTerminal := map[string]bool{}
		terminalQueue := make([]string, 0, terminalCount)
		for id, n := range nodes {
			if n.Kind == NodeKindTerminal {
				terminalQueue = append(terminalQueue, id)
			}
		}
		for len(terminalQueue) > 0 {
			id := terminalQueue[0]
			terminalQueue = terminalQueue[1:]
			if canReachTerminal[id] {
				continue
			}
			canReachTerminal[id] = true
			terminalQueue = append(terminalQueue, reverseAdjacency[id]...)
		}
		trapped := make([]string, 0)
		for id, n := range nodes {
			if n.Kind == NodeKindUnit && !canReachTerminal[id] {
				trapped = append(trapped, id)
			}
		}
		sort.Strings(trapped)
		if len(trapped) > 0 {
			errs = append(errs, "nodes: no path to a terminal node from: "+strings.Join(trapped, ", "))
		}
	}
	return errs
}

func (c Condition) validate() string {
	switch c.Type {
	case ConditionAlways:
		if c.Outcome != "" {
			return "outcome is forbidden for always conditions"
		}
	case ConditionEvaluation:
		switch c.Outcome {
		case OutcomeCorrect, OutcomeIncorrect, OutcomeIncomplete:
		default:
			return "evaluation outcome must be correct, incorrect or incomplete"
		}
	default:
		return "type must be always or evaluation"
	}
	return ""
}

func validID(s string) bool { return idPattern.MatchString(s) }
