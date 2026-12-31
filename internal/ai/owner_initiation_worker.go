package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/sisflow/learning-module/notifications"
)

const (
	defaultOwnerInitiationInterval = 6 * time.Hour
	defaultOwnerInitiationCooldown = 24 * time.Hour
)

type OwnerInitiationDecision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Topic    string `json:"topic,omitempty"`
}

// OwnerInitiationWorker lets the Owner role independently decide whether a
// new conversation is warranted. It reuses the normal AI service, context,
// conversation, memory and notification stores.
type OwnerInitiationWorker struct {
	DB            *sql.DB
	Service       *Service
	Context       *ContextBuilder
	Conversations *ConversationStore
	Memories      *MemoryStore
	Notifications notifications.Service
	Prompts       *PromptStore
	Interval      time.Duration
	Cooldown      time.Duration
}

func NewOwnerInitiationWorker(db *sql.DB, service *Service, contextBuilder *ContextBuilder, conversations *ConversationStore, memories *MemoryStore, notificationService notifications.Service, prompts *PromptStore) *OwnerInitiationWorker {
	return &OwnerInitiationWorker{
		DB: db, Service: service, Context: contextBuilder, Conversations: conversations,
		Memories: memories, Notifications: notificationService, Prompts: prompts,
		Interval: defaultOwnerInitiationInterval, Cooldown: defaultOwnerInitiationCooldown,
	}
}

// Run is intentionally inert. Autonomous initiation is event-driven and must
// be invoked explicitly after a significant, deduplicated event; server startup
// and elapsed wall-clock time are not valid reasons to contact an LLM.
func (w *OwnerInitiationWorker) Run(ctx context.Context) error {
	if w == nil {
		return errors.New("owner initiation worker is nil")
	}
	<-ctx.Done()
	return ctx.Err()
}

func (w *OwnerInitiationWorker) RunOnce(ctx context.Context) (bool, error) {
	return w.RunRoleOnce(ctx, RoleOwner)
}

// RunRoleOnce evaluates a single role's initiative. Callers must invoke it only
// after an event/rule has identified a concrete reason to consider outreach.
func (w *OwnerInitiationWorker) RunRoleOnce(ctx context.Context, role Role) (bool, error) {
	return w.RunRoleOnceWithContext(ctx, role, "")
}

