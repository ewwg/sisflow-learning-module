package governance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

type validator func(json.RawMessage, *CommandRegistry) error

type Registry struct {
	mu         sync.RWMutex
	validators map[GraphType]validator
}

func NewRegistry() *Registry { return &Registry{validators: make(map[GraphType]validator)} }
func (r *Registry) Register(kind GraphType, validate validator) error {
	if r == nil || validate == nil {
		return fmt.Errorf("registry and validator are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.validators[kind]; exists {
		return fmt.Errorf("graph type %q already registered", kind)
	}
	r.validators[kind] = validate
	return nil
}
func (r *Registry) Validate(kind GraphType, raw json.RawMessage, commands *CommandRegistry) error {
	if r == nil {
		return fmt.Errorf("graph registry is nil")
	}
	r.mu.RLock()
	v, ok := r.validators[kind]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("unsupported graph_type %q", kind)
	}
	return v(raw, commands)
}
func (r *Registry) Types() []GraphType {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]GraphType, 0, len(r.validators))
	for k := range r.validators {
		out = append(out, k)
	}
	sortGraphTypes(out)
	return out
}

func DefaultRegistry() *Registry {
	r := NewRegistry()
	_ = r.Register(GraphOrganization, func(raw json.RawMessage, _ *CommandRegistry) error {
		var g OrganizationGraph
		if err := decodeStrict(raw, &g); err != nil {
			return err
		}
		return validateOrganization(g)
	})
	_ = r.Register(GraphWorkflow, func(raw json.RawMessage, c *CommandRegistry) error {
		var g WorkflowGraph
		if err := decodeStrict(raw, &g); err != nil {
			return err
		}
		return validateWorkflow(g, c)
	})
	_ = r.Register(GraphPolicy, func(raw json.RawMessage, c *CommandRegistry) error {
		var g PolicyGraph
		if err := decodeStrict(raw, &g); err != nil {
			return err
		}
		return validatePolicy(g, c)
	})
	return r
}

func decodeStrict(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return fmt.Errorf("decode graph definition: %w", err)
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("graph definition has multiple JSON values")
		}
		return fmt.Errorf("graph definition trailing data: %w", err)
	}
	return nil
}

func sortGraphTypes(v []GraphType) {
	for i := 0; i < len(v); i++ {
		for j := i + 1; j < len(v); j++ {
			if v[j] < v[i] {
				v[i], v[j] = v[j], v[i]
			}
		}
	}
}

// CommandRegistry is a closed catalogue. A registered command is not thereby
// executable: execution requires a later explicit executor registration.
type CommandRegistry struct {
	mu    sync.RWMutex
	items map[string]CommandDescriptor
}

