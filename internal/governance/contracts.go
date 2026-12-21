// Package governance defines SisFlow's management graph contracts and the
// provider-independent graph foundation. It is intentionally separate from
// learning/coursegraph: course navigation and governance are different domains.
package governance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

const ContractVersion = 1

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,95}$`)
var pathPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,127}$`)

type GraphType string

const (
	GraphOrganization GraphType = "organization"
	GraphWorkflow     GraphType = "workflow"
	GraphPolicy       GraphType = "policy"
)

// Document is the versioned envelope stored by GraphStore. Definition contains
// exactly one typed contract selected by GraphType.
type Document struct {
	ContractVersion int             `json:"contract_version"`
	GraphType       GraphType       `json:"graph_type"`
	ID              string          `json:"graph_id"`
	Version         int             `json:"version"`
	Definition      json.RawMessage `json:"definition"`
}

type OrganizationGraph struct {
	ContractVersion int              `json:"contract_version"`
	ID              string           `json:"graph_id"`
	Version         int              `json:"version"`
	Participants    []Participant    `json:"participants"`
	Roles           []Role           `json:"roles"`
	RoleAssignments []RoleAssignment `json:"role_assignments"`
	Relationships   []Relationship   `json:"relationships"`
	Departments     []Department     `json:"departments,omitempty"`
}

type Department struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Description          string   `json:"description,omitempty"`
	HeadParticipantID    string   `json:"head_participant_id"`
	HeadRoleID           string   `json:"head_role_id"`
	ParentDepartmentID   *string  `json:"parent_department_id"`
	MemberParticipantIDs []string `json:"member_participant_ids"`
	Status               string   `json:"status"`
}

type Participant struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"` // human, agent, service
	DisplayName string         `json:"display_name"`
	Status      string         `json:"status"` // active, inactive
	Attributes  map[string]any `json:"attributes,omitempty"`
}

type Role struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	AuthorityLevel int    `json:"authority_level"`     // descriptive ordering, not an authorization decision
	Authority      string `json:"authority,omitempty"` // explicit exceptional authority: superuser
	System         bool   `json:"system,omitempty"`
}

type RoleAssignment struct {
	ID            string `json:"id"`
	ParticipantID string `json:"participant_id"`
	RoleID        string `json:"role_id"`
	Scope         string `json:"scope,omitempty"`
	Status        string `json:"status"` // active, inactive
}

type Relationship struct {
	ID     string `json:"id"`
	From   string `json:"from_participant"`
	To     string `json:"to_participant"`
	Kind   string `json:"kind"`
	RoleID string `json:"role_id,omitempty"`
	Scope  string `json:"scope,omitempty"`
}

type WorkflowGraph struct {
	ContractVersion int                  `json:"contract_version"`
	ID              string               `json:"graph_id"`
	Version         int                  `json:"version"`
	Entry           string               `json:"entry"`
	Nodes           []WorkflowNode       `json:"nodes"`
	Transitions     []WorkflowTransition `json:"transitions"`
}

