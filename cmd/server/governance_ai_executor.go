package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"

	"github.com/sisflow/learning-module/internal/ai"
	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/notifications"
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
	notifications notifications.Service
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
	rolePrompt += "\n\nFor Governance interactions, use recipient_id exactly as listed in available_governance_participants in the assignment context. Do not use a role name or local API principal unless that exact value is listed as a participant_id. Interaction process_id is bound by the server to this assignment's pinned process."

	if assignment.Execution != nil && assignment.Execution.Mode == "user_dialogue" {
		return e.executeUserDialogue(ctx, request, role, rolePrompt)
	}

	// One persistent ordinary SisFlow conversation belongs to this dispatch
	// execution. CreateGovernanceExecution is already idempotent by execution ID.
	dataScope := ai.LegacySingleUserDataScope()
	dataScopeKey, scopeErr := dataScope.StorageKey()
	if scopeErr != nil {
		return governance.ExecutionOutcome{}, scopeErr
	}
	conversation, err := e.conversations.CreateGovernanceExecution(ctx, dataScopeKey, roleID, request.ExecutionID)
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
		"execution_id":                       request.ExecutionID,
		"process_id":                         assignment.ProcessID,
		"available_governance_participants":  governanceParticipantDirectory(org, "process."+assignment.ProcessID),
		"governance_interaction_instruction": "For Governance interactions, recipient_id must exactly match a participant_id from available_governance_participants. The process_id is bound to this assignment's pinned process.",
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
	executionCtx := ai.WithGovernanceParticipant(ctx, assignment.AssignedTo)
	executionCtx = ai.WithGovernanceExecutionAssignment(executionCtx, assignment.ID)
	executionCtx = ai.WithGovernanceExecutionProcess(executionCtx, assignment.ProcessID)
	orchestration, err := e.orchestrator.ChatWithDecisionAndEmbeddingForRoleWithScope(executionCtx, ai.LegacySingleUserDataScope(), role.ID, messages, ai.Decision{}, nil, "", conversation.ID, 0)
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("execute Governance assignment as role %q: %w", roleID, err)
	}
	if len(orchestration.GovernanceToolErrors) > 0 {
		return governance.ExecutionOutcome{}, fmt.Errorf("Governance assignment has unresolved tool failures: %s", strings.Join(orchestration.GovernanceToolErrors, "; "))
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

// executeUserDialogue opens a normal user-facing conversation for the
// assignment. Dispatch receives Started, so it keeps the assignment active
// until the dialogue explicitly submits its final report.
func (e governanceAIExecutor) executeUserDialogue(
	ctx context.Context,
	request governance.ExecutionRequest,
	role ai.RoleContext,
	rolePrompt string,
) (governance.ExecutionOutcome, error) {
	assignment := request.Assignment
	if strings.EqualFold(string(role.ID), "content_provider") || strings.EqualFold(string(role.ID), "content-provider") {
		return governance.ExecutionOutcome{}, fmt.Errorf("technical AI role %q cannot be assigned a user-facing dialogue", role.ID)
	}
	dataScope := ai.LegacySingleUserDataScope()
	dataScopeKey, scopeErr := dataScope.StorageKey()
	if scopeErr != nil {
		return governance.ExecutionOutcome{}, scopeErr
	}
	conversation, err := e.conversations.CreateGovernanceAssignmentConversation(
		ctx, dataScopeKey, string(role.ID), assignment.ID, request.ExecutionID,
	)
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("create Governance user dialogue: %w", err)
	}

	// Notify the resident as soon as the assignment has a durable, addressable
	// conversation. Do this before asking the AI role to generate its opening
	// message: the invitation is caused by the assignment, not by the model
	// successfully starting to speak. SourceEventID makes dispatch retries
	// idempotent in the notification store.
	if e.notifications != nil {
		recipientKey, recipientErr := ai.LegacySingleUserNotificationRecipient().Key()
		if recipientErr != nil {
			return governance.ExecutionOutcome{}, recipientErr
		}
		if err := e.notifications.Send(ctx, notifications.Message{
			UserKey:       recipientKey,
			Type:          "info",
			SourceEventID: "governance-user-dialogue-invited:" + request.ExecutionID,
			Title:         role.Title + " приглашает вас на беседу",
			Body:          "Вас пригласили на беседу по поручению «" + assignment.Title + "». Откройте уведомление, чтобы присоединиться.",
			Metadata: map[string]interface{}{
				"source":          "governance_user_dialogue",
				"event_type":      "user_dialogue_invited",
				"conversation_id": conversation.ID,
				"assignment_id":   assignment.ID,
				"process_id":      assignment.ProcessID,
				"execution_id":    request.ExecutionID,
				"role":            string(role.ID),
				"url":             "/ai?conversation_id=" + url.QueryEscape(conversation.ID) + "&role=" + url.QueryEscape(string(role.ID)),
			},
		}); err != nil {
			return governance.ExecutionOutcome{}, fmt.Errorf("notify user about Governance dialogue: %w", err)
		}
	}

	openingKey := "governance-user-dialogue-opening:" + request.ExecutionID
	if _, found, lookupErr := e.conversations.MessageByIdempotencyKey(ctx, conversation.ID, openingKey); lookupErr != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("check persisted user-dialogue opening: %w", lookupErr)
	} else if !found {
		dialoguePrompt := strings.TrimSpace(rolePrompt) + `

ТЕБЕ НАЗНАЧЕНА ПОЛЬЗОВАТЕЛЬСКАЯ БЕСЕДА В РАМКАХ GOVERNANCE-ПОРУЧЕНИЯ.
Ты общаешься непосредственно с пользователем в обычном чате SisFlow от имени своей назначенной роли.
Начни разговор с ясного, естественного сообщения: кратко обозначь цель беседы и предложи пользователю начать.
Не упоминай внутренние идентификаторы, Dispatch, execution, модели или техническую реализацию.
Не утверждай, что поручение уже выполнено. Не выдавай предположения за факты.
Уважай самостоятельность пользователя: не принуждай, не манипулируй, не ставь диагнозов и не обещай клиническую помощь.
Это начало многотурового диалога. Не формируй итоговый отчёт и не вызывай операцию завершения поручения.`
		assignmentInput, marshalErr := json.Marshal(map[string]any{
			"assignment_id": assignment.ID,
			"process_id":    assignment.ProcessID,
			"execution_id":  request.ExecutionID,
			"title":         assignment.Title,
			"instructions":  assignment.Instructions,
		})
		if marshalErr != nil {
			return governance.ExecutionOutcome{}, fmt.Errorf("encode user-dialogue assignment: %w", marshalErr)
		}
		messages := []ai.Message{
			{Role: "system", Content: dialoguePrompt},
			{Role: "user", Content: "Начни назначенную беседу. Контекст поручения:\n" + string(assignmentInput)},
		}
		executionCtx := ai.WithGovernanceParticipant(ctx, assignment.AssignedTo)
		executionCtx = ai.WithGovernanceExecutionAssignment(executionCtx, assignment.ID)
		executionCtx = ai.WithGovernanceExecutionProcess(executionCtx, assignment.ProcessID)
		openingResult, chatErr := e.orchestrator.ChatWithDecisionAndEmbeddingForRoleWithScope(
			executionCtx, ai.LegacySingleUserDataScope(), role.ID, messages, ai.Decision{}, nil, "", conversation.ID, 0,
		)
		if chatErr != nil {
			return governance.ExecutionOutcome{}, fmt.Errorf("generate user-dialogue opening as role %q: %w", role.ID, chatErr)
		}
		if len(openingResult.GovernanceToolErrors) > 0 {
			return governance.ExecutionOutcome{}, fmt.Errorf("user-dialogue opening has unresolved Governance tool failures: %s", strings.Join(openingResult.GovernanceToolErrors, "; "))
		}
		opening := strings.TrimSpace(openingResult.Answer)
		if opening == "" {
			return governance.ExecutionOutcome{}, fmt.Errorf("AI role %q generated an empty user-dialogue opening", role.ID)
		}
		if _, appendErr := e.conversations.AppendOnce(
			ctx, conversation.ID, "assistant", opening, openingKey,
			map[string]any{
				"kind":          "governance_user_dialogue_opening",
				"assignment_id": assignment.ID,
				"execution_id":  request.ExecutionID,
				"role_id":       string(role.ID),
				"model":         openingResult.Model,
			},
		); appendErr != nil {
			return governance.ExecutionOutcome{}, fmt.Errorf("persist user-dialogue opening: %w", appendErr)
		}
	}

	started, err := json.Marshal(map[string]string{
		"mode":            "user_dialogue",
		"conversation_id": conversation.ID,
		"assignment_id":   assignment.ID,
		"process_id":      assignment.ProcessID,
		"execution_id":    request.ExecutionID,
		"role_id":         string(role.ID),
		"status":          "started",
	})
	if err != nil {
		return governance.ExecutionOutcome{}, fmt.Errorf("encode started user dialogue: %w", err)
	}
	log.Printf("[Governance][dispatch] user dialogue started assignment_id=%q execution_id=%q conversation_id=%q role=%q",
		assignment.ID, request.ExecutionID, conversation.ID, role.ID)
	return governance.ExecutionOutcome{Started: started}, nil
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

