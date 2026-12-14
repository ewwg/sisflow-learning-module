package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/sisflow/learning-module/internal/governance"
)

// GovernanceRuntime exposes policy-checked Governance commands to the currently
// executing AI role. The actor is supplied by the server-side chat runtime;
// it is never accepted as a tool argument.
type GovernanceRuntime struct {
	Store     *governance.GraphStore
	Selection governance.GraphSelection
}

func NewGovernanceRuntime(db *sql.DB, selection governance.GraphSelection) *GovernanceRuntime {
	if db == nil {
		return nil
	}
	return &GovernanceRuntime{Store: governance.NewGraphStore(db), Selection: selection}
}

func (g *GovernanceRuntime) Tool() ToolDefinition {
	parameters, _ := json.Marshal(map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"operation":    map[string]any{"type": "string", "enum": []string{"start_process", "create_directive", "create_assignment", "assignment_action", "advance_process", "reauthorize_process_policy", "read_process", "read_process_events", "send_message", "send_request", "send_recommendation", "open_consultation", "submit_report", "list_interactions", "read_interaction"}},
			"process_id":   map[string]any{"type": "string"},
			"workflow_id":  map[string]any{"type": "string"},
			"title":        map[string]any{"type": "string"},
			"body":         map[string]any{"type": "string"},
			"directive_id": map[string]any{"type": "string"},
			"assigned_to":  map[string]any{"type": "string"},
			"instructions": map[string]any{"type": "string"},
			"execution": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
				"assignment_item_id": map[string]any{"type": "string"},
				"course_id":          map[string]any{"type": "string"},
				"course_version":     map[string]any{"type": "string"},
			}},
			"assignment_id":  map[string]any{"type": "string"},
			"action":         map[string]any{"type": "string", "enum": []string{"submit", "block", "clarification", "approve", "return", "resolve_blocker", "resolve_clarification"}},
			"payload":        map[string]any{"type": "object"},
			"command":        map[string]any{"type": "string"},
			"context":        map[string]any{"type": "object"},
			"reason":         map[string]any{"type": "string"},
			"recipient_id":   map[string]any{"type": "string"},
			"related_id":     map[string]any{"type": "string"},
			"interaction_id": map[string]any{"type": "string"},
			"limit":          map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
		},
		"required": []string{"operation"},
	})
	return ToolDefinition{Type: "function", Function: ToolFunctionSchema{
		Name:        "governance_execute",
		Description: "Выполнить команду SisFlow Governance от имени текущей AI-роли. Сервер сам задаёт actor; не передавай actor_id, participant_id или role. Межролевые операции send_message, send_request, send_recommendation, open_consultation и submit_report требуют recipient_id, title и body; process_id необязателен, related_id связывает ответ с предыдущим взаимодействием. list_interactions и read_interaction показывают только взаимодействия текущей роли. Отправка проверяется по Organization и Policy Graph; версии графов сохраняются вместе с записью. Для advance_process context является частичным обновлением контекста до проверки условия Workflow.",
		Parameters:  parameters,
	}}
}

type governanceToolArgs struct {
	Operation     string                    `json:"operation"`
	ProcessID     string                    `json:"process_id,omitempty"`
	WorkflowID    string                    `json:"workflow_id,omitempty"`
	Title         string                    `json:"title,omitempty"`
	Body          string                    `json:"body,omitempty"`
	DirectiveID   string                    `json:"directive_id,omitempty"`
	AssignedTo    string                    `json:"assigned_to,omitempty"`
	Instructions  string                    `json:"instructions,omitempty"`
	Execution     *governance.ExecutionSpec `json:"execution,omitempty"`
	AssignmentID  string                    `json:"assignment_id,omitempty"`
	Action        string                    `json:"action,omitempty"`
	Payload       map[string]any            `json:"payload,omitempty"`
	Command       string                    `json:"command,omitempty"`
	Context       map[string]any            `json:"context,omitempty"`
	Reason        string                    `json:"reason,omitempty"`
	RecipientID   string                    `json:"recipient_id,omitempty"`
	RelatedID     string                    `json:"related_id,omitempty"`
	InteractionID string                    `json:"interaction_id,omitempty"`
	Limit         int                       `json:"limit,omitempty"`
}

