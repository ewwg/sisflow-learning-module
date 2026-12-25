package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/policy"
	"github.com/sisflow/learning-module/notifications"
)

// GovernanceRuntime exposes policy-checked Governance commands to the currently
// executing AI role. The actor is supplied by the server-side chat runtime;
// it is never accepted as a tool argument.
type GovernanceRuntime struct {
	DB                       *sql.DB
	Store                    *governance.GraphStore
	Selection                governance.GraphSelection
	Conversations            *ConversationStore
	PolicyEngine             *policy.Engine
	ProcessReadAuthorization *governanceProcessReadAuthorizer
}

func NewGovernanceRuntime(db *sql.DB, selection governance.GraphSelection, outboxes ...*notifications.PolicyOutbox) *GovernanceRuntime {
	if db == nil {
		return nil
	}
	runtime := &GovernanceRuntime{DB: db, Store: governance.NewGraphStore(db, outboxes...), Selection: selection, Conversations: &ConversationStore{DB: db}, PolicyEngine: &policy.Engine{DB: db, ContextBuilder: policy.NewContextBuilder()}}
	processReadAuthorization, err := newGovernanceProcessReadAuthorizer(db)
	if err == nil {
		runtime.ProcessReadAuthorization = processReadAuthorization
		runtime.Store.SetRegistryAuthorizer(processReadAuthorization)
	}
	return runtime
}

func (g *GovernanceRuntime) Tool() ToolDefinition {
	parameters, _ := json.Marshal(map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"operation":    map[string]any{"type": "string", "enum": []string{"start_process", "delegate_task", "decide_analysis", "create_directive", "create_assignment", "assignment_action", "complete_user_dialogue", "end_user_dialogue", "record_user_dialogue_end_request", "check_user_dialogue_end", "start_assignment", "retry_execution", "retry_review", "advance_process", "reauthorize_process_policy", "read_process", "read_process_events", "send_message", "send_request", "send_recommendation", "open_consultation", "submit_report", "decline_request", "close_request", "list_interactions", "read_interaction"}},
			"process_id":   map[string]any{"type": "string"},
			"approved":     map[string]any{"type": "boolean"},
			"workflow_id":  map[string]any{"type": "string"},
			"title":        map[string]any{"type": "string"},
			"body":         map[string]any{"type": "string"},
			"directive_id": map[string]any{"type": "string"},
			"assigned_to": map[string]any{
				"type":        "string",
				"description": "Активный AI-участник Organization Graph, который исполняет поручение (например, trainer). Для user_dialogue указывается роль Тренера, а не пользователь, с которым он будет разговаривать.",
			},
			"instructions": map[string]any{"type": "string"},
			"execution": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"assignment_item_id": map[string]any{"type": "string"},
					"course_id":          map[string]any{"type": "string"},
					"course_version":     map[string]any{"type": "string"},
					"mode": map[string]any{
						"type":        "string",
						"enum":        []string{"learning", "user_dialogue"},
						"description": "user_dialogue — назначенная AI-роли беседа с пользователем; для этого режима поля курса не передаются.",
					},
				},
			},
			"assignment_id": map[string]any{"type": "string"},
			"action":        map[string]any{"type": "string", "enum": []string{"submit", "block", "clarification", "approve", "return", "resolve_blocker", "resolve_clarification"}},
			"payload":       map[string]any{"type": "object"},
			"result":        map[string]any{"type": "object", "description": "Структурированный итог беседы для проверки Owner."},
			"outcome": map[string]any{
				"type":        "string",
				"enum":        []string{"completed", "interrupted", "not_allowed"},
				"description": "Решение по завершению контакта. completed — представитель завершает контакт после отдельной проверки Policy Engine; interrupted — техническое прерывание; not_allowed — отказ в завершении по запросу пользователя без закрытия беседы.",
			},
			"command":        map[string]any{"type": "string"},
			"context":        map[string]any{"type": "object"},
			"reason":         map[string]any{"type": "string"},
			"priority":       map[string]any{"type": "string", "enum": []string{"P1", "P2"}, "description": "Приоритет управленческого поручения: P1 — высокий, P2 — обычный (по умолчанию)."},
			"recipient_id":   map[string]any{"type": "string"},
			"related_id":     map[string]any{"type": []string{"string", "null"}},
			"interaction_id": map[string]any{"type": "string"},
			"due_at":         map[string]any{"type": "string", "description": "Обязательный срок ответа ISO 8601 для запроса между руководителями подразделений."},
			"limit":          map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
		},
		"required": []string{"operation"},
	})

	return ToolDefinition{
		Type: "function",
		Function: ToolFunctionSchema{
			Name:        "governance_execute",
			Description: "Выполнить команду SisFlow Governance от имени текущей AI-роли. Для обычного управленческого поручения Owner используй одну операцию delegate_task: сервер штатно создаст/продолжит процесс, зафиксирует решение, создаст директиву и назначение; Dispatch и проверка результата работают асинхронно. Передавай process_id только для продолжения уже существующего процесса. Сервер определяет participant по активному Organization Graph; не передавай actor_id, participant_id или role. Межролевые операции send_message, send_request, send_recommendation, open_consultation и submit_report требуют recipient_id, title и body; process_id необязателен, related_id связывает ответ с предыдущим взаимодействием. send_request и open_consultation ожидают ответ другой AI-роли в пределах доступного времени и возвращают его в результат инструмента; при отсутствии ответа возвращают response_pending. Для запроса между руководителями подразделений обязательно указывай due_at в ISO 8601. Получатель обязан рассмотреть запрос и ответить; если вопрос вне его компетенции, используй decline_request с мотивировкой. Отправитель может закрыть отвеченный запрос через close_request. list_interactions и read_interaction показывают только взаимодействия текущей роли. Отправка и ответы проверяются по Organization и Policy Graph; версии графов сохраняются вместе с записью. Возвращённое поручение не запускается автоматически: после явного решения о доработке назначенный исполнитель вызывает operation=\"start_assignment\" с assignment_id. После терминальной ошибки исполнения только Owner может вызвать operation=\"retry_execution\" для создания нового execution_id; назначенный участник затем заново подтверждает и запускает назначение. После пяти неудачных проверок результата Owner может вызвать operation=\"retry_review\"; эта операция повторяет только проверку и сохраняет прежний execution_id. Решение по этапу analysis фиксируется только через operation=\"decide_analysis\" с process_id, approved и reason; не используй context для установки analysis.approved. При operation=\"create_assignment\" поле assigned_to всегда обозначает исполнителя поручения — активного AI-участника (например, trainer), а не пользователя, с которым этот исполнитель будет взаимодействовать. Чтобы поручить Тренеру беседу с пользователем, укажи assigned_to=\"trainer\" и execution.mode=\"user_dialogue\"; не указывай для этого режима assignment_item_id, course_id или course_version. Создание назначения само выполняет переход Workflow directive → assignment; отдельный workflow.advance перед ним не вызывай. В режиме user_dialogue Dispatch запускает назначенную AI-роль в обычном пользовательском чате, а уведомление отправляется пользователю после фактического открытия беседы. Если резидент явно просит завершить контакт, сначала зафиксируй запрос через record_user_dialogue_end_request, затем обязательно вызови check_user_dialogue_end и следуй его результату. check_user_dialogue_end выполняет серверную проверку по опубликованной версии resident-conversation-end и сохраняет аудит решения. При indeterminate контакт не закрывай. Не принимай решение о допустимости самостоятельно. Представитель также может отдельно инициировать завершение контакта по §6.7 Chat Interaction Policy, если цель контакта достигнута, дальнейшее обсуждение не требуется или контакт следует перенаправить; для этого используй end_user_dialogue с outcome=completed и фактическим reason. Эта операция повторно проверяет действующую политику и закрывает контакт только при decision=allowed. Для отказа по просьбе резидента используй end_user_dialogue outcome=not_allowed только после зарегистрированного запроса и решения not_allowed; беседа остаётся активной. outcome=interrupted используй только для фактического технического прерывания. Во всех случаях укажи reason. end_user_dialogue не меняет состояние Governance-поручения. complete_user_dialogue только передаёт отчёт Owner и не меняет состояние жизненного цикла беседы; отдельное решение о завершении контакта всегда принимается отдельно через end_user_dialogue. Не используй эти операции для оценки поведения или назначения санкций. Все проверки допустимости завершения контакта выполняются через Policy Engine.",
			Parameters:  parameters,
		},
	}
}