func governanceParticipantDirectory(org governance.OrganizationGraph, resource string) []map[string]any {
	participants := make([]map[string]any, 0, len(org.Participants))
	for _, participant := range org.Participants {
		if participant.Status != "active" {
			continue
		}
		principal, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, participant.ID, resource)
		if err != nil {
			continue
		}
		participants = append(participants, map[string]any{
			"participant_id": participant.ID,
			"display_name":   participant.DisplayName,
			"kind":           participant.Kind,
			"role_ids":       principal.Roles,
		})
	}
	return participants
}

// resolveGovernanceAssignmentReviewer resolves an independent reviewer for a
// submitted assignment. The initiator must be an active AI participant in the
// pinned Organization Graph; no external or synthetic API principal is accepted.
// If the initiator is also the executor, an independent Owner reviews the result.
func resolveGovernanceAssignmentReviewer(org governance.OrganizationGraph, initiatorID, assigneeID, resource string) (string, string, error) {
	if initiatorID == "" {
		return "", "", fmt.Errorf("assignment initiator must be a server-resolved Organization Graph participant")
	}
	if initiatorID != assigneeID {
		roleID, err := resolveGovernanceAIAssigneeRole(org, initiatorID, resource)
		if err != nil {
			return "", "", err
		}
		return initiatorID, roleID, nil
	}
	return resolveGovernanceOwnerReviewer(org, assigneeID)
}