type governanceExecutionAssignmentContextKey struct{}
type governanceExecutionProcessContextKey struct{}
type governanceActorContextKey struct{}

// WithGovernanceActor binds a server-resolved Organization participant to a
// background role execution. It is never populated from model tool arguments.
func WithGovernanceActor(ctx context.Context, participantID string) context.Context {
	return context.WithValue(ctx, governanceActorContextKey{}, strings.TrimSpace(participantID))
}

// WithGovernanceExecutionAssignment marks the assignment currently being
// completed by Dispatch. The model may work with other Governance objects, but
// Dispatch alone owns the terminal transition of this assignment.
func WithGovernanceExecutionAssignment(ctx context.Context, assignmentID string) context.Context {
	return context.WithValue(ctx, governanceExecutionAssignmentContextKey{}, strings.TrimSpace(assignmentID))
}

// WithGovernanceExecutionProcess binds the process of the active assignment so
// inter-role requests created by its executor remain resumable even when the
// model omits the optional process_id tool argument.
func WithGovernanceExecutionProcess(ctx context.Context, processID string) context.Context {
	return context.WithValue(ctx, governanceExecutionProcessContextKey{}, strings.TrimSpace(processID))
}

// Execute binds the actor to the role that the server resolved for this chat.
// Policy evaluation in GraphStore remains authoritative for every operation.
func (g *GovernanceRuntime) Execute(ctx context.Context, role Role, raw string) (any, error) {
	if g == nil || g.Store == nil {
		return nil, fmt.Errorf("Governance runtime is not configured")
	}
	actor, _ := ctx.Value(governanceActorContextKey{}).(string)
	if strings.TrimSpace(actor) == "" {
		actor = governanceParticipantForRole(role)
	}
	if actor == "" {
		return nil, fmt.Errorf("active AI role %q has no Governance participant mapping", role)
	}
	var args governanceToolArgs
	decoder := json.NewDecoder(bytes.NewBufferString(strings.TrimSpace(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return nil, fmt.Errorf("invalid Governance command arguments: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("Governance command must contain one JSON object")
	}
	if currentAssignmentID, _ := ctx.Value(governanceExecutionAssignmentContextKey{}).(string); currentAssignmentID != "" &&
		args.Operation == "assignment_action" && args.AssignmentID == currentAssignmentID {
		switch args.Action {
		case "submit", "block", "clarification", "approve", "return", "resolve_blocker", "resolve_clarification":
			return nil, fmt.Errorf("the active Governance assignment lifecycle is controlled by Dispatch; report the outcome in your response")
		}
	}
	if args.Operation == "list_interactions" {
		return g.listInteractions(ctx, actor, args.Limit)
	}
	if args.Operation == "read_interaction" {
		if strings.TrimSpace(args.InteractionID) == "" {
			return nil, fmt.Errorf("interaction_id is required")
		}
		return g.getInteraction(ctx, actor, args.InteractionID)
	}
	command, err := governanceCommandForArgs(args)
	if err != nil {
		return nil, err
	}
	if err := g.requireRoleGovernancePermission(ctx, role, command); err != nil {
		return nil, err
	}
	switch args.Operation {
	case "start_process":
		if err := g.Selection.Validate(); err != nil {
			return nil, fmt.Errorf("active Governance graph selection is invalid: %w", err)
		}
		if args.WorkflowID != "" && args.WorkflowID != g.Selection.Workflow.GraphID {
			return nil, fmt.Errorf("workflow_id must match the server-configured active Workflow")
		}
		process, err := g.Store.StartProcessWithAuthority(ctx,
			g.Selection.Workflow.GraphID, g.Selection.Workflow.Version,
			g.Selection.Organization.GraphID, g.Selection.Organization.Version,
			g.Selection.Policy.GraphID, g.Selection.Policy.Version, actor, args.Context)
		if err != nil {
			return nil, err
		}
		return map[string]any{"process": process, "actor_id": actor}, nil
	case "create_directive":
		if strings.TrimSpace(args.ProcessID) == "" || strings.TrimSpace(args.Title) == "" || strings.TrimSpace(args.Body) == "" {
			return nil, fmt.Errorf("process_id, title and body are required")
		}
		directive, err := g.Store.CreateDirective(ctx, args.ProcessID, actor, args.Title, args.Body)
		if err != nil {
			return nil, err
		}
		return map[string]any{"directive": directive, "actor_id": actor}, nil
	case "create_assignment":
		if strings.TrimSpace(args.DirectiveID) == "" || strings.TrimSpace(args.AssignedTo) == "" || strings.TrimSpace(args.Title) == "" || strings.TrimSpace(args.Instructions) == "" {
			return nil, fmt.Errorf("directive_id, assigned_to, title and instructions are required")
		}
		assignment, err := g.Store.CreateAssignmentWithExecution(ctx, args.DirectiveID, actor, args.AssignedTo, args.Title, args.Instructions, args.Execution)
		if err != nil {
			return nil, err
		}
		return map[string]any{"assignment": assignment, "actor_id": actor}, nil
	case "assignment_action":
		if strings.TrimSpace(args.AssignmentID) == "" || strings.TrimSpace(args.Action) == "" {
			return nil, fmt.Errorf("assignment_id and action are required")
		}
		assignment, err := g.Store.AssignmentAction(ctx, args.AssignmentID, actor, args.Action, args.Payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"assignment": assignment, "actor_id": actor}, nil
	case "advance_process":
		if strings.TrimSpace(args.ProcessID) == "" || strings.TrimSpace(args.Command) == "" {
			return nil, fmt.Errorf("process_id and command are required")
		}
		process, err := g.Store.AdvanceProcessWithAuthority(ctx, args.ProcessID, actor, args.Command, args.Context)
		if err != nil {
			return nil, err
		}
		return map[string]any{"process": process, "actor_id": actor}, nil
	case "reauthorize_process_policy":
		if strings.TrimSpace(args.ProcessID) == "" || strings.TrimSpace(args.Reason) == "" {
			return nil, fmt.Errorf("process_id and reason are required")
		}
		if err := g.Selection.Validate(); err != nil {
			return nil, fmt.Errorf("active Governance graph selection is invalid: %w", err)
		}
		process, err := g.Store.ReauthorizeProcessPolicy(ctx, args.ProcessID, actor, g.Selection.Policy.GraphID, g.Selection.Policy.Version, args.Reason)
		if err != nil {
			return nil, err
		}
		return map[string]any{"process": process, "actor_id": actor, "reauthorized": true}, nil
	case "read_process":
		if strings.TrimSpace(args.ProcessID) == "" {
			return nil, fmt.Errorf("process_id is required")
		}
		process, err := g.Store.GetProcess(ctx, args.ProcessID)
		if err != nil {
			return nil, err
		}
		if err = g.authorizeProcessRead(ctx, process, actor, "process.read"); err != nil {
			return nil, err
		}
		return map[string]any{"process": process, "actor_id": actor}, nil
	case "read_process_events":
		if strings.TrimSpace(args.ProcessID) == "" {
			return nil, fmt.Errorf("process_id is required")
		}
		process, err := g.Store.GetProcess(ctx, args.ProcessID)
		if err != nil {
			return nil, err
		}
		if err = g.authorizeProcessRead(ctx, process, actor, "process.events.read"); err != nil {
			return nil, err
		}
		events, err := g.Store.GetProcessEvents(ctx, args.ProcessID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": events, "actor_id": actor}, nil
	case "send_message":
		return g.createInteraction(ctx, actor, args, "message", command)
	case "send_request":
		return g.createInteraction(ctx, actor, args, "request", command)
	case "send_recommendation":
		return g.createInteraction(ctx, actor, args, "recommendation", command)
	case "open_consultation":
		return g.createInteraction(ctx, actor, args, "consultation", command)
	case "submit_report":
		return g.createInteraction(ctx, actor, args, "report", command)
	default:
		return nil, fmt.Errorf("unsupported Governance operation %q", args.Operation)
	}
}

// governanceParticipantForRole derives the Governance participant ID from the
// server-resolved AI role ID. The AI role is never accepted from tool arguments.
// Governance still requires an active matching participant/role assignment in
// the Organization Graph and an explicit allow in the Policy Graph.
func governanceParticipantForRole(role Role) string {
	roleID := strings.TrimSpace(string(role))
	if roleID == "" {
		return ""
	}
	return strings.ReplaceAll(roleID, "_", "-")
}

func governanceCommandForArgs(args governanceToolArgs) (string, error) {
	switch args.Operation {
	case "start_process":
		return "workflow.start", nil
	case "create_directive":
		return "directive.issue", nil
	case "create_assignment":
		return "assignment.create", nil
	case "assignment_action":
		commands := map[string]string{
			"block":                 "assignment.report_blocked",
			"clarification":         "assignment.request_clarification",
			"resolve_blocker":       "assignment.resolve_blocker",
			"resolve_clarification": "assignment.resolve_clarification",
			"submit":                "assignment.submit_result",
			"approve":               "assignment.review_result",
			"return":                "assignment.review_result",
		}
		if command := commands[args.Action]; command != "" {
			return command, nil
		}
		return "", fmt.Errorf("unsupported assignment action %q", args.Action)
	case "advance_process":
		command := strings.TrimSpace(args.Command)
		if command == "" {
			return "", fmt.Errorf("command is required for advance_process")
		}
		return command, nil
	case "reauthorize_process_policy":
		return "process.policy.reauthorize", nil
	case "read_process":
		return "process.read", nil
	case "read_process_events":
		return "process.events.read", nil
	case "send_message":
		return "governance.message.send", nil
	case "send_request":
		return "governance.request.send", nil
	case "send_recommendation":
		return "governance.recommendation.send", nil
	case "open_consultation":
		return "governance.consultation.open", nil
	case "submit_report":
		return "governance.report.submit", nil
	default:
		return "", fmt.Errorf("unsupported Governance operation %q", args.Operation)
	}
}

// requireRoleGovernancePermission is an additional role-catalog allowlist.
// Passing this check never grants authority by itself: each operation is still
// evaluated by the pinned Organization and Policy Graphs in Governance.
func (g *GovernanceRuntime) requireRoleGovernancePermission(ctx context.Context, role Role, command string) error {
	if g == nil || g.Store == nil || g.Store.DB == nil {
		return fmt.Errorf("Governance role permission store is not configured")
	}
	var raw []byte
	err := g.Store.DB.QueryRowContext(ctx, `
		SELECT permissions
		FROM public.ai_roles
		WHERE role_id=$1 AND enabled=true`, string(role),
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("Governance denied: AI role %q is missing or disabled", role)
	}
	if err != nil {
		return fmt.Errorf("load Governance permissions for role %q: %w", role, err)
	}
	var permissions []string
	if len(raw) == 0 || !json.Valid(raw) || json.Unmarshal(raw, &permissions) != nil || permissions == nil {
		return fmt.Errorf("Governance denied: role %q has invalid permissions", role)
	}
	for _, allowed := range permissions {
		if strings.TrimSpace(allowed) == command {
			return nil
		}
	}
	return fmt.Errorf("Governance denied: role %q does not allow command %q", role, command)
}

// authorizeProcessRead applies the Policy Graph pinned to the process; a read
// tool is not an implicit Owner bypass and remains default-deny.
func (g *GovernanceRuntime) authorizeProcessRead(ctx context.Context, p governance.Process, actor, command string) error {
	if p.OrganizationGraphID == "" || p.PolicyGraphID == "" {
		return fmt.Errorf("legacy process has no pinned authority graphs")
	}
	orgDoc, _, err := g.Store.Get(ctx, governance.GraphOrganization, p.OrganizationGraphID, p.OrganizationVersion)
	if err != nil {
		return err
	}
	if err := g.Selection.Validate(); err != nil {
		return err
	}
	policyDoc, status, err := g.Store.Get(ctx, governance.GraphPolicy, g.Selection.Policy.GraphID, g.Selection.Policy.Version)
	if err == nil && status != "published" {
		return fmt.Errorf("active Policy Graph must be published")
	}
	if err != nil {
		return err
	}
	var org governance.OrganizationGraph
	var policy governance.PolicyGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return err
	}
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return err
	}
	principal, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, actor, "workflow."+p.GraphID)
	if err != nil {
		return err
	}
	decision := (governance.PolicyEngine{}).Evaluate(policy, principal, command, "workflow."+p.GraphID, map[string]any{"process_id": p.ID})
	if !decision.Allowed {
		return fmt.Errorf("process read denied: %s", decision.Reason)
	}
	return nil
}