func NewCommandRegistry() *CommandRegistry {
	return &CommandRegistry{items: map[string]CommandDescriptor{}}
}
func (r *CommandRegistry) Register(d CommandDescriptor) error {
	if r == nil {
		return fmt.Errorf("command registry is nil")
	}
	if !validID(d.ID) || d.Description == "" {
		return fmt.Errorf("command id and description are required")
	}
	if d.ExecutionState == "" {
		d.ExecutionState = "contract_only"
	}
	switch d.ExecutionState {
	case "contract_only", "runtime_control":
	default:
		return fmt.Errorf("command %q: unsupported execution_state %q", d.ID, d.ExecutionState)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[d.ID]; ok {
		return fmt.Errorf("command %q already registered", d.ID)
	}
	r.items[d.ID] = d
	return nil
}
func (r *CommandRegistry) Lookup(id string) (CommandDescriptor, bool) {
	if r == nil {
		return CommandDescriptor{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.items[id]
	return d, ok
}
func (r *CommandRegistry) List() []CommandDescriptor {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]CommandDescriptor, 0, len(r.items))
	for _, d := range r.items {
		out = append(out, d)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].ID < out[i].ID {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
func DefaultCommands() *CommandRegistry {
	r := NewCommandRegistry()
	items := []CommandDescriptor{
		{ID: "assignment.create", Description: "Create a management assignment"},
		{ID: "assignment.acknowledge", Description: "Record that the assigned executor has seen the assignment"},
		{ID: "assignment.start", Description: "Release an acknowledged assignment to its registered executor"},
		{ID: "assignment.schedule.create", Description: "Create a schedule slot for an active assignment"},
		{ID: "assignment.read", Description: "Read assignments addressed to the authenticated participant"},
		{ID: "assignment.retry_execution", Description: "Owner-authorized restart of a failed assignment execution cycle"},
		{ID: "assignment.retry_review", Description: "Owner-authorized retry of a failed review handoff without restarting execution"},
		{ID: "assignment.report_blocked", Description: "Report that an assignment is blocked"},
		{ID: "assignment.request_clarification", Description: "Request clarification for an assignment"},
		{ID: "assignment.submit_result", Description: "Submit an assignment result"},
		{ID: "assignment.review_result", Description: "Review a submitted assignment result"},
		{ID: "assignment.resolve_blocker", Description: "Resolve a blocked assignment"},
		{ID: "assignment.resolve_clarification", Description: "Respond to an assignment clarification request"},
		{ID: "directive.issue", Description: "Issue a management directive"},
		{ID: "governance.message.send", Description: "Send a message to another governance participant"},
		{ID: "governance.report.submit", Description: "Submit a report to another governance participant"},
		{ID: "governance.request.send", Description: "Send a request to another governance participant"},
		{ID: "governance.recommendation.send", Description: "Send a recommendation to another governance participant"},
		{ID: "governance.consultation.open", Description: "Open a consultation with another governance participant"},
		{ID: "governance.interactions.read", Description: "Read Governance interactions involving the authenticated participant"},
		{ID: "governance.request.close", Description: "Close a completed Governance request created by the authenticated participant"},
		{ID: "governance.request.deadline_escalate", Description: "Escalate an overdue interdepartmental request to the Owner"},
		{ID: "governance.role.command", Description: "Issue an Owner command to an AI role"},
		{ID: "intervention.propose", Description: "Propose an intervention"},
		{ID: "process.complete", Description: "Complete a workflow process", ExecutionState: "runtime_control"},
		{ID: "process.escalate", Description: "Escalate a workflow process"},
		// Policy reauthorization is a policy-checked service operation implemented
		// by GraphStore.ReauthorizeProcessPolicy. Register its identifier so
		// immutable Policy Graphs can validate references to it; registration does
		// not make it an arbitrary runtime-control command.
		{ID: "process.policy.reauthorize", Description: "Reauthorize a running process to a newer Policy Graph version"},
		{ID: "process.read", Description: "Read a workflow process state"},
		{ID: "process.events.read", Description: "Read immutable workflow process audit events"},
		{ID: "workflow.start", Description: "Start a workflow process", ExecutionState: "runtime_control"},
		{ID: "workflow.advance", Description: "Advance a workflow process", ExecutionState: "runtime_control"},
		{ID: "analysis.decide", Description: "Record the Owner decision for a completed process analysis"},
		// Methodology department commands are policy-addressable contracts. They
		// remain contract_only until dedicated runtime handlers are registered.
		{ID: "methodology.department.organize", Description: "Organize the Methodology Department"},
		{ID: "methodology.standard.set", Description: "Set methodological standards within the Methodology Department"},
		{ID: "methodology.program.review", Description: "Review learning programs for methodological compliance"},
		{ID: "methodology.material.review", Description: "Review learning materials for methodological compliance"},
		{ID: "methodology.executor.assign", Description: "Assign executors within the Methodology Department"},
		{ID: "methodology.change.propose", Description: "Submit a proposal for a systemic educational methodology change to the Owner"},
		{ID: "methodology.department.override", Description: "Owner override of a Methodology Department decision"},
		{ID: "regime_control.inspection.conduct", Description: "Conduct a planned or unplanned inspection across SisFlow"},
		{ID: "regime_control.information.request", Description: "Request information from any SisFlow department"},
		{ID: "regime_control.explanation.request", Description: "Require an explanation in connection with a possible violation"},
		{ID: "regime_control.violation.record", Description: "Record a detected violation"},
		{ID: "regime_control.violation.review", Description: "Review a violation defined by the Code of Violations"},
		{ID: "regime_control.sanction.issue", Description: "Issue a sanction prescribed by the Code of Violations"},
		{ID: "regime_control.sanction.modify", Description: "Cancel, soften, replace or review an imposed sanction"},
		{ID: "regime_control.restriction.apply", Description: "Apply a temporary restriction within the authority defined by the Code"},
		{ID: "regime_control.violation.escalate", Description: "Report a violation not covered by the Code to Owner"},
		{ID: "regime_control.report.submit", Description: "Submit an operational or incident report to Owner"},
		{ID: "regime_control.code.propose", Description: "Propose a change to the Code of Violations for Owner approval"},
		{ID: "regime_control.code.approve", Description: "Approve a change to the Code of Violations as Owner"},
		{ID: "department.decision.override", Description: "Owner override of a department decision"},
		{ID: "regime_control.decision.override", Description: "Owner override of a regime and control decision"},
		{ID: "profile_block.domain.coordinate", Description: "Coordinate work within the Profile Block"},
		{ID: "administrative_apparatus.records.manage", Description: "Maintain administrative records and documentation"},
		{ID: "administrative_apparatus.appointments.manage", Description: "Administer appointments and notifications"},
		{ID: "administrative_apparatus.reports.prepare", Description: "Prepare administrative reports"},
	}
	for _, d := range items {
		_ = r.Register(d)
	}
	return r
}

func Contracts(r *Registry) []ContractDescriptor {
	if r == nil {
		r = DefaultRegistry()
	}
	descriptions := map[GraphType]string{GraphOrganization: "Participants, roles and organizational relationships", GraphWorkflow: "Versioned management process states and transitions", GraphPolicy: "Declarative allow/deny rules for commands and resources"}
	out := make([]ContractDescriptor, 0)
	for _, t := range r.Types() {
		out = append(out, ContractDescriptor{GraphType: t, ContractVersion: ContractVersion, Description: descriptions[t]})
	}
	return out
}
