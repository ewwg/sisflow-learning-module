package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/internal/ai"
	"github.com/sisflow/learning-module/internal/governance"
)

type governanceAIProcessStore interface {
	GetProcess(context.Context, string) (governance.Process, error)
	Get(context.Context, governance.GraphType, string, int) (governance.Document, string, error)
}

type governanceAIRolePromptStore interface {
	GovernanceRoleContext(ai.RoleContext) (string, error)
	GovernanceExecutionContract() (string, error)
}

// governanceAIExecutor is the single executor for every AI participant.
// Participant -> role is resolved from the Organization Graph pinned to the
// assignment's process; role -> model -> provider is resolved by AI Service.
type governanceAIExecutor struct {
	graphs        governanceAIProcessStore
	roles         ai.RoleResolver
	prompts       governanceAIRolePromptStore
	conversations *ai.ConversationStore
	orchestrator  *ai.Orchestrator
}

func (e governanceAIExecutor) Execute(ctx context.Context, request governance.ExecutionRequest) (governance.ExecutionOutcome, error) {
	if e.graphs == nil || e.roles == nil || e.prompts == nil || e.conversations == nil || e.orchestrator == nil {
		return governance.ExecutionOutcome{BlockedReason: "universal AI executor is not fully configured"}, nil
	}
	assignment := request.Assignment
	if strings.TrimSpace(assignment.ProcessID) == "" || strings.TrimSpace(assignment.AssignedTo) == "" {
		return governance.ExecutionOutcome{BlockedReason: "assignment process and recipient are required"}, nil
	}

	process, err := e.graphs.GetProcess(ctx, assignment.ProcessID)
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("load assignment process: %w", err)
	}
	if process.OrganizationGraphID == "" || process.OrganizationVersion < 1 {
		return governance.ExecutionOutcome{BlockedReason: "assignment process has no pinned Organization Graph"}, nil
	}
	orgDoc, status, err := e.graphs.Get(ctx, governance.GraphOrganization, process.OrganizationGraphID, process.OrganizationVersion)
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("load pinned Organization Graph: %w", err)
	}
	if status != "published" {
		return governance.ExecutionOutcome{BlockedReason: "pinned Organization Graph is not published"}, nil
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("decode pinned Organization Graph: %w", err)
	}

	roleID, err := resolveGovernanceAIAssigneeRole(org, assignment.AssignedTo, "assignment."+assignment.ID)
	if err != nil {
		return governance.ExecutionOutcome{BlockedReason: err.Error()}, nil
	}
	role, err := e.roles.ResolveRole(ctx, roleID, "")
	if err != nil {
		return governance.ExecutionOutcome{BlockedReason: fmt.Sprintf("AI role %q is unavailable: %v", roleID, err)}, nil
	}
	if string(role.ID) != roleID {
		return governance.ExecutionOutcome{BlockedReason: fmt.Sprintf("AI role resolver returned %q for requested role %q", role.ID, roleID)}, nil
	}
	rolePrompt, err := e.prompts.GovernanceRoleContext(role)
	if err != nil {
		return governance.ExecutionOutcome{BlockedReason: fmt.Sprintf("load instructions for AI role %q: %v", roleID, err)}, nil
	}
	sharedContract, err := e.prompts.GovernanceExecutionContract()
	if err != nil {
		return governance.ExecutionOutcome{BlockedReason: fmt.Sprintf("load shared Governance execution contract: %v", err)}, nil
	}
	rolePrompt = strings.TrimSpace(rolePrompt) + "\n\n" + strings.TrimSpace(sharedContract)

	// One persistent ordinary SisFlow conversation belongs to the assignment across
	// dispatch cycles. Each cycle still has its own execution ID and result key.
	conversation, err := e.conversations.CreateGovernanceAssignmentConversation(ctx, "local-user", roleID, assignment.ID, request.ExecutionID)
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("open Governance execution conversation: %w", err)
	}

	// If a previous worker attempt already completed the model response but
	// failed before Dispatch submitted it, reuse the durable result verbatim.
	if stored, found, lookupErr := e.conversations.GovernanceExecutionResult(ctx, conversation.ID, request.ExecutionID); lookupErr != nil {
		return governance.ExecutionOutcome{}, lookupErr
	} else if found {
		result, normalizeErr := normalizeGovernanceAIResult(stored.Content)
		if normalizeErr != nil {
			return governance.ExecutionOutcome{}, fmt.Errorf("decode persisted Governance execution result: %w", normalizeErr)
		}
		return governance.ExecutionOutcome{Result: result}, nil
	}

	assignmentContext, err := json.Marshal(map[string]any{
		"execution_id": request.ExecutionID,
		"assignment": map[string]any{
			"id": assignment.ID, "directive_id": assignment.DirectiveID,
			"title": assignment.Title, "instructions": assignment.Instructions,
			"execution": assignment.Execution,
		},
	})
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("encode assignment context: %w", err)
	}
	if _, err := e.conversations.AppendOnce(ctx, conversation.ID, "user", string(assignmentContext),
		"governance-execution-input:"+request.ExecutionID, map[string]any{"kind": "governance_assignment", "execution_id": request.ExecutionID, "assignment_id": assignment.ID}); err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("persist Governance assignment context: %w", err)
	}
	history, err := e.conversations.History(ctx, conversation.ID, 100)
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("restore Governance execution history: %w", err)
	}
	messages := make([]ai.Message, 0, len(history)+1)
	messages = append(messages, ai.Message{Role: "system", Content: rolePrompt})
	messages = append(messages, history...)
	executionCtx := ai.WithGovernanceExecutionAssignment(ctx, assignment.ID)
	executionCtx = ai.WithGovernanceExecutionProcess(executionCtx, assignment.ProcessID)
	executionCtx = ai.WithGovernanceActor(executionCtx, assignment.AssignedTo)
	orchestration, err := e.orchestrator.ChatWithDecisionAndEmbeddingForRole(executionCtx, "local-user", role.ID, messages, ai.Decision{}, nil, "", conversation.ID, 0)
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("execute Governance assignment as role %q: %w", roleID, err)
	}
	
	// A request/consultation remains open until a linked report arrives. Keep
	// the assignment active instead of submitting a premature terminal result.
	var pendingInteractionIDs []string
	rows, queryErr := e.conversations.DB.QueryContext(ctx, `SELECT gi.id::text
		FROM public.governance_interactions gi
		WHERE gi.process_id=$1::uuid AND gi.sender_id=$2
		  AND gi.interaction_type IN ('request','consultation') AND gi.status='open'
		  AND NOT EXISTS (SELECT 1 FROM public.governance_interactions reply WHERE reply.related_id=gi.id AND reply.sender_id=gi.recipient_id)
		ORDER BY gi.created_at,gi.id`, assignment.ProcessID, assignment.AssignedTo)
	if queryErr != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("check outstanding inter-role requests: %w", queryErr)
	}
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return governance.ExecutionOutcome{}, scanErr
		}
		pendingInteractionIDs = append(pendingInteractionIDs, id)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		rows.Close()
		return governance.ExecutionOutcome{}, rowsErr
	}
	rows.Close()
	if len(pendingInteractionIDs) > 0 {
		waiting, _ := json.Marshal(map[string]any{"waiting_for_interactions": pendingInteractionIDs})
		return governance.ExecutionOutcome{Started: waiting}, nil
	}
	result, err := normalizeGovernanceAIResult(orchestration.Answer)
	if err != nil {
		return governance.ExecutionOutcome{}, err
	}
	if _, err := e.conversations.AppendOnce(ctx, conversation.ID, "assistant", string(result),
		"governance-execution-result:"+request.ExecutionID, map[string]any{"kind": "governance_assignment_result", "execution_id": request.ExecutionID, "assignment_id": assignment.ID, "model": orchestration.Model, "tool_calls": orchestration.ToolCalls}); err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("persist Governance execution result: %w", err)
	}
	return governance.ExecutionOutcome{Result: result}, nil
}