// RunRoleOnceWithContext evaluates a role using a concrete event supplied by a trigger rule.
func (w *OwnerInitiationWorker) RunRoleOnceWithContext(ctx context.Context, role Role, triggerContext string) (bool, error) {
	if w == nil || w.DB == nil || w.Service == nil || !w.Service.Enabled() || w.Conversations == nil {
		return false, errors.New("AI role initiation dependencies are not configured")
	}
	var roleContext RoleContext
	var err error
	if w.DB != nil {
		roleContext, err = NewPostgresRoleCatalog(w.DB).ResolveRole(ctx, string(role), string(RoleCurator))
		if err != nil {
			return false, err
		}
	} else {
		roleContext = NewRoleEngine().Resolve(string(role), string(RoleCurator))
	}
	role = roleContext.ID
	prompts := w.Prompts
	if prompts == nil {
		prompts = NewPromptStore("")
	}
	var rolePrompt string
	if strings.TrimSpace(roleContext.Description) != "" {
		rolePrompt, err = prompts.RoleContext(roleContext)
	} else {
		rolePrompt, err = prompts.Role(role)
	}
	if err != nil {
		return false, err
	}
	decisionPrompt := "Ты действуешь в роли " + roleContext.Title + " системы SisFlow.\n" + rolePrompt + `
Самостоятельно оцени, есть ли сейчас конкретное основание начать разговор с пользователем.
Учитывай только основания, относящиеся к твоей роли. Не инициируй разговор из-за самого факта запуска сервера или прошедшего времени.
Верни только JSON: {"decision":"no_action"} либо {"decision":"initiate","reason":"...","topic":"..."}.
Не выдумывай факты и не трактуй отсутствие данных как проблему.`
	openingPrompt := "Ты действуешь в роли " + roleContext.Title + " системы SisFlow.\n" + rolePrompt + `
Сформулируй естественное первое сообщение пользователю по указанным основанию и теме. Не упоминай внутренние процессы, модели или телеметрию.`

	orchestrator := NewOrchestrator(w.Service, &DataAccess{DB: w.DB})
	orchestrator.Memories = w.Memories
	orchestrator.ConnectorAssignments = NewPostgresConnectorResolver(w.DB)
	orchestrator.ConnectorHandlers = NewBuiltinConnectorHandlerRegistry()
	trigger := strings.TrimSpace(triggerContext)
	if trigger == "" {
		trigger = "Проверь, есть ли актуальное основание для инициативного контакта с пользователем. Если для оценки требуются сведения о пользователе, самостоятельно запроси их через общий инструмент search_user_context."
	}
	decisionMessages := []Message{
		{Role: "system", Content: decisionPrompt},
		{Role: "user", Content: "Событие/основание для проверки инициативы:\n" + trigger},
	}
	dataScope := LegacySingleUserDataScope()
	decisionResult, err := orchestrator.ChatWithDecisionAndEmbeddingForRoleWithScope(
		ctx, dataScope, role, decisionMessages, Decision{}, nil, w.Service.EmbeddingModel(), "", 0,
	)
	if err != nil {
		return false, fmt.Errorf("ask AI role for initiation decision: %w", err)
	}
	decision, err := parseOwnerInitiationDecision(decisionResult.Answer)
	if err != nil {
		return false, fmt.Errorf("parse Owner initiation decision from %s: %w", decisionResult.Model, err)
	}
	if decision.Decision == "no_action" {
		log.Printf("[AI][info] event=ai.role_initiation.no_action role=%q reason=%q tool_calls=%d sources=%q", role, decision.Reason, decisionResult.ToolCalls, decisionResult.SourcesUsed)
		return false, nil
	}

	openingMessages := []Message{
		{Role: "system", Content: openingPrompt},
		{Role: "user", Content: "Причина инициативы: " + decision.Reason + "\nТема: " + decision.Topic + "\nСобытие/основание: " + trigger},
	}
	openingResult, err := orchestrator.ChatWithDecisionAndEmbeddingForRoleWithScope(
		ctx, dataScope, role, openingMessages, Decision{}, nil, w.Service.EmbeddingModel(), "", 0,
	)
	if err != nil {
		return false, fmt.Errorf("generate AI role opening message: %w", err)
	}
	opening := strings.TrimSpace(openingResult.Answer)
	model := openingResult.Model
	if opening == "" {
		return false, errors.New("Owner generated an empty opening message")
	}

	// Claim the cooldown atomically after the model has made a positive
	// decision and generated the opening message.
	cooldown := w.Cooldown
	if cooldown <= 0 {
		cooldown = defaultOwnerInitiationCooldown
	}
	result, err := w.DB.ExecContext(ctx, `
		INSERT INTO public.ai_role_initiation_state(user_id,role,last_initiated_at,last_reason)
		VALUES($1,$2,now(),$3)
		ON CONFLICT(user_id,role) DO UPDATE
		SET last_initiated_at=now(),last_reason=EXCLUDED.last_reason,updated_at=now()
		WHERE public.ai_role_initiation_state.last_initiated_at IS NULL OR public.ai_role_initiation_state.last_initiated_at <= now()-($4 * interval '1 second')`,
		dataScope.storageKey, string(role), decision.Reason, cooldown.Seconds())
	if err != nil {
		return false, fmt.Errorf("claim AI role initiation cooldown: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		log.Printf("[AI][info] event=ai.role_initiation.suppressed reason=cooldown")
		return false, nil
	}

	conversation, err := w.Conversations.Create(ctx, dataScope.storageKey, string(role))
	if err != nil {
		w.releaseCooldown(ctx, role)
		return false, fmt.Errorf("create AI role conversation: %w", err)
	}
	savedOpening, err := w.Conversations.Append(ctx, conversation.ID, "assistant", opening, map[string]any{
		"source": "ai_role_autonomous_initiation", "role": string(role),
		"reason": decision.Reason, "topic": decision.Topic, "model": model,
	})
	if err != nil {
		w.releaseCooldown(ctx, role)
		return false, fmt.Errorf("save AI role opening message: %w", err)
	}
	if vector, embeddingModel, embedErr := w.Service.Embed(ctx, opening); embedErr == nil {
		if indexErr := w.Conversations.IndexEmbedding(ctx, savedOpening.ID, vector, embeddingModel); indexErr != nil {
			log.Printf("[AI][warn] event=ai.role_initiation.opening_embedding_failed message_id=%d error=%q", savedOpening.ID, indexErr)
		}
	}
	if w.Notifications != nil {
		recipientKey, recipientErr := LegacySingleUserNotificationRecipient().Key()
		if recipientErr != nil {
			return false, recipientErr
		}
		if err := w.Notifications.Send(ctx, notifications.Message{
			UserKey: recipientKey, Type: "info",
			SourceEventID: "ai-role-initiation:" + conversation.ID,
			Title:         roleContext.Title + " начал диалог", Body: opening,
			Channels: []notifications.Channel{notifications.ChannelInApp},
			Metadata: map[string]interface{}{
				"source": "ai_role_initiation", "conversation_id": conversation.ID,
				"role": string(role), "topic": decision.Topic,
			},
		}); err != nil {
			log.Printf("[AI][warn] event=ai.role_initiation.notification_failed conversation_id=%q error=%q", conversation.ID, err)
		}
	}
	log.Printf("[AI][info] event=ai.role_initiation.started role=%q conversation_id=%q topic=%q model=%q decision_tool_calls=%d decision_sources=%q opening_tool_calls=%d opening_sources=%q", role, conversation.ID, decision.Topic, model, decisionResult.ToolCalls, decisionResult.SourcesUsed, openingResult.ToolCalls, openingResult.SourcesUsed)
	return true, nil
}

func (w *OwnerInitiationWorker) releaseCooldown(ctx context.Context, role Role) {
	_, err := w.DB.ExecContext(ctx, `UPDATE public.ai_role_initiation_state SET last_initiated_at=NULL WHERE user_id=$1 AND role=$2`, LegacySingleUserDataScope().storageKey, string(role))
	if err != nil {
		log.Printf("[AI][warn] event=ai.role_initiation.cooldown_release_failed error=%q", err)
	}
}

func parseOwnerInitiationDecision(raw string) (OwnerInitiationDecision, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)
	start, end := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if start < 0 || end < start {
		return OwnerInitiationDecision{}, errors.New("response does not contain a JSON object")
	}
	var decision OwnerInitiationDecision
	if err := json.Unmarshal([]byte(raw[start:end+1]), &decision); err != nil {
		return OwnerInitiationDecision{}, err
	}
	decision.Decision = strings.ToLower(strings.TrimSpace(decision.Decision))
	decision.Reason = strings.TrimSpace(decision.Reason)
	decision.Topic = strings.TrimSpace(decision.Topic)
	switch decision.Decision {
	case "no_action":
		return decision, nil
	case "initiate":
		if decision.Reason == "" || decision.Topic == "" {
			return OwnerInitiationDecision{}, errors.New("initiate decision requires reason and topic")
		}
		return decision, nil
	default:
		return OwnerInitiationDecision{}, fmt.Errorf("unsupported decision %q", decision.Decision)
	}
}
