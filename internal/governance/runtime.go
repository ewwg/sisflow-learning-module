package governance

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

type WorkflowRuntime struct{ Commands *CommandRegistry }

func NewWorkflowRuntime(commands *CommandRegistry) *WorkflowRuntime {
	if commands == nil {
		commands = DefaultCommands()
	}
	return &WorkflowRuntime{Commands: commands}
}

func (rt *WorkflowRuntime) Resolve(g WorkflowGraph, currentNode, command string, context map[string]any) (WorkflowTransition, error) {
	if rt == nil || rt.Commands == nil {
		return WorkflowTransition{}, fmt.Errorf("workflow runtime is not configured")
	}
	if err := validateWorkflow(g, rt.Commands); err != nil {
		return WorkflowTransition{}, fmt.Errorf("invalid workflow graph: %w", err)
	}
	found := []WorkflowTransition{}
	for _, tr := range g.Transitions {
		if tr.From != currentNode || tr.Command != command {
			continue
		}
		ok, err := conditionMatches(tr.Condition, context)
		if err != nil {
			return WorkflowTransition{}, err
		}
		if ok {
			found = append(found, tr)
		}
	}
	if len(found) == 0 {
		return WorkflowTransition{}, fmt.Errorf("no matching workflow transition from %q for command %q", currentNode, command)
	}
	if len(found) > 1 {
		return WorkflowTransition{}, fmt.Errorf("ambiguous workflow transition from %q for command %q", currentNode, command)
	}
	return found[0], nil
}

func conditionMatches(c TransitionCondition, context map[string]any) (bool, error) {
	switch c.Type {
	case "always":
		return true, nil
	case "context_exists":
		_, ok := lookupPath(context, c.Path)
		return ok, nil
	case "context_equals":
		v, ok := lookupPath(context, c.Path)
		if !ok {
			return false, nil
		}
		return reflect.DeepEqual(normalizeJSONValue(v), normalizeJSONValue(c.Value)), nil
	default:
		return false, fmt.Errorf("unsupported condition type %q", c.Type)
	}
}
func lookupPath(root map[string]any, path string) (any, bool) {
	// Fact providers may expose canonical dotted fact paths as flat keys,
	// while callers may also supply nested objects. Prefer an exact canonical
	// fact key before traversing a nested representation.
	if value, ok := root[path]; ok {
		return value, true
	}
	var cur any = root
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}
func normalizeJSONValue(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return v
	}
	return out
}

// PolicyDecision is deterministic: the highest-priority matching rule wins;
// deny wins ties. No matching rule means deny. Superuser authority must only be
// supplied by trusted server-side identity resolution, never request JSON.
type Principal struct {
	ID                  string   `json:"id"`
	Role                string   `json:"role,omitempty"`
	Roles               []string `json:"roles,omitempty"`
	Authority           string   `json:"authority,omitempty"`
	OrganizationGraphID string   `json:"organization_graph_id,omitempty"`
	OrganizationVersion int      `json:"organization_version,omitempty"`
	trusted             bool
}

// IsTrusted reports whether the principal was resolved by the server-side
// AuthorityEngine. A Principal decoded from JSON is never trusted.
func (p Principal) IsTrusted() bool { return p.trusted }

type PolicyDecision struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
	RuleID  string `json:"rule_id,omitempty"`
}
type PolicyEngine struct{}

func (e PolicyEngine) Evaluate(g PolicyGraph, p Principal, command, resource string, attributes map[string]any) PolicyDecision {
	return e.EvaluateForRecipient(g, p, command, resource, attributes, "", nil)
}

// EvaluateForRecipient evaluates both the acting role and the server-resolved
// recipient. Recipient role/kind values must come from the pinned Organization
// Graph, never from request JSON.
func (PolicyEngine) EvaluateForRecipient(g PolicyGraph, p Principal, command, resource string, attributes map[string]any, recipientKind string, recipientRoles []string) PolicyDecision {
	if !p.trusted {
		return PolicyDecision{Reason: "default deny: principal was not resolved by the server-side AuthorityEngine"}
	}
	// Legacy superuser assignments retain their existing semantics. The new
	// SisFlow Owner role is deliberately not marked superuser and is governed
	// by explicit v3 policy rules, including recipient constraints.
	if p.Authority == "superuser" {
		return PolicyDecision{Allowed: true, Reason: "trusted legacy superuser authority"}
	}
	if err := validatePolicy(g, DefaultCommands()); err != nil {
		return PolicyDecision{Reason: "default deny: invalid policy graph"}
	}
	bestPriority := -1 << 31
	bestEffect := ""
	bestID := ""
	principalRoles := map[string]bool{}
	if p.Role != "" {
		principalRoles[p.Role] = true
	}
	for _, role := range p.Roles {
		principalRoles[role] = true
	}
	targetRoles := map[string]bool{}
	for _, role := range recipientRoles {
		targetRoles[role] = true
	}
	for _, r := range g.Rules {
		roleMatches := r.SubjectRole == "*" && len(principalRoles) > 0 || principalRoles[r.SubjectRole]
		if !roleMatches || r.Command != command || !resourceMatches(r.Resource, resource) || !policyConditionsMatch(r.Conditions, attributes) {
			continue
		}
		if r.TargetKind != "" && r.TargetKind != recipientKind {
			continue
		}
		if r.TargetRole != "" && !targetRoles[r.TargetRole] {
			continue
		}
		if r.Priority > bestPriority {
			bestPriority = r.Priority
			bestEffect = r.Effect
			bestID = r.ID
		} else if r.Priority == bestPriority && r.Effect == "deny" {
			bestEffect = "deny"
			bestID = r.ID
		}
	}
	if bestEffect == "allow" {
		return PolicyDecision{Allowed: true, Reason: "matched allow rule", RuleID: bestID}
	}
	if bestEffect == "deny" {
		return PolicyDecision{Reason: "matched deny rule", RuleID: bestID}
	}
	return PolicyDecision{Reason: "default deny: no matching policy rule"}
}
func resourceMatches(pattern, value string) bool {
	if pattern == "*" || pattern == value {
		return true
	}
	if strings.HasSuffix(pattern, ".*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return strings.HasPrefix(value, prefix)
	}
	return false
}
func policyConditionsMatch(conditions []PolicyCondition, attrs map[string]any) bool {
	for _, c := range conditions {
		v, ok := lookupPath(attrs, c.Path)
		switch c.Operator {
		case "exists":
			if !ok {
				return false
			}
		case "equals":
			if !ok || !reflect.DeepEqual(normalizeJSONValue(v), normalizeJSONValue(c.Value)) {
				return false
			}
		case "not_equals":
			if !ok || reflect.DeepEqual(normalizeJSONValue(v), normalizeJSONValue(c.Value)) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