func resolveGovernanceAIAssigneeRole(org governance.OrganizationGraph, participantID, resource string) (string, error) {
	var participant *governance.Participant
	for i := range org.Participants {
		if org.Participants[i].ID == participantID {
			participant = &org.Participants[i]
			break
		}
	}
	if participant == nil || participant.Status != "active" {
		return "", fmt.Errorf("AI recipient %q is missing or inactive in its pinned Organization Graph", participantID)
	}
	if participant.Kind != "agent" {
		return "", fmt.Errorf("recipient %q is not an AI agent", participantID)
	}
	principal, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)
	if err != nil {
		return "", fmt.Errorf("resolve AI recipient role: %w", err)
	}
	if len(principal.Roles) != 1 {
		return "", fmt.Errorf("AI participant %q must have exactly one active role for this assignment; found %d", participantID, len(principal.Roles))
	}
	return principal.Roles[0], nil
}

func normalizeGovernanceAIResult(answer string) (json.RawMessage, error) {
	value := strings.TrimSpace(answer)
	if strings.HasPrefix(value, "```") {
		if newline := strings.IndexByte(value, '\n'); newline >= 0 {
			value = strings.TrimSpace(value[newline+1:])
		}
		value = strings.TrimSpace(strings.TrimSuffix(value, "```"))
	}
	if value == "" {
		return nil, fmt.Errorf("AI executor returned an empty result")
	}
	if json.Valid([]byte(value)) {
		return json.RawMessage(value), nil
	}
	encoded, err := json.Marshal(map[string]string{"content": value})
	if err != nil {
		return nil, fmt.Errorf("encode AI executor result: %w", err)
	}
	return json.RawMessage(encoded), nil
}