func resolveGovernanceOwnerReviewer(org governance.OrganizationGraph, excludedParticipantID string) (string, string, error) {
	seen := make(map[string]struct{})
	reviewers := make([]string, 0)
	for _, assignment := range org.RoleAssignments {
		if assignment.RoleID != "owner" || assignment.Status != "active" || assignment.ParticipantID == excludedParticipantID {
			continue
		}
		for _, participant := range org.Participants {
			if participant.ID == assignment.ParticipantID && participant.Kind == "agent" && participant.Status == "active" {
				if _, exists := seen[participant.ID]; !exists {
					reviewers = append(reviewers, participant.ID)
					seen[participant.ID] = struct{}{}
				}
				break
			}
		}
	}
	if len(reviewers) != 1 {
		return "", "", fmt.Errorf("assignment review requires exactly one active Owner AI participant distinct from assignee %q in the pinned Organization Graph; found %d", excludedParticipantID, len(reviewers))
	}
	return reviewers[0], "owner", nil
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

// runGovernanceAssignmentReview invokes the pinned initiator role (normally
// Owner) through the same AI Orchestrator and Governance tool path used by
// ordinary role execution. The model must perform a real approve/return action;
// a prose-only response never advances the assignment.
func runGovernanceAssignmentReview(
	ctx context.Context,
	store *governance.GraphStore,
	roles ai.RoleResolver,
	prompts governanceAIRolePromptStore,
	orchestrator *ai.Orchestrator,
	assignment governance.Assignment,
) error {
	if store == nil || roles == nil || prompts == nil || orchestrator == nil {
		return fmt.Errorf("Governance assignment review dependencies are not configured")
	}
	if assignment.Status != "result_submitted" {
		return fmt.Errorf("assignment %s is not submitted for review (status=%s)", assignment.ID, assignment.Status)
	}
	if strings.TrimSpace(assignment.ProcessID) == "" || strings.TrimSpace(assignment.CreatedBy) == "" {
		return fmt.Errorf("assignment %s has no process or initiator", assignment.ID)
	}

	process, err := store.GetProcess(ctx, assignment.ProcessID)
	if err != nil {
		return fmt.Errorf("load review process: %w", err)
	}
	if process.OrganizationGraphID == "" || process.OrganizationVersion < 1 {
		return fmt.Errorf("review process has no pinned Organization Graph")
	}
	orgDoc, status, err := store.Get(ctx, governance.GraphOrganization, process.OrganizationGraphID, process.OrganizationVersion)
	if err != nil {
		return fmt.Errorf("load pinned Organization Graph for review: %w", err)
	}
	if status != "published" {
		return fmt.Errorf("pinned Organization Graph for review is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return fmt.Errorf("decode pinned Organization Graph for review: %w", err)
	}
	reviewerParticipantID, roleID, err := resolveGovernanceAssignmentReviewer(org, assignment.CreatedBy, assignment.AssignedTo, "assignment."+assignment.ID)
	if err != nil {
		return fmt.Errorf("resolve assignment reviewer: %w", err)
	}
	role, err := roles.ResolveRole(ctx, roleID, "")
	if err != nil {
		return fmt.Errorf("resolve initiator AI role %q: %w", roleID, err)
	}
	if string(role.ID) != roleID {
		return fmt.Errorf("AI role resolver returned %q for initiator role %q", role.ID, roleID)
	}
	rolePrompt, err := prompts.GovernanceRoleContext(role)
	if err != nil {
		return fmt.Errorf("load initiator Governance instructions: %w", err)
	}
	resultJSON, err := json.Marshal(assignment.Result)
	if err != nil {
		return fmt.Errorf("encode submitted assignment result: %w", err)
	}
	reviewInput, err := json.Marshal(map[string]any{
		"assignment_id": assignment.ID,
		"process_id":    assignment.ProcessID,
		"title":         assignment.Title,
		"instructions":  assignment.Instructions,
		"assigned_to":   assignment.AssignedTo,
		"submitted_by":  assignment.AssignedTo,
		"result":        json.RawMessage(resultJSON),
	})
	if err != nil {
		return fmt.Errorf("encode assignment review input: %w", err)
	}

	systemPrompt := strings.TrimSpace(rolePrompt) + `

ТЕБЕ АВТОМАТИЧЕСКИ ПЕРЕДАН РЕЗУЛЬТАТ ПОРУЧЕНИЯ НА НЕЗАВИСИМУЮ ПРОВЕРКУ.
Проверь результат по исходным инструкциям. Выполни ровно одно реальное действие через governance_execute:
- operation="assignment_action", assignment_id из отчёта, action="approve", если результат полностью соответствует поручению;
- operation="assignment_action", assignment_id из отчёта, action="return", если результат требует доработки; в этом случае обязательно передай payload.comment с конкретным перечнем недостающего или ошибочного.
Не ограничивайся текстовой оценкой. Не заявляй о принятии или возврате, пока инструмент не подтвердил действие. Не создавай новое поручение и не отправляй межролевое сообщение вместо проверки.`
	messages := []ai.Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: "Проверь сданный результат этого поручения:\n" + string(reviewInput)},
	}
	// The local Governance API principal is not an AI participant. When it
	// initiated the process, the Organization Graph's active Owner agent is
	// the reviewer; Governance actions must execute as that agent.
	reviewCtx := ai.WithGovernanceParticipant(ctx, reviewerParticipantID)
	reviewCtx = ai.WithGovernanceExecutionProcess(reviewCtx, assignment.ProcessID)
	reviewCtx = ai.WithGovernanceAssignmentReview(reviewCtx, assignment.ID)
	orchestration, err := orchestrator.ChatWithDecisionAndEmbeddingForRoleWithScope(reviewCtx, ai.LegacySingleUserDataScope(), role.ID, messages, ai.Decision{}, nil, "", "", 0)
	if err != nil {
		return fmt.Errorf("initiator AI review failed: %w", err)
	}
	current, err := store.GetAssignment(ctx, assignment.ID)
	if err != nil {
		return fmt.Errorf("verify initiator review action: %w", err)
	}
	// A tool call can commit the assignment transition and then report an
	// ancillary failure. The persisted assignment is the source of truth.
	if len(orchestration.GovernanceToolErrors) > 0 && current.Status != "completed" &&
		!(current.Status == "assigned" && strings.TrimSpace(current.ReviewComment) != "") {
		return fmt.Errorf("initiator review had Governance tool failures: %s", strings.Join(orchestration.GovernanceToolErrors, "; "))
	}
	switch current.Status {
	case "completed":
		log.Printf("[Governance][review] event=governance.assignment.approved assignment_id=%q initiator=%q reviewer=%q role=%q model=%q", assignment.ID, assignment.CreatedBy, reviewerParticipantID, roleID, orchestration.Model)
		return nil
	case "assigned":
		if strings.TrimSpace(current.ReviewComment) == "" {
			return fmt.Errorf("initiator role %q returned assignment %s without a review comment", roleID, assignment.ID)
		}
		log.Printf("[Governance][review] event=governance.assignment.returned assignment_id=%q initiator=%q reviewer=%q role=%q model=%q", assignment.ID, assignment.CreatedBy, reviewerParticipantID, roleID, orchestration.Model)
		return nil
	default:
		return fmt.Errorf("initiator role %q did not approve or return assignment %s (status remains %s); model response: %q", roleID, assignment.ID, current.Status, orchestration.Answer)
	}
}