type WorkflowNode struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"` // start, stage, terminal
	ObjectType string         `json:"object_type,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

type WorkflowTransition struct {
	ID        string              `json:"id"`
	From      string              `json:"from"`
	To        string              `json:"to"`
	Command   string              `json:"command"`
	Condition TransitionCondition `json:"condition"`
}

type TransitionCondition struct {
	Type  string `json:"type"` // always, context_equals, context_exists
	Path  string `json:"path,omitempty"`
	Value any    `json:"value,omitempty"`
}

type PolicyGraph struct {
	ContractVersion int          `json:"contract_version"`
	ID              string       `json:"graph_id"`
	Version         int          `json:"version"`
	Rules           []PolicyRule `json:"rules"`
}

type PolicyRule struct {
	ID          string            `json:"id"`
	SubjectRole string            `json:"subject_role"`
	Command     string            `json:"command"`
	Resource    string            `json:"resource"` // exact ID or namespace wildcard, e.g. assignment.*
	Effect      string            `json:"effect"`   // allow, deny
	Priority    int               `json:"priority"`
	TargetRole  string            `json:"target_role,omitempty"` // optional recipient role constraint
	TargetKind  string            `json:"target_kind,omitempty"` // optional recipient participant kind constraint
	Conditions  []PolicyCondition `json:"conditions,omitempty"`
}

type PolicyCondition struct {
	Path     string `json:"path"`
	Operator string `json:"operator"` // equals, not_equals, exists
	Value    any    `json:"value,omitempty"`
}

type CommandDescriptor struct {
	ID             string `json:"id"`
	Description    string `json:"description"`
	ExecutionState string `json:"execution_state"` // contract_only until an executor is explicitly registered
}

type ContractDescriptor struct {
	GraphType       GraphType `json:"graph_type"`
	ContractVersion int       `json:"contract_version"`
	Description     string    `json:"description"`
}

func DecodeDocument(data []byte) (Document, error) {
	var doc Document
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return Document{}, fmt.Errorf("decode governance document: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return Document{}, fmt.Errorf("multiple JSON values")
		}
		return Document{}, fmt.Errorf("trailing JSON: %w", err)
	}
	if err := ValidateDocument(doc, DefaultRegistry(), DefaultCommands()); err != nil {
		return Document{}, err
	}
	return doc, nil
}

func ValidateDocument(doc Document, registry *Registry, commands *CommandRegistry) error {
	if registry == nil {
		registry = DefaultRegistry()
	}
	if commands == nil {
		commands = DefaultCommands()
	}
	if doc.ContractVersion != ContractVersion {
		return fmt.Errorf("contract_version: must be %d", ContractVersion)
	}
	if !validID(doc.ID) {
		return fmt.Errorf("graph_id: invalid ID")
	}
	if doc.Version < 1 {
		return fmt.Errorf("version: must be >= 1")
	}
	if len(doc.Definition) == 0 {
		return fmt.Errorf("definition: required")
	}
	if err := registry.Validate(doc.GraphType, doc.Definition, commands); err != nil {
		return err
	}
	var identity struct {
		ContractVersion int    `json:"contract_version"`
		ID              string `json:"graph_id"`
		Version         int    `json:"version"`
	}
	if err := json.Unmarshal(doc.Definition, &identity); err != nil {
		return fmt.Errorf("definition identity: %w", err)
	}
	if identity.ContractVersion != doc.ContractVersion || identity.ID != doc.ID || identity.Version != doc.Version {
		return fmt.Errorf("envelope identity must match definition contract_version, graph_id and version")
	}
	return nil
}

func validID(s string) bool   { return idPattern.MatchString(s) }
func validPath(s string) bool { return pathPattern.MatchString(s) }

func uniqueIDs(values []string, label string) error {
	seen := map[string]bool{}
	for _, v := range values {
		if !validID(v) {
			return fmt.Errorf("%s: invalid ID %q", label, v)
		}
		if seen[v] {
			return fmt.Errorf("%s: duplicate ID %q", label, v)
		}
		seen[v] = true
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func validateOrganization(g OrganizationGraph) error {
	if g.ContractVersion != ContractVersion || !validID(g.ID) || g.Version < 1 {
		return fmt.Errorf("organization graph: invalid contract_version, graph_id or version")
	}
	if len(g.Participants) == 0 {
		return fmt.Errorf("participants: at least one participant required")
	}
	participants := map[string]bool{}
	ids := make([]string, 0, len(g.Participants))
	for _, p := range g.Participants {
		ids = append(ids, p.ID)
		if p.Kind != "human" && p.Kind != "agent" && p.Kind != "service" {
			return fmt.Errorf("participant %q: kind must be human, agent or service", p.ID)
		}
		if p.DisplayName == "" {
			return fmt.Errorf("participant %q: display_name required", p.ID)
		}
		if p.Status != "active" && p.Status != "inactive" {
			return fmt.Errorf("participant %q: status must be active or inactive", p.ID)
		}
		participants[p.ID] = true
	}
	if err := uniqueIDs(ids, "participants.id"); err != nil {
		return err
	}
	roles := map[string]Role{}
	ids = nil
	superuserRoles := 0
	for _, r := range g.Roles {
		ids = append(ids, r.ID)
		if r.Name == "" {
			return fmt.Errorf("role %q: name required", r.ID)
		}
		if r.AuthorityLevel < 0 || r.AuthorityLevel > 100 {
			return fmt.Errorf("role %q: authority_level must be 0..100", r.ID)
		}
		if r.Authority != "" && r.Authority != "superuser" {
			return fmt.Errorf("role %q: unsupported authority %q", r.ID, r.Authority)
		}
		if r.Authority == "superuser" {
			superuserRoles++
			if !r.System {
				return fmt.Errorf("role %q: superuser authority must be a system role", r.ID)
			}
		}
		roles[r.ID] = r
	}
	if err := uniqueIDs(ids, "roles.id"); err != nil {
		return err
	}
	if len(g.Roles) == 0 {
		return fmt.Errorf("roles: at least one role required")
	}
	if superuserRoles > 1 {
		return fmt.Errorf("roles: at most one superuser role may be defined")
	}
	if len(g.RoleAssignments) == 0 {
		return fmt.Errorf("role_assignments: at least one assignment required")
	}
	ids = nil
	for _, assignment := range g.RoleAssignments {
		ids = append(ids, assignment.ID)
		if !participants[assignment.ParticipantID] {
			return fmt.Errorf("role assignment %q: unknown participant %q", assignment.ID, assignment.ParticipantID)
		}
		role, roleExists := roles[assignment.RoleID]
		if !roleExists {
			return fmt.Errorf("role assignment %q: unknown role %q", assignment.ID, assignment.RoleID)
		}
		if assignment.Status == "active" && !participantIsActive(g.Participants, assignment.ParticipantID) {
			return fmt.Errorf("role assignment %q: active assignment requires active participant", assignment.ID)
		}
		if role.Authority == "superuser" && assignment.Status == "active" && participantKind(g.Participants, assignment.ParticipantID) != "human" {
			return fmt.Errorf("role assignment %q: superuser role may only be assigned to a human participant", assignment.ID)
		}
		if assignment.Status != "active" && assignment.Status != "inactive" {
			return fmt.Errorf("role assignment %q: status must be active or inactive", assignment.ID)
		}
	}
	if err := uniqueIDs(ids, "role_assignments.id"); err != nil {
		return err
	}
	ids = nil
	reportsTo := map[string][]string{}
	for _, rel := range g.Relationships {
		ids = append(ids, rel.ID)
		if !participants[rel.From] || !participants[rel.To] {
			return fmt.Errorf("relationship %q: unknown participant reference", rel.ID)
		}
		if rel.From == rel.To && rel.Kind == "reports_to" {
			return fmt.Errorf("relationship %q: participant cannot report to itself", rel.ID)
		}
		switch rel.Kind {
		case "reports_to":
			reportsTo[rel.From] = append(reportsTo[rel.From], rel.To)
		case "coordinates_with", "delegates_to", "owns_domain", "assigned_to":
		default:
			return fmt.Errorf("relationship %q: unsupported kind %q", rel.ID, rel.Kind)
		}
		if rel.RoleID != "" {
			if _, ok := roles[rel.RoleID]; !ok {
				return fmt.Errorf("relationship %q: unknown role_id %q", rel.ID, rel.RoleID)
			}
		}
	}
	if err := uniqueIDs(ids, "relationships.id"); err != nil {
		return err
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if visiting[id] {
			return false
		}
		if visited[id] {
			return true
		}
		visiting[id] = true
		for _, parent := range reportsTo[id] {
			if !visit(parent) {
				return false
			}
		}
		delete(visiting, id)
		visited[id] = true
		return true
	}
	for id := range participants {
		if !visit(id) {
			return fmt.Errorf("relationships: reports_to cycle detected at participant %q", id)
		}
	}
	// Departments are an optional backward-compatible extension to Organization v1.
	// A department is an organizational unit, never an AI participant or role.
	departmentIDs := map[string]bool{}
	departmentParents := map[string]string{}
	departmentKeys := make([]string, 0, len(g.Departments))
	for _, d := range g.Departments {
		departmentKeys = append(departmentKeys, d.ID)
		if !validID(d.ID) || strings.TrimSpace(d.Name) == "" {
			return fmt.Errorf("department %q: valid id and name required", d.ID)
		}
		if d.Status != "active" && d.Status != "inactive" {
			return fmt.Errorf("department %q: status must be active or inactive", d.ID)
		}
		if !participants[d.HeadParticipantID] {
			return fmt.Errorf("department %q: unknown head participant %q", d.ID, d.HeadParticipantID)
		}
		if _, ok := roles[d.HeadRoleID]; !ok {
			return fmt.Errorf("department %q: unknown head role %q", d.ID, d.HeadRoleID)
		}
		headHasActiveRole := false
		for _, assignment := range g.RoleAssignments {
			if assignment.ParticipantID == d.HeadParticipantID && assignment.RoleID == d.HeadRoleID && assignment.Status == "active" {
				headHasActiveRole = true
				break
			}
		}
		if !headHasActiveRole {
			return fmt.Errorf("department %q: head participant must have an active assignment to head role %q", d.ID, d.HeadRoleID)
		}
		if len(d.MemberParticipantIDs) == 0 {
			return fmt.Errorf("department %q: at least one member required", d.ID)
		}
		members := map[string]bool{}
		for _, memberID := range d.MemberParticipantIDs {
			if !participants[memberID] {
				return fmt.Errorf("department %q: unknown member participant %q", d.ID, memberID)
			}
			if members[memberID] {
				return fmt.Errorf("department %q: duplicate member participant %q", d.ID, memberID)
			}
			members[memberID] = true
		}
		if !members[d.HeadParticipantID] {
			return fmt.Errorf("department %q: department head must be a member", d.ID)
		}
		departmentIDs[d.ID] = true
		if d.ParentDepartmentID != nil && *d.ParentDepartmentID != "" {
			departmentParents[d.ID] = *d.ParentDepartmentID
		}
	}
	if err := uniqueIDs(departmentKeys, "departments.id"); err != nil {
		return err
	}
	for child, parent := range departmentParents {
		if !departmentIDs[parent] {
			return fmt.Errorf("department %q: unknown parent department %q", child, parent)
		}
	}
	departmentVisiting, departmentVisited := map[string]bool{}, map[string]bool{}
	var visitDepartment func(string) bool
	visitDepartment = func(id string) bool {
		if departmentVisiting[id] {
			return false
		}
		if departmentVisited[id] {
			return true
		}
		departmentVisiting[id] = true
		if parent := departmentParents[id]; parent != "" && !visitDepartment(parent) {
			return false
		}
		delete(departmentVisiting, id)
		departmentVisited[id] = true
		return true
	}
	for id := range departmentIDs {
		if !visitDepartment(id) {
			return fmt.Errorf("departments: parent cycle detected at %q", id)
		}
	}
	return nil
}

func participantIsActive(participants []Participant, id string) bool {
	for _, p := range participants {
		if p.ID == id {
			return p.Status == "active"
		}
	}
	return false
}

func participantKind(participants []Participant, id string) string {
	for _, p := range participants {
		if p.ID == id {
			return p.Kind
		}
	}
	return ""
}

func validateWorkflow(g WorkflowGraph, commands *CommandRegistry) error {
	if g.ContractVersion != ContractVersion || !validID(g.ID) || g.Version < 1 {
		return fmt.Errorf("workflow graph: invalid contract_version, graph_id or version")
	}
	if len(g.Nodes) == 0 {
		return fmt.Errorf("nodes: at least one node required")
	}
	nodes := map[string]WorkflowNode{}
	ids := make([]string, 0, len(g.Nodes))
	starts, terminals := 0, 0
	for _, n := range g.Nodes {
		ids = append(ids, n.ID)
		if n.ObjectType != "" && !validID(n.ObjectType) {
			return fmt.Errorf("node %q: invalid object_type", n.ID)
		}
		switch n.Kind {
		case "start":
			starts++
		case "stage":
		case "terminal":
			terminals++
		default:
			return fmt.Errorf("node %q: kind must be start, stage or terminal", n.ID)
		}
		nodes[n.ID] = n
	}
	if err := uniqueIDs(ids, "nodes.id"); err != nil {
		return err
	}
	if starts != 1 {
		return fmt.Errorf("nodes: exactly one start node required")
	}
	if terminals == 0 {
		return fmt.Errorf("nodes: at least one terminal node required")
	}
	if n, ok := nodes[g.Entry]; !ok || n.Kind != "start" {
		return fmt.Errorf("entry: must reference the start node")
	}
	adj := map[string][]string{}
	outgoing := map[string]int{}
	seen := map[string]bool{}
	conditions := map[string][]string{}
	ids = nil
	for _, tr := range g.Transitions {
		ids = append(ids, tr.ID)
		from, ok := nodes[tr.From]
		if !ok {
			return fmt.Errorf("transition %q: unknown from node %q", tr.ID, tr.From)
		}
		if from.Kind == "terminal" {
			return fmt.Errorf("transition %q: terminal node cannot have outgoing transitions", tr.ID)
		}
		if _, ok := nodes[tr.To]; !ok {
			return fmt.Errorf("transition %q: unknown to node %q", tr.ID, tr.To)
		}
		if _, ok := commands.Lookup(tr.Command); !ok {
			return fmt.Errorf("transition %q: command %q is not registered", tr.ID, tr.Command)
		}
		if err := validateCondition(tr.Condition); err != nil {
			return fmt.Errorf("transition %q: %w", tr.ID, err)
		}
		key := tr.From + "\x00" + tr.Command + "\x00" + conditionKey(tr.Condition)
		if seen[key] {
			return fmt.Errorf("transition %q: duplicate condition for source/command", tr.ID)
		}
		seen[key] = true
		conditions[tr.From+"\x00"+tr.Command] = append(conditions[tr.From+"\x00"+tr.Command], tr.Condition.Type)
		adj[tr.From] = append(adj[tr.From], tr.To)
		outgoing[tr.From]++
	}
	if err := uniqueIDs(ids, "transitions.id"); err != nil {
		return err
	}
	for k, types := range conditions {
		if len(types) > 1 {
			for _, t := range types {
				if t == "always" {
					return fmt.Errorf("transitions: always cannot coexist with another condition for %q", strings.ReplaceAll(k, "\x00", "/"))
				}
			}
		}
	}
	for _, n := range g.Nodes {
		if n.Kind != "terminal" && outgoing[n.ID] == 0 {
			return fmt.Errorf("node %q: non-terminal node has no outgoing transition", n.ID)
		}
	}
	reachable := map[string]bool{}
	q := []string{g.Entry}
	for len(q) > 0 {
		id := q[0]
		q = q[1:]
		if reachable[id] {
			continue
		}
		reachable[id] = true
		q = append(q, adj[id]...)
	}
	for id := range nodes {
		if !reachable[id] {
			return fmt.Errorf("nodes: %q is unreachable from entry", id)
		}
	}
	canFinish := map[string]bool{}
	for _, n := range g.Nodes {
		if n.Kind == "terminal" {
			canFinish[n.ID] = true
		}
	}
	changed := true
	for changed {
		changed = false
		for _, tr := range g.Transitions {
			if canFinish[tr.To] && !canFinish[tr.From] {
				canFinish[tr.From] = true
				changed = true
			}
		}
	}
	for _, n := range g.Nodes {
		if n.Kind != "terminal" && !canFinish[n.ID] {
			return fmt.Errorf("node %q: no path to terminal", n.ID)
		}
	}
	return nil
}

func validateCondition(c TransitionCondition) error {
	switch c.Type {
	case "always":
		if c.Path != "" || c.Value != nil {
			return fmt.Errorf("always condition cannot have path or value")
		}
	case "context_equals":
		if !validPath(c.Path) {
			return fmt.Errorf("context_equals requires valid path")
		}
		if c.Value == nil {
			return fmt.Errorf("context_equals requires value")
		}
	case "context_exists":
		if !validPath(c.Path) {
			return fmt.Errorf("context_exists requires valid path")
		}
		if c.Value != nil {
			return fmt.Errorf("context_exists forbids value")
		}
	default:
		return fmt.Errorf("condition type must be always, context_equals or context_exists")
	}
	return nil
}
func conditionKey(c TransitionCondition) string { b, _ := json.Marshal(c); return string(b) }

func validatePolicy(g PolicyGraph, commands *CommandRegistry) error {
	if g.ContractVersion != ContractVersion || !validID(g.ID) || g.Version < 1 {
		return fmt.Errorf("policy graph: invalid contract_version, graph_id or version")
	}
	if len(g.Rules) == 0 {
		return fmt.Errorf("rules: at least one rule required")
	}
	ids := make([]string, 0, len(g.Rules))
	for _, r := range g.Rules {
		ids = append(ids, r.ID)
		if r.SubjectRole != "*" && !validID(r.SubjectRole) {
			return fmt.Errorf("rule %q: invalid subject_role", r.ID)
		}
		if _, ok := commands.Lookup(r.Command); !ok {
			return fmt.Errorf("rule %q: command %q is not registered", r.ID, r.Command)
		}
		validResource := r.Resource == "*" || validID(r.Resource)
		if strings.HasSuffix(r.Resource, ".*") {
			validResource = validID(strings.TrimSuffix(r.Resource, ".*"))
		}
		if !validResource {
			return fmt.Errorf("rule %q: resource must be an ID, namespace wildcard or *", r.ID)
		}
		if r.Effect != "allow" && r.Effect != "deny" {
			return fmt.Errorf("rule %q: effect must be allow or deny", r.ID)
		}
		if r.TargetRole != "" && !validID(r.TargetRole) {
			return fmt.Errorf("rule %q: invalid target_role", r.ID)
		}
		if r.TargetKind != "" && r.TargetKind != "human" && r.TargetKind != "agent" && r.TargetKind != "service" {
			return fmt.Errorf("rule %q: target_kind must be human, agent or service", r.ID)
		}
		for _, c := range r.Conditions {
			if !validPath(c.Path) {
				return fmt.Errorf("rule %q: invalid condition path", r.ID)
			}
			switch c.Operator {
			case "equals", "not_equals":
				if c.Value == nil {
					return fmt.Errorf("rule %q: %s requires value", r.ID, c.Operator)
				}
			case "exists":
				if c.Value != nil {
					return fmt.Errorf("rule %q: exists forbids value", r.ID)
				}
			default:
				return fmt.Errorf("rule %q: unsupported condition operator %q", r.ID, c.Operator)
			}
		}
	}
	return uniqueIDs(ids, "rules.id")
}