type governanceToolArgs struct {
	Operation     string                    `json:"operation"`
	ProcessID     string                    `json:"process_id,omitempty"`
	Approved      *bool                     `json:"approved,omitempty"`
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
	Result        map[string]any            `json:"result,omitempty"`
	Outcome       string                    `json:"outcome,omitempty"`
	Command       string                    `json:"command,omitempty"`
	Context       map[string]any            `json:"context,omitempty"`
	Reason        string                    `json:"reason,omitempty"`
	Priority      string                    `json:"priority,omitempty"`
	RecipientID   string                    `json:"recipient_id,omitempty"`
	RelatedID     string                    `json:"related_id,omitempty"`
	InteractionID string                    `json:"interaction_id,omitempty"`
	DueAt         string                    `json:"due_at,omitempty"`
	Limit         int                       `json:"limit,omitempty"`
}

type governanceParticipantContextKey struct{}
type governanceInteractionDepthContextKey struct{}

// WithGovernanceInteractionDepth bounds nested request/response waits.
func WithGovernanceInteractionDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, governanceInteractionDepthContextKey{}, depth)
}

// WithGovernanceParticipant binds tool execution to a participant resolved
// from the pinned Organization Graph.
func WithGovernanceParticipant(ctx context.Context, participantID string) context.Context {
	return context.WithValue(ctx, governanceParticipantContextKey{}, strings.TrimSpace(participantID))
}

type governanceExecutionAssignmentContextKey struct{}

// WithGovernanceExecutionAssignment marks the assignment currently being
// completed by Dispatch. The model may work with other Governance objects, but
// Dispatch alone owns the terminal transition of this assignment.
func WithGovernanceExecutionAssignment(ctx context.Context, assignmentID string) context.Context {
	return context.WithValue(ctx, governanceExecutionAssignmentContextKey{}, strings.TrimSpace(assignmentID))
}

type governanceExecutionConversationContextKey struct{}

// WithGovernanceExecutionConversation binds a model turn to its persistent user-facing conversation.
func WithGovernanceExecutionConversation(ctx context.Context, conversationID string) context.Context {
	return context.WithValue(ctx, governanceExecutionConversationContextKey{}, strings.TrimSpace(conversationID))
}

type governanceExecutionMessageContextKey struct{}

// WithGovernanceExecutionMessage binds a model turn to the persisted user message that triggered it.
func WithGovernanceExecutionMessage(ctx context.Context, messageID int64) context.Context {
	return context.WithValue(ctx, governanceExecutionMessageContextKey{}, messageID)
}

func currentUserMessageID(ctx context.Context) int64 {
	messageID, _ := ctx.Value(governanceExecutionMessageContextKey{}).(int64)
	return messageID
}

type governanceExecutionIDContextKey struct{}

// WithGovernanceExecutionID binds a chat turn to the current dispatch cycle.
func WithGovernanceExecutionID(ctx context.Context, executionID string) context.Context {
	return context.WithValue(ctx, governanceExecutionIDContextKey{}, strings.TrimSpace(executionID))
}

type governanceExecutionProcessContextKey struct{}

// WithGovernanceExecutionProcess pins Governance interactions made during an
// assignment execution to that assignment's immutable process graph versions.
func WithGovernanceExecutionProcess(ctx context.Context, processID string) context.Context {
	return context.WithValue(ctx, governanceExecutionProcessContextKey{}, strings.TrimSpace(processID))
}

func bindGovernanceInteractionProcess(args *governanceToolArgs, processID string) error {
	if args == nil || strings.TrimSpace(processID) == "" {
		return nil
	}
	switch args.Operation {
	case "send_message", "send_request", "send_recommendation", "open_consultation", "submit_report":
		if current := strings.TrimSpace(args.ProcessID); current != "" && current != processID {
			return fmt.Errorf("Governance interaction process_id %q does not match the assignment's pinned process %q", current, processID)
		}
		args.ProcessID = processID
	}
	return nil
}

// Execute binds the actor to the role that the server resolved for this chat.
// Policy evaluation in GraphStore remains authoritative for every operation.
func (g *GovernanceRuntime) Execute(ctx context.Context, role Role, raw string) (any, error) {
	if g == nil || g.Store == nil {
		return nil, fmt.Errorf("Governance runtime is not configured")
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
	if currentAssignmentID, _ := ctx.Value(governanceExecutionAssignmentContextKey{}).(string); currentAssignmentID != "" {
		if result, rejected := activeAssignmentLifecycleToolResult(currentAssignmentID, args); rejected {
			return result, nil
		}
	}
	if processID, ok := ctx.Value(governanceExecutionProcessContextKey{}).(string); ok {
		if err := bindGovernanceInteractionProcess(&args, processID); err != nil {
			return nil, err
		}
	}
	// Conversation lifecycle actions are not Governance state transitions.
	// They are available only in a server-bound user-facing conversation and
	// never change a linked Governance assignment.
	if args.Operation == "record_user_dialogue_end_request" {
		conversationID, _ := ctx.Value(governanceExecutionConversationContextKey{}).(string)
		messageID, _ := ctx.Value(governanceExecutionMessageContextKey{}).(int64)
		if conversationID == "" || messageID <= 0 || g.Conversations == nil {
			return nil, fmt.Errorf("record_user_dialogue_end_request is available only inside a server-bound user conversation")
		}
		if err := g.Conversations.RecordUserDialogueEndRequest(ctx, conversationID, messageID, args.Reason); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "request_recorded": true, "conversation_id": conversationID, "source_message_id": messageID}, nil
	}
	if args.Operation == "check_user_dialogue_end" {
		conversationID, _ := ctx.Value(governanceExecutionConversationContextKey{}).(string)
		messageID, _ := ctx.Value(governanceExecutionMessageContextKey{}).(int64)
		if conversationID == "" || messageID <= 0 {
			return nil, fmt.Errorf("check_user_dialogue_end is available only inside a server-bound user conversation")
		}
		if g.PolicyEngine == nil {
			return nil, fmt.Errorf("conversation policy decision engine is not configured")
		}
		if g.Conversations == nil {
			return nil, fmt.Errorf("conversation store is not configured")
		}
		recorded, recordErr := g.Conversations.HasUserDialogueEndRequest(ctx, conversationID, messageID)
		if recordErr != nil {
			return nil, recordErr
		}
		if !recorded {
			return nil, fmt.Errorf("record_user_dialogue_end_request must be called before policy evaluation")
		}
		decision, err := g.PolicyEngine.CheckConversationEnd(ctx, conversationID, messageID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "decision": decision.Decision, "allowed": decision.Decision == "allowed", "reason": decision.Rationale, "policy_id": decision.PolicyID, "policy_version": decision.PolicyVersion, "matched_rule_ids": decision.MatchedRuleIDs, "missing_context": decision.MissingContext, "audit_id": decision.AuditID, "conversation_id": conversationID}, nil
	}
	if args.Operation == "end_user_dialogue" {
		assignmentID, _ := ctx.Value(governanceExecutionAssignmentContextKey{}).(string)
		conversationID, _ := ctx.Value(governanceExecutionConversationContextKey{}).(string)
		messageID, _ := ctx.Value(governanceExecutionMessageContextKey{}).(int64)
		if conversationID == "" || messageID <= 0 || g.Conversations == nil {
			return nil, fmt.Errorf("end_user_dialogue is available only inside a server-bound user conversation")
		}
		if args.AssignmentID != "" && args.AssignmentID != assignmentID {
			return nil, fmt.Errorf("assignment_id does not match the active user dialogue")
		}
		// A denial is only valid for a persisted resident end request.
		// A representative may independently end a contact under §6.7;
		// both normal completion paths are rechecked against fresh policy context.
		if args.Outcome == "completed" || args.Outcome == "not_allowed" {
			recorded, recordErr := g.Conversations.HasUserDialogueEndRequest(ctx, conversationID, messageID)
			if recordErr != nil {
				return nil, recordErr
			}
			if args.Outcome == "not_allowed" && !recorded {
				return nil, fmt.Errorf("resident end request must be recorded before an end decision")
			}
			// Re-evaluate immediately before committing a decision. This picks up
			// resident-mode and policy-version changes since the prior check.
			if g.PolicyEngine == nil {
				return nil, fmt.Errorf("conversation policy decision engine is not configured")
			}
			decision, checkErr := g.PolicyEngine.CheckConversationEnd(ctx, conversationID, messageID)
			if checkErr != nil {
				return nil, checkErr
			}
			want := "allowed"
			if args.Outcome == "not_allowed" {
				want = "not_allowed"
			}
			if decision.Decision != want {
				return map[string]any{"ok": false, "end_decision_recorded": false, "decision": decision.Decision, "reason": decision.Rationale, "policy_id": decision.PolicyID, "policy_version": decision.PolicyVersion, "audit_id": decision.AuditID, "missing_context": decision.MissingContext, "conversation_id": conversationID}, nil
			}
		}
		if err := g.Conversations.RequestUserDialogueEnd(ctx, conversationID, string(role), args.Outcome, args.Reason, messageID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "end_decision_recorded": true, "outcome": args.Outcome, "conversation_id": conversationID, "assignment_id": assignmentID, "governance_assignment_unchanged": true}, nil
	}
	// Resolve the command once so interaction creation can pass the same
	// canonical command into createInteraction after actor resolution.
	// Read-only interaction listing/lookup use their dedicated authorization
	// path and do not have a role-catalog command here.
	command := ""
	if args.Operation != "list_interactions" && args.Operation != "read_interaction" {
		resolvedCommand, err := governanceCommandForArgs(args)
		if err != nil {
			return nil, err
		}
		command = resolvedCommand

		// Check the role catalog before resolving an Organization participant.
		// This makes an explicit role denial deterministic even when the active
		// graph selection is unavailable, and avoids graph lookups for commands
		// the role is not permitted to invoke.
		if err := g.requireRoleGovernancePermission(ctx, role, command); err != nil {
			return nil, err
		}
	}
	actor, err := g.resolveGovernanceActor(ctx, role, args.ProcessID)
	if err != nil {
		return nil, err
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
	switch args.Operation {
	case "delegate_task":
		return g.delegateTask(ctx, role, actor, args)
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
	case "decide_analysis":
		if strings.TrimSpace(args.ProcessID) == "" || args.Approved == nil || strings.TrimSpace(args.Reason) == "" {
			return nil, fmt.Errorf("process_id, approved and reason are required")
		}
		process, err := g.Store.DecideAnalysis(ctx, args.ProcessID, actor, *args.Approved, args.Reason)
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
	case "complete_user_dialogue":
		boundAssignment, _ := ctx.Value(governanceExecutionAssignmentContextKey{}).(string)
		executionID, _ := ctx.Value(governanceExecutionIDContextKey{}).(string)
		processID, _ := ctx.Value(governanceExecutionProcessContextKey{}).(string)
		conversationID, _ := ctx.Value(governanceExecutionConversationContextKey{}).(string)
		participantID, _ := ctx.Value(governanceParticipantContextKey{}).(string)
		if boundAssignment == "" || executionID == "" || processID == "" || conversationID == "" || participantID == "" || g.Conversations == nil {
			return nil, fmt.Errorf("complete_user_dialogue is available only inside an active assigned user dialogue")
		}
		if args.AssignmentID != "" && args.AssignmentID != boundAssignment {
			return nil, fmt.Errorf("assignment_id does not match the active user dialogue")
		}
		if len(args.Result) == 0 {
			return nil, fmt.Errorf("result object is required to complete the user dialogue")
		}
		existing, lookupErr := g.Store.GetAssignment(ctx, boundAssignment)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if existing.Status == "result_submitted" && existing.DispatchStatus == "awaiting_review" && existing.ExecutionID == executionID {
			var previous map[string]any
			if json.Unmarshal(existing.Result, &previous) == nil && reflect.DeepEqual(previous, args.Result) {
				return map[string]any{"ok": true, "submitted": true, "idempotent": true, "assignment": existing, "execution_id": executionID, "conversation_lifecycle_unchanged": true}, nil
			}
			return nil, fmt.Errorf("a different report has already been submitted for this execution")
		}
		assignment, err := g.Store.AssignmentAction(ctx, boundAssignment, participantID, "submit", map[string]any{
			"result": args.Result, "execution_id": executionID, "source": "ai_user_dialogue",
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "submitted": true, "assignment": assignment, "execution_id": executionID, "conversation_lifecycle_unchanged": true}, nil
	case "start_assignment":
		if strings.TrimSpace(args.AssignmentID) == "" {
			return nil, fmt.Errorf("assignment_id is required")
		}
		assignment, err := g.Store.StartAssignment(ctx, args.AssignmentID, actor, actor)
		if err != nil {
			return nil, err
		}
		return map[string]any{"assignment": assignment, "actor_id": actor}, nil
	case "retry_execution":
		if strings.TrimSpace(args.AssignmentID) == "" {
			return nil, fmt.Errorf("assignment_id is required")
		}
		assignment, err := g.Store.RetryFailedAssignmentExecution(ctx, args.AssignmentID, actor)
		if err != nil {
			return nil, err
		}
		return map[string]any{"assignment": assignment, "actor_id": actor}, nil
	case "retry_review":
		if strings.TrimSpace(args.AssignmentID) == "" {
			return nil, fmt.Errorf("assignment_id is required")
		}
		assignment, err := g.Store.RetryFailedAssignmentReview(ctx, args.AssignmentID, actor)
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
	case "decline_request":
		return g.declineInterdepartmentalRequest(ctx, role, actor, args)
	case "close_request":
		return g.closeInterdepartmentalRequest(ctx, actor, args)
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

// activeAssignmentLifecycleToolResult returns a non-fatal structured tool
// result when an executor tries to control the Assignment currently owned by
// Dispatch. The model can recover in the same execution instead of failing
// the Dispatch attempt.
func activeAssignmentLifecycleToolResult(currentAssignmentID string, args governanceToolArgs) (map[string]any, bool) {
	currentAssignmentID = strings.TrimSpace(currentAssignmentID)
	if currentAssignmentID == "" ||
		(args.Operation != "assignment_action" && args.Operation != "retry_execution" && args.Operation != "retry_review") ||
		strings.TrimSpace(args.AssignmentID) != currentAssignmentID {
		return nil, false
	}
	return map[string]any{
		"ok":          false,
		"code":        "active_assignment_lifecycle_owned_by_dispatch",
		"message":     "Текущее назначение контролируется Dispatch. Не вызывай assignment_action, retry_execution и retry_review для него.",
		"instruction": "Верни результат выполнения, причину блокировки или вопрос на уточнение обычным содержательным ответом. Dispatch сам обработает результат и передаст его Owner на проверку.",
	}, true
}

type managementDelegationRequest struct {
	Title         string                    `json:"title"`
	DirectiveBody string                    `json:"directive_body"`
	AssignedTo    string                    `json:"assigned_to"`
	Instructions  string                    `json:"instructions"`
	Reason        string                    `json:"reason"`
	Priority      string                    `json:"priority"`
	Execution     *governance.ExecutionSpec `json:"execution"`
}

// delegateTask compresses the normal Owner lifecycle into one durable,
// idempotently resumable Governance command. Every state change still goes
// through the existing GraphStore methods and their pinned Policy/Workflow
// checks. Dispatch and Owner review remain owned by the existing workers.
func (g *GovernanceRuntime) delegateTask(ctx context.Context, role Role, actor string, args governanceToolArgs) (any, error) {
	if role != RoleOwner {
		return nil, fmt.Errorf("delegate_task is available only to the Owner role")
	}
	if g.Store == nil || g.Store.DB == nil {
		return nil, fmt.Errorf("Governance database is not configured")
	}

	// The composite operation is not an authority shortcut: preflight the
	// Owner's role-catalog grants, then each GraphStore operation independently
	// evaluates the immutable Policy Graph pinned to the process.
	for _, command := range []string{"workflow.start", "workflow.advance", "analysis.decide", "directive.issue", "assignment.create"} {
		if err := g.requireRoleGovernancePermission(ctx, role, command); err != nil {
			return nil, fmt.Errorf("delegate_task requires %s: %w", command, err)
		}
	}

	var process governance.Process
	var err error
	if strings.TrimSpace(args.ProcessID) == "" {
		if err := g.Selection.Validate(); err != nil {
			return nil, fmt.Errorf("active Governance graph selection is invalid: %w", err)
		}
		if g.Selection.Workflow.GraphID != "management-assignment-lifecycle" || g.Selection.Workflow.Version < 4 {
			return nil, fmt.Errorf("delegate_task requires management-assignment-lifecycle Workflow v4 or later")
		}
		request, requestErr := managementRequestFromArgs(args)
		if requestErr != nil {
			return nil, requestErr
		}
		processContext := map[string]any{"management_delegation": request}
		process, err = g.Store.StartProcessWithAuthority(ctx,
			g.Selection.Workflow.GraphID, g.Selection.Workflow.Version,
			g.Selection.Organization.GraphID, g.Selection.Organization.Version,
			g.Selection.Policy.GraphID, g.Selection.Policy.Version, actor, processContext)
		if err != nil {
			return nil, fmt.Errorf("start delegated Governance process: %w", err)
		}
	} else {
		process, err = g.Store.GetProcess(ctx, args.ProcessID)
		if err != nil {
			return nil, err
		}
		if process.CreatedBy != actor {
			return nil, fmt.Errorf("delegate_task can resume only a process created by the current Owner participant")
		}
		if process.GraphID != "management-assignment-lifecycle" || process.GraphVersion < 4 {
			return nil, fmt.Errorf("process %s is not pinned to management-assignment-lifecycle v4 or later", process.ID)
		}
		if err := g.authorizeProcessRead(ctx, process, actor, "process.read"); err != nil {
			return nil, err
		}
	}

	request, err := managementRequestFromProcessOrArgs(process, args)
	if err != nil {
		return map[string]any{"process": process, "next_step": "repair_delegation_request", "partial": true, "error": err.Error(), "resume_operation": "delegate_task"}, nil
	}
	if process.Status != "running" && process.Status != "completed" {
		return map[string]any{"process": process, "next_step": "none", "message": "process is not running"}, nil
	}

	// Resume from the persisted node. Every operation is idempotent across a
	// lost response/retry: committed transitions are observed before repeating;
	// existing directive and assignment records are reused.
	if process.Status == "running" && process.CurrentNode == "order" {
		process, err = g.Store.AdvanceProcessWithAuthority(ctx, process.ID, actor, "workflow.advance", nil)
		if err != nil {
			return map[string]any{"process": process, "next_step": "advance_to_analysis", "partial": true, "error": fmt.Sprintf("advance delegation process to analysis: %v", err), "resume_operation": "delegate_task"}, nil
		}
	}
	if process.Status == "running" && process.CurrentNode == "analysis" {
		approved := true
		process, err = g.Store.DecideAnalysis(ctx, process.ID, actor, approved, request.Reason)
		if err != nil {
			return map[string]any{"process": process, "next_step": "decide_analysis", "partial": true, "error": fmt.Sprintf("record Owner analysis decision: %v", err), "resume_operation": "delegate_task"}, nil
		}
	}

	var directive governance.Directive
	var assignment governance.Assignment
	if process.CurrentNode == "directive" || process.CurrentNode == "assignment" || process.CurrentNode == "execution" || process.CurrentNode == "report" || process.CurrentNode == "evaluation" || process.CurrentNode == "finished" {
		directive, err = g.findDirectiveForProcess(ctx, process.ID)
		if err != nil {
			return map[string]any{"process": process, "next_step": "read_directive", "partial": true, "error": err.Error(), "resume_operation": "delegate_task"}, nil
		}
		if directive.ID != "" && (directive.Title != request.Title || directive.Body != request.DirectiveBody) {
			return map[string]any{"process": process, "directive": directive, "next_step": "owner_attention_required", "partial": true, "error": "existing directive does not match the persisted delegation request; refusing to mutate or duplicate it"}, nil
		}
		if directive.ID == "" && process.CurrentNode == "directive" {
			directive, err = g.Store.CreateDirective(ctx, process.ID, actor, request.Title, request.DirectiveBody)
			if err != nil {
				return map[string]any{"process": process, "next_step": "create_directive", "partial": true, "error": fmt.Sprintf("create delegation directive: %v", err), "resume_operation": "delegate_task"}, nil
			}
		}
		if directive.ID != "" {
			assignment, err = g.findAssignmentForDirective(ctx, directive.ID)
			if err != nil {
				return map[string]any{"process": process, "directive": directive, "next_step": "read_assignment", "partial": true, "error": err.Error(), "resume_operation": "delegate_task"}, nil
			}
			if assignment.ID == "" && process.CurrentNode == "directive" {
				assignment, err = g.Store.CreateAssignmentWithExecution(ctx, directive.ID, actor, request.AssignedTo, request.Title, request.Instructions, request.Execution)
				if err != nil {
					latest, _ := g.Store.GetProcess(ctx, process.ID)
					return map[string]any{"process": latest, "directive": directive, "next_step": "create_assignment", "partial": true, "error": fmt.Sprintf("create delegation assignment: %v", err), "resume_operation": "delegate_task"}, nil
				}
			} else if assignment.ID == "" && process.CurrentNode != "directive" {
				return map[string]any{"process": process, "directive": directive, "next_step": "inspect_process_state", "partial": true, "error": "process has advanced beyond directive but no assignment exists for its directive", "resume_operation": "delegate_task"}, nil
			} else if assignment.ID != "" {
				if assignment.AssignedTo != request.AssignedTo || assignment.Title != request.Title || assignment.Instructions != request.Instructions || assignment.Execution == nil || request.Execution == nil || assignment.Execution.Mode != request.Execution.Mode {
					return map[string]any{"process": process, "directive": directive, "assignment": assignment, "next_step": "owner_attention_required", "partial": true, "error": "existing assignment does not match the persisted delegation request; refusing to mutate or duplicate it"}, nil
				}
			}
		}
	}

	process, err = g.Store.GetProcess(ctx, process.ID)
	if err != nil {
		return nil, err
	}
	if assignment.ID != "" {
		assignment, err = g.Store.GetAssignment(ctx, assignment.ID)
		if err != nil {
			return nil, err
		}
	}
	next := "await_dispatch"
	switch {
	case process.Status == "completed" || process.CurrentNode == "finished":
		next = "completed"
	case assignment.ID == "":
		next = "inspect_process_state"
	case assignment.Status == "completed":
		next = "completed"
	case assignment.DispatchStatus == "failed" || assignment.DispatchStatus == "review_failed":
		next = "owner_attention_required"
	case assignment.DispatchStatus == "processing":
		next = "await_execution"
	case assignment.DispatchStatus == "awaiting_review" || assignment.Status == "result_submitted":
		next = "await_owner_review"
	case assignment.DispatchStatus == "waiting_resolution" || assignment.Status == "blocked" || assignment.Status == "clarification_requested":
		next = "await_resolution"
	}
	return map[string]any{
		"process": process, "directive": directive, "assignment": assignment,
		"next_step":                next,
		"dispatch_is_asynchronous": true,
		"resume_operation":         "delegate_task",
	}, nil
}

func managementRequestFromArgs(args governanceToolArgs) (managementDelegationRequest, error) {
	request := managementDelegationRequest{
		Title: strings.TrimSpace(args.Title), DirectiveBody: strings.TrimSpace(args.Body),
		AssignedTo: strings.TrimSpace(args.AssignedTo), Instructions: strings.TrimSpace(args.Instructions),
		Reason: strings.TrimSpace(args.Reason), Priority: strings.TrimSpace(args.Priority), Execution: args.Execution,
	}
	if request.Title == "" || request.DirectiveBody == "" || request.AssignedTo == "" || request.Instructions == "" || request.Reason == "" || request.Execution == nil {
		return managementDelegationRequest{}, fmt.Errorf("delegate_task requires title, body, assigned_to, instructions, reason and execution")
	}
	priority, err := normalizeManagementPriority(request.Priority)
	if err != nil {
		return managementDelegationRequest{}, err
	}
	request.Priority = priority
	if request.Execution.Mode == "user_dialogue" && (strings.TrimSpace(request.Execution.CourseID) != "" || strings.TrimSpace(request.Execution.CourseVersion) != "" || strings.TrimSpace(request.Execution.AssignmentItemID) != "") {
		return managementDelegationRequest{}, fmt.Errorf("user_dialogue execution must not specify course fields")
	}
	return request, nil
}

func normalizeManagementPriority(priority string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(priority)) {
	case "", "P2":
		return "P2", nil
	case "P1":
		return "P1", nil
	default:
		return "", fmt.Errorf("priority must be P1 or P2")
	}
}

func managementRequestFromProcessOrArgs(process governance.Process, args governanceToolArgs) (managementDelegationRequest, error) {
	if stored, ok := process.Context["management_delegation"]; ok {
		raw, err := json.Marshal(stored)
		if err != nil {
			return managementDelegationRequest{}, err
		}
		var request managementDelegationRequest
		if err = json.Unmarshal(raw, &request); err != nil {
			return managementDelegationRequest{}, fmt.Errorf("decode persisted management delegation request: %w", err)
		}
		if request.Title == "" || request.DirectiveBody == "" || request.AssignedTo == "" || request.Instructions == "" || request.Reason == "" || request.Execution == nil {
			return managementDelegationRequest{}, fmt.Errorf("persisted management delegation request is incomplete")
		}
		priority, priorityErr := normalizeManagementPriority(request.Priority)
		if priorityErr != nil {
			return managementDelegationRequest{}, fmt.Errorf("persisted management delegation request: %w", priorityErr)
		}
		request.Priority = priority
		return request, nil
	}
	return managementRequestFromArgs(args)
}

func (g *GovernanceRuntime) findDirectiveForProcess(ctx context.Context, processID string) (governance.Directive, error) {
	var directive governance.Directive
	err := g.Store.DB.QueryRowContext(ctx, `SELECT id::text,process_id::text,title,body,status,created_by,created_at
		FROM public.governance_directives WHERE process_id=$1::uuid AND status='issued'
		ORDER BY created_at,id LIMIT 1`, processID).Scan(&directive.ID, &directive.ProcessID, &directive.Title, &directive.Body, &directive.Status, &directive.CreatedBy, &directive.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return governance.Directive{}, nil
	}
	if err != nil {
		return governance.Directive{}, fmt.Errorf("find existing directive for process: %w", err)
	}
	return directive, nil
}

func (g *GovernanceRuntime) findAssignmentForDirective(ctx context.Context, directiveID string) (governance.Assignment, error) {
	var assignmentID string
	err := g.Store.DB.QueryRowContext(ctx, `SELECT id::text FROM public.governance_assignments
		WHERE directive_id=$1::uuid ORDER BY created_at,id LIMIT 1`, directiveID).Scan(&assignmentID)
	if errors.Is(err, sql.ErrNoRows) {
		return governance.Assignment{}, nil
	}
	if err != nil {
		return governance.Assignment{}, fmt.Errorf("find existing assignment for directive: %w", err)
	}
	return g.Store.GetAssignment(ctx, assignmentID)
}

// resolveGovernanceActor resolves the exact participant for the active role
// from the Organization Graph. Trusted internal execution paths may provide
// the participant ID explicitly after resolving it from a pinned process graph.
func (g *GovernanceRuntime) resolveGovernanceActor(ctx context.Context, role Role, processID string) (string, error) {
	if participantID, ok := ctx.Value(governanceParticipantContextKey{}).(string); ok && strings.TrimSpace(participantID) != "" {
		return strings.TrimSpace(participantID), nil
	}
	var orgRef governance.GraphReference
	resource := "interaction.*"
	if strings.TrimSpace(processID) != "" {
		process, err := g.Store.GetProcess(ctx, strings.TrimSpace(processID))
		if err != nil {
			return "", err
		}
		if process.OrganizationGraphID == "" || process.OrganizationVersion < 1 {
			return "", fmt.Errorf("process has no pinned Organization Graph")
		}
		orgRef = governance.GraphReference{GraphID: process.OrganizationGraphID, Version: process.OrganizationVersion}
		resource = "process." + process.ID
	} else {
		if err := g.Selection.Validate(); err != nil {
			return "", fmt.Errorf("active Governance graph selection is invalid: %w", err)
		}
		orgRef = g.Selection.Organization
	}
	doc, status, err := g.Store.Get(ctx, governance.GraphOrganization, orgRef.GraphID, orgRef.Version)
	if err != nil {
		return "", err
	}
	if status != "published" {
		return "", fmt.Errorf("Organization Graph must be published")
	}
	var org governance.OrganizationGraph
	if err = json.Unmarshal(doc.Definition, &org); err != nil {
		return "", err
	}
	participants := make([]string, 0, 1)
	for _, participant := range org.Participants {
		if participant.Kind != "agent" || participant.Status != "active" {
			continue
		}
		principal, resolveErr := (governance.AuthorityEngine{}).ResolvePrincipal(org, participant.ID, resource)
		if resolveErr != nil {
			continue
		}
		for _, assignedRole := range principal.Roles {
			if assignedRole == string(role) {
				participants = append(participants, participant.ID)
				break
			}
		}
	}
	if len(participants) != 1 {
		return "", fmt.Errorf("AI role %q resolves to %d active Organization participants; exactly one is required", role, len(participants))
	}
	return participants[0], nil
}

// governanceParticipantForRole derives the Governance participant ID from the server-resolved AI role.
func governanceParticipantForRole(role Role) string {
	roleID := strings.TrimSpace(string(role))
	if roleID == "" {
		return ""
	}
	return strings.ReplaceAll(roleID, "_", "-")
}

func governanceCommandForArgs(args governanceToolArgs) (string, error) {
	switch args.Operation {
	case "start_process", "delegate_task":
		return "workflow.start", nil
	case "decide_analysis":
		return "analysis.decide", nil
	case "create_directive":
		return "directive.issue", nil
	case "create_assignment":
		return "assignment.create", nil
	case "start_assignment":
		return "assignment.start", nil
	case "retry_execution":
		return "assignment.retry_execution", nil
	case "retry_review":
		return "assignment.retry_review", nil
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
	case "complete_user_dialogue":
		return "assignment.submit_result", nil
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
	case "send_request", "close_request":
		return "governance.request.send", nil
	case "decline_request":
		return "governance.report.submit", nil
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
	// Process reads are a baseline read-only capability for enabled AI roles.
	// The actual process-level authorization below additionally requires an
	// active assignment to this exact participant and an explicit Policy allow.
	// This keeps arbitrary catalog roles usable without role-name switches.
	if command == "process.read" || command == "process.events.read" {
		return nil
	}
	return fmt.Errorf("Governance denied: role %q does not allow command %q", role, command)
}

// authorizeProcessRead enforces the process-pinned Policy Registry decision.
// The former process-read gate is retained only as a parity observation; it
// cannot grant access when the Registry denies or cannot decide.
func (g *GovernanceRuntime) authorizeProcessRead(ctx context.Context, p governance.Process, actor, command string) error {
	if g == nil {
		return fmt.Errorf("Governance runtime is unavailable")
	}
	if g.Store == nil || g.Store.DB == nil {
		return fmt.Errorf("Governance process store is unavailable")
	}
	if g.ProcessReadAuthorization == nil {
		authorizer, err := newGovernanceProcessReadAuthorizer(g.Store.DB)
		if err != nil {
			return fmt.Errorf("initialize Governance process AuthorizationService: %w", err)
		}
		g.ProcessReadAuthorization = authorizer
		g.Store.SetRegistryAuthorizer(authorizer)
	}
	request := governance.GovernanceRegistryAuthorizationRequest{
		RequestID: fmt.Sprintf("governance-enforced:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1)),
		ActorID:   actor, Process: p, Operation: command, Resource: "workflow." + p.GraphID,
		LegacyOutcome: governance.GovernanceAuthorizationIndeterminate,
		LegacyGate:    "process_read_legacy_parity_only",
	}
	registryDecision, registryErr := g.ProcessReadAuthorization.AuthorizeGovernanceOperation(ctx, request)
	legacyOutcome, legacyErr := g.authorizeProcessReadLegacy(ctx, p, actor, command)
	legacyReason := ""
	if legacyErr != nil {
		legacyReason = legacyErr.Error()
	}
	request.LegacyOutcome = legacyOutcome
	request.LegacyReason = legacyReason
	if err := g.Store.ObserveRegistryDecision(ctx, request, registryDecision, registryErr); err != nil {
		return fmt.Errorf("persist Governance Registry enforcement audit: %w", err)
	}
	return governanceRegistryEnforcementError(registryDecision, registryErr)
}

// authorizeProcessReadLegacy is retained only to produce comparison telemetry
// during the staged migration. Its result never grants access to process data.
func (g *GovernanceRuntime) authorizeProcessReadLegacy(ctx context.Context, p governance.Process, actor, command string) (string, error) {
	if p.OrganizationGraphID == "" || p.PolicyGraphID == "" || p.OrganizationVersion < 1 || p.PolicyVersion < 1 {
		return governance.GovernanceAuthorizationIndeterminate, fmt.Errorf("process has no pinned authority graphs")
	}

	// Process reads are limited to the active assignee, the assignment
	// initiator, or the Owner reviewer when local-user initiated the assignment.
	// The pinned Policy Graph is evaluated for every authorized path.
	var assigned, initiated, localInitiated, processInitiator bool
	err := g.Store.DB.QueryRowContext(ctx, `
		SELECT
		  EXISTS (
		    SELECT 1 FROM public.governance_assignments
		    WHERE process_id=$1::uuid AND assigned_to=$2
		      AND status IN ('assigned','accepted')
		  ),
		  EXISTS (
		    SELECT 1 FROM public.governance_assignments
		    WHERE process_id=$1::uuid AND created_by=$2
		  ),
		  EXISTS (
		    SELECT 1 FROM public.governance_assignments
		    WHERE process_id=$1::uuid AND created_by='local-user'
		  ),
		  EXISTS (
		    SELECT 1 FROM public.governance_process_instances
		    WHERE id=$1::uuid AND created_by=$2
		  )`, p.ID, actor).Scan(&assigned, &initiated, &localInitiated, &processInitiator)
	if err != nil {
		return governance.GovernanceAuthorizationIndeterminate, fmt.Errorf("verify process assignment access: %w", err)
	}

	orgDoc, orgStatus, err := g.Store.Get(ctx, governance.GraphOrganization, p.OrganizationGraphID, p.OrganizationVersion)
	if err != nil {
		return governance.GovernanceAuthorizationIndeterminate, err
	}
	policyDoc, policyStatus, err := g.Store.Get(ctx, governance.GraphPolicy, p.PolicyGraphID, p.PolicyVersion)
	if err != nil {
		return governance.GovernanceAuthorizationIndeterminate, err
	}
	if orgStatus != "published" || policyStatus != "published" {
		return governance.GovernanceAuthorizationIndeterminate, fmt.Errorf("process authority graphs must be published")
	}

	var org governance.OrganizationGraph
	var policy governance.PolicyGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return governance.GovernanceAuthorizationIndeterminate, err
	}
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return governance.GovernanceAuthorizationIndeterminate, err
	}

	principal, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, actor, "workflow."+p.GraphID)
	if err != nil {
		return governance.GovernanceAuthorizationIndeterminate, err
	}

	if !assigned && !initiated && localInitiated {
		for _, roleID := range principal.Roles {
			if roleID == "owner" {
				initiated = true
				break
			}
		}
	}
	// The process creator is authorized before the first Assignment exists,
	// but only when the pinned Organization Graph resolves this actor as Owner.
	if !assigned && !initiated && processInitiator {
		for _, roleID := range principal.Roles {
			if roleID == "owner" {
				initiated = true
				break
			}
		}
	}
	if !assigned && !initiated {
		return governance.GovernanceAuthorizationNotAllowed, fmt.Errorf("process read denied: participant %q is neither an active assignee nor an authorized initiator/reviewer on process %q", actor, p.ID)
	}

	participantKind := ""
	for _, participant := range org.Participants {
		if participant.ID == actor {
			participantKind = participant.Kind
			break
		}
	}

	// The legacy eligibility checks above are server-side and authoritative for
	// this shadow-mode enforcement path. Expose their successful result under
	// the same namespaced fact required by the process-read rules. Never derive
	// this fact from caller-supplied tool arguments.
	attributes := map[string]any{
		"process_id": p.ID,
		"actor":      map[string]any{"kind": participantKind},
		"resource":   map[string]any{"process": map[string]any{"access": true}},
	}
	decision := (governance.PolicyEngine{}).Evaluate(policy, principal, command, "workflow."+p.GraphID, attributes)

	if !decision.Allowed {
		return governance.GovernanceAuthorizationNotAllowed, fmt.Errorf("process read denied: %s", decision.Reason)
	}

	return governance.GovernanceAuthorizationAllowed, nil
}
