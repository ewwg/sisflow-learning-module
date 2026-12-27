package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/ai"
)

const (
	aiSingleUserID          = "local-user"
	maxAIRequestBytes       = 64 << 10
	maxAIRequestMessages    = 24
	maxAIHistoryWindow      = 12
	maxAIHistoryChars       = 16000
	maxAIMemoryContextChars = 6000
	maxAIMessageChars       = 8000
	maxAIContextChars       = 32000
	maxAIEmbeddingBatchSize = 20
	aiPromptTraceMarker     = "SISFLOW_TRAINER_PROMPT_OK_20261214"
)

type AIChatHandler struct {
	Service                 *ai.Service
	DB                      *sql.DB
	ContextBuilder          *ai.ContextBuilder
	Conversations           *ai.ConversationStore
	Memories                *ai.MemoryStore
	DataAccess              ai.DataReader
	Interventions           *ai.InterventionManager
	Prompts                 *ai.PromptStore
	RoleResolver            ai.RoleResolver
	ConnectorResolver       ai.ConnectorAssignmentResolver
	ConnectorHandlers       *ai.ConnectorHandlerRegistry
	Governance              *ai.GovernanceRuntime
	UserOperationAuthorizer ai.UserOperationAuthorizer
}

type aiChatRequest struct {
	Messages       []ai.Message `json:"messages"`
	ConversationID string       `json:"conversation_id,omitempty"`
	Role           string       `json:"role,omitempty"`
	Intent         string       `json:"intent,omitempty"`
}

func (h *AIChatHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/v1/ai/status" {
		h.status(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/chat" {
		h.chat(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/access-check" {
		h.accessCheck(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/conversations" {
		h.conversations(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/memories" {
		h.memories(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/conversation-embeddings/reindex" {
		h.reindexConversationEmbeddings(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/exercise-evidence" {
		h.exerciseEvidence(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/data-sources" {
		h.dataSources(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/data" {
		h.readData(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ai/interventions" {
		h.interventions(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/ai/interventions/") {
		h.interventionResource(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/ai/conversations/") {
		if strings.HasSuffix(strings.TrimRight(r.URL.Path, "/"), "/permissions") {
			h.conversationPermissions(w, r)
			return
		}
		h.conversation(w, r)
		return
	}
	http.NotFound(w, r)
}

func (h *AIChatHandler) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h == nil || h.Service == nil {
		writeAIJSON(w, http.StatusOK, map[string]any{"enabled": false, "provider": "openai-compatible", "model": ""})
		return
	}
	writeAIJSON(w, http.StatusOK, h.Service.PublicStatus())
}

func (h *AIChatHandler) chat(w http.ResponseWriter, r *http.Request) {
	const promptTraceMarker = "SISFLOW_TRAINER_PROMPT_OK_20261214"

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h == nil || h.Service == nil || !h.Service.Enabled() {
		writeAIError(w, http.StatusServiceUnavailable, "Внешний ИИ отключён или не настроен. Проверьте секцию ai/llm в config.json и API-ключ в окружении.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAIRequestBytes)
	defer r.Body.Close()

	var input aiChatRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&input); err != nil {
		writeAIError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeAIError(w, http.StatusBadRequest, "request must contain a single JSON object")
		return
	}
	if err := validateAIConversation(input.Messages); err != nil {
		writeAIError(w, http.StatusBadRequest, err.Error())
		return
	}
	if input.Intent != "" && input.Intent != "conversation.end.request" && input.Intent != "conversation.question.ask" && input.Intent != "conversation.disagreement.express" && input.Intent != "conversation.difficulty.report" {
		writeAIError(w, http.StatusBadRequest, "unsupported conversation intent")
		return
	}
	if input.Intent == "conversation.end.request" && strings.TrimSpace(input.ConversationID) == "" {
		writeAIError(w, http.StatusBadRequest, "conversation_id is required for an end request")
		return
	}
	if input.Messages[len(input.Messages)-1].Role != "user" {
		writeAIError(w, http.StatusBadRequest, "Последнее сообщение должно быть от пользователя.")
		return
	}

	ctx := r.Context()
	cancel := func() {}
	if timeout := h.Service.RequestTimeout(); timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	const userID = aiSingleUserID

	conversationID := strings.TrimSpace(input.ConversationID)
	activeRole := "curator"
	var dialogueBinding *governanceDialogueBinding
	latestMessageID := int64(0)

	var queryEmbedding []float64
	var currentHistoryFloorID int64
	var messages []ai.Message

	if h.Conversations != nil {
		var conversation ai.Conversation
		var storeErr error
		operationID := conversationOperationForIntent(input.Intent)
		isNewConversation := conversationID == ""

		if isNewConversation {
			resolvedRole := "curator"
			if h.RoleResolver != nil {
				roleContext, roleErr := h.RoleResolver.ResolveRole(ctx, input.Role, "curator")
				if roleErr != nil {
					writeAIError(w, http.StatusBadRequest, "Выбранная AI-роль недоступна.")
					return
				}
				resolvedRole = string(roleContext.ID)
			} else if strings.TrimSpace(input.Role) != "" {
				resolvedRole = strings.ToLower(strings.TrimSpace(input.Role))
			}

			// Admission and every operation that will be performed on the new
			// conversation are checked against the role and a synthetic wildcard
			// conversation target before INSERT. Thus a denial creates no row.
			for _, target := range []struct{ resourceType, resourceID string }{
				{"ai_role", resolvedRole},
			} {
				allowed, authErr := h.authorizeUserOperation(ctx, "conversation.access.request", target.resourceType, target.resourceID)
				if authErr != nil {
					log.Printf("[Authorization][error] event=user_operation_preflight_unavailable operation=conversation.access.request error=%q", authErr)
					writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к выбранной AI-роли.")
					return
				}
				if !allowed {
					writeAIError(w, http.StatusForbidden, "Доступ к выбранной AI-роли ограничен действующим ограничением.")
					return
				}
			}
			for _, target := range []struct{ resourceType, resourceID string }{
				{"ai_role", resolvedRole}, {"conversation", "*"},
			} {
				for _, op := range []string{"conversation.create", operationID} {
					allowed, authErr := h.authorizeUserOperation(ctx, op, target.resourceType, target.resourceID)
					if authErr != nil {
						log.Printf("[Authorization][error] event=user_operation_preflight_unavailable operation=%s error=%q", op, authErr)
						writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к операции беседы.")
						return
					}
					if !allowed {
						writeAIError(w, http.StatusForbidden, "Операция запрещена действующим ограничением доступа.")
						return
					}
				}
			}
			legacyAllowed, permissionErr := checkConversationOperationPermission(r, h.DB, operationID)
			if permissionErr != nil {
				log.Printf("[Policy][error] event=conversation.operation_permission_unavailable operation=%s error=%q", operationID, permissionErr)
				writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить разрешение на операцию беседы.")
				return
			}
			if !legacyAllowed {
				writeAIError(w, http.StatusForbidden, "Эта операция в беседе запрещена администратором.")
				return
			}
			conversation, storeErr = h.Conversations.Create(ctx, userID, resolvedRole)
			conversationID = conversation.ID
		} else {
			conversation, storeErr = h.Conversations.Get(ctx, userID, conversationID)
			if storeErr == nil {
				allowed, authErr := h.authorizeConversationOperation(ctx, "conversation.read", conversation)
				if authErr != nil {
					log.Printf("[Authorization][error] event=conversation_read_authorization_unavailable conversation_id=%s error=%q", conversationID, authErr)
					writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к беседе.")
					return
				}
				if !allowed {
					writeAIError(w, http.StatusForbidden, "Доступ к этой беседе ограничен действующим ограничением.")
					return
				}
			}
			if storeErr == nil && conversation.Status != "active" {
				writeAIError(w, http.StatusConflict, "Эта беседа уже завершена. Для нового контакта откройте новую беседу.")
				return
			}
			if storeErr == nil {
				dialogueBinding, storeErr = h.resolveGovernanceDialogueBinding(ctx, conversation)
			}
			if storeErr == nil && dialogueBinding != nil {
				if requested := strings.TrimSpace(input.Role); requested != "" && requested != conversation.Role {
					writeAIError(w, http.StatusConflict, "Роль этой беседы закреплена Governance-поручением и не может быть изменена.")
					return
				}
			}
			roleChangeRequested := strings.TrimSpace(input.Role) != "" && strings.TrimSpace(input.Role) != conversation.Role
			if storeErr == nil && dialogueBinding == nil && roleChangeRequested {
				if h.RoleResolver == nil {
					writeAIError(w, http.StatusServiceUnavailable, "Каталог AI-ролей не подключён.")
					return
				}
				roleContext, roleErr := h.RoleResolver.ResolveRole(ctx, input.Role, "curator")
				if roleErr != nil {
					writeAIError(w, http.StatusBadRequest, "Выбранная AI-роль недоступна.")
					return
				}
				for _, operation := range []string{"conversation.access.request", operationID} {
					allowed, authErr := h.authorizeConversationOperationForRole(ctx, operation, conversation, string(roleContext.ID))
					if authErr != nil {
						writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к выбранной AI-роли и беседе.")
						return
					}
					if !allowed {
						writeAIError(w, http.StatusForbidden, "Операция над выбранной AI-ролью или этой беседой запрещена действующим ограничением доступа.")
						return
					}
				}
				legacyAllowed, permissionErr := checkConversationOperationPermission(r, h.DB, operationID)
				if permissionErr != nil {
					writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить разрешение на операцию беседы.")
					return
				}
				if !legacyAllowed {
					writeAIError(w, http.StatusForbidden, "Эта операция в беседе запрещена администратором.")
					return
				}
				conversation.Role, storeErr = h.Conversations.SetRole(ctx, userID, conversationID, string(roleContext.ID))
			} else if storeErr == nil {
				allowed, authErr := h.authorizeConversationOperation(ctx, operationID, conversation)
				if authErr != nil {
					writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к операции беседы.")
					return
				}
				if !allowed {
					writeAIError(w, http.StatusForbidden, "Операция запрещена действующим ограничением доступа.")
					return
				}
				legacyAllowed, permissionErr := checkConversationOperationPermission(r, h.DB, operationID)
				if permissionErr != nil {
					writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить разрешение на операцию беседы.")
					return
				}
				if !legacyAllowed {
					writeAIError(w, http.StatusForbidden, "Эта операция в беседе запрещена администратором.")
					return
				}
			}
		}

		if storeErr != nil {
			log.Printf("[AI][error] event=ai.conversation.resolve_failed error=%q", storeErr)
			if errors.Is(storeErr, errGovernanceDialogueInactive) {
				writeAIError(w, http.StatusConflict, "Это Governance-поручение больше не активно. Обновите страницу и проверьте его состояние.")
				return
			}
			writeAIError(w, http.StatusInternalServerError, "Не удалось открыть диалог.")
			return
		}

		activeRole = conversation.Role

		latest := input.Messages[len(input.Messages)-1]
		stored, appendErr := h.Conversations.Append(
			ctx,
			conversationID,
			"user",
			latest.Content,
			map[string]any{"role": conversation.Role},
		)
		if appendErr != nil {
			log.Printf("[AI][error] event=ai.conversation.message_save_failed error=%q", appendErr)
			writeAIError(w, http.StatusInternalServerError, "Не удалось сохранить сообщение.")
			return
		}

		latestMessageID = stored.ID
		if input.Intent == "conversation.end.request" {
			if err := h.Conversations.RecordUserDialogueEndRequest(ctx, conversationID, stored.ID, "Пользователь явно запросил завершение беседы через действие интерфейса."); err != nil {
				log.Printf("[AI][error] event=ai.conversation.end_request_record_failed conversation_id=%s message_id=%d error=%q", conversationID, stored.ID, err)
				writeAIError(w, http.StatusInternalServerError, "Не удалось зарегистрировать запрос на завершение беседы.")
				return
			}
		}

		if vector, model, embedErr := h.Service.Embed(ctx, latest.Content); embedErr == nil {
			queryEmbedding = vector
			if indexErr := h.Conversations.IndexEmbedding(ctx, stored.ID, vector, model); indexErr != nil {
				log.Printf("[AI][warn] event=ai.conversation.message_embedding_failed message_id=%d error=%q", stored.ID, indexErr)
			}
		} else {
			log.Printf("[AI][debug] event=ai.conversation.message_embedding_unavailable error=%q", embedErr)
		}

		messages, storeErr = h.Conversations.History(ctx, conversationID, maxAIHistoryWindow)
		if storeErr != nil {
			log.Printf("[AI][error] event=ai.conversation.history_failed error=%q", storeErr)
			writeAIError(w, http.StatusInternalServerError, "Не удалось загрузить историю диалога.")
			return
		}
	} else {
		if conversationID != "" {
			writeAIError(w, http.StatusNotFound, "Хранилище бесед недоступно.")
			return
		}
		resolvedRole := "curator"
		if h.RoleResolver != nil {
			role, roleErr := h.RoleResolver.ResolveRole(ctx, input.Role, "curator")
			if roleErr != nil {
				writeAIError(w, http.StatusBadRequest, "Выбранная AI-роль недоступна.")
				return
			}
			resolvedRole = string(role.ID)
		} else if strings.TrimSpace(input.Role) != "" {
			resolvedRole = strings.ToLower(strings.TrimSpace(input.Role))
		}
		for _, target := range []struct{ operation, resourceType, resourceID string }{
			{"conversation.access.request", "ai_role", resolvedRole},
			{"conversation.create", "ai_role", resolvedRole},
			{"conversation.create", "conversation", "*"},
			{conversationOperationForIntent(input.Intent), "ai_role", resolvedRole},
			{conversationOperationForIntent(input.Intent), "conversation", "*"},
		} {
			allowed, authErr := h.authorizeUserOperation(ctx, target.operation, target.resourceType, target.resourceID)
			if authErr != nil {
				writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к операции беседы.")
				return
			}
			if !allowed {
				writeAIError(w, http.StatusForbidden, "Операция запрещена действующим ограничением доступа.")
				return
			}
		}
		if h.DB != nil {
			legacyAllowed, permissionErr := checkConversationOperationPermission(r, h.DB, conversationOperationForIntent(input.Intent))
			if permissionErr != nil {
				writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить административное разрешение на операцию беседы.")
				return
			}
			if !legacyAllowed {
				writeAIError(w, http.StatusForbidden, "Эта операция в беседе запрещена администратором.")
				return
			}
		}
		activeRole = resolvedRole
		messages = input.Messages
	}

	messages = trimAIHistory(messages, maxAIHistoryWindow, maxAIHistoryChars)
	if len(messages) > 0 {
		currentHistoryFloorID = messages[0].ID
	}

	var roleContext ai.RoleContext

	if h.RoleResolver != nil {
		resolved, resolveErr := h.RoleResolver.ResolveRole(ctx, activeRole, activeRole)
		if resolveErr != nil {
			status := http.StatusInternalServerError
			if errors.Is(resolveErr, ai.ErrAIRoleNotFound) {
				status = http.StatusBadRequest
			}
			writeAIError(w, status, resolveErr.Error())
			return
		}

		roleContext = resolved
		activeRole = string(resolved.ID)
	} else {
		roleContext = ai.NewRoleEngine().Resolve(activeRole, activeRole)
		activeRole = string(roleContext.ID)
	}

	latestUserMessage := input.Messages[len(input.Messages)-1].Content
	decision := ai.NewDecisionEngine().Decide(
		ai.DecisionInput{
			Role:    roleContext,
			Message: latestUserMessage,
		},
	)

	prompts := h.Prompts
	if prompts == nil {
		prompts = ai.NewPromptStore("")
	}

	var roleInstruction string
	var promptErr error

	if h.RoleResolver != nil {
		roleInstruction, promptErr = prompts.ChatRoleContext(roleContext)
	} else {
		roleInstruction, promptErr = prompts.ChatRole(roleContext.ID)
	}

	if promptErr != nil {
		log.Printf(
			"[AI][error] event=ai.prompt.load_failed role=%q error=%q",
			roleContext.ID,
			promptErr,
		)
		writeAIError(w, http.StatusInternalServerError, "Не удалось загрузить системную инструкцию AI-роли.")
		return
	}

	// Диагностика сборки пользовательского промпта роли.
	// Содержимое инструкций в лог не записывается.
	log.Printf(
		"[AI][debug] event=ai.prompt.trace stage=role_prompt role=%q chat_instruction_chars=%d description_chars=%d role_prompt_chars=%d marker_present=%t",
		roleContext.ID,
		len([]rune(roleContext.ChatInstructions)),
		len([]rune(roleContext.Description)),
		len([]rune(roleInstruction)),
		strings.Contains(roleInstruction, promptTraceMarker),
	)

	messages = append([]ai.Message{
		{Role: "system", Content: roleInstruction},
		{Role: "system", Content: decision.SystemInstruction()},
	}, messages...)

	if h.Memories != nil {
		if kind, memoryText, ok := explicitMemoryRequest(latestUserMessage); ok {
			var memoryVector []float64
			var embeddingModel string

			if vector, model, embedErr := h.Service.Embed(ctx, memoryText); embedErr == nil {
				memoryVector, embeddingModel = vector, model
			} else {
				log.Printf("[AI][warn] event=ai.memory.embedding_unavailable error=%q", embedErr)
			}

			saved, saveErr := h.Memories.Save(
				ctx,
				userID,
				kind,
				memoryText,
				conversationID,
				latestMessageID,
				4,
				memoryVector,
				embeddingModel,
			)
			if saveErr != nil {
				log.Printf("[AI][warn] event=ai.memory.save_failed error=%q", saveErr)
			} else {
				log.Printf("[AI][info] event=ai.memory.saved memory_id=%q type=%q", saved.ID, saved.Type)
			}
		}
	}

	// Retrieval is model-directed through the shared read-only tool.
	// Do not prefetch memories or inject a broad ContextBuilder snapshot
	// based on phrase heuristics; every role receives the same search_user_context API.

	orchestration := ai.NewOrchestrator(h.Service, h.DataAccess)
	orchestration.Memories = h.Memories
	orchestration.MemoryAuthorizer = ai.NewAIMemoryAuthorizer(h.DB)
	orchestration.Governance = h.Governance
	orchestration.ConnectorAssignments = h.ConnectorResolver
	orchestration.ConnectorHandlers = h.ConnectorHandlers

	if latestMessageID > 0 {
		ctx = ai.WithGovernanceExecutionMessage(ctx, latestMessageID)
	}
	if conversationID != "" {
		ctx = ai.WithGovernanceExecutionConversation(ctx, conversationID)
		messages = append([]ai.Message{{Role: "system", Content: "Правила жизненного цикла контакта: распознавай явную просьбу резидента завершить именно текущую беседу, например: «я хочу закончить», «давай закончим беседу», «я хочу прекратить разговор», «на сегодня всё, завершаем». Не считай просьбой завершить контакт фразы об усталости, раздражении, желании закончить упражнение или сменить тему, если резидент не просит закончить саму беседу. Если намерение завершить контакт выражено явно, обязательно выполни строго такую последовательность: (1) вызови governance_execute с operation=record_user_dialogue_end_request и reason — эта операция только фиксирует запрос и не закрывает беседу; (2) вызови governance_execute с operation=check_user_dialogue_end и дождись результата; (3) не определяй допустимость самостоятельно и не игнорируй результат проверки. Проверка выполняется сервером по опубликованной версии политики resident-conversation-end; решение содержит номер версии и запись аудита. Если результат indeterminate, не закрывай беседу. При вызове end_user_dialogue система повторно проверяет актуальные данные и активную версию политики. Если end_user_dialogue вернул ok=false, не утверждай, что контакт закрыт: следуй возвращённому decision и сообщи об изменившихся условиях. Если decision=allowed, сначала сообщи резиденту, что беседу можно завершить, назови следующий шаг (если он есть), затем вызови governance_execute с operation=end_user_dialogue, outcome=completed и reason. Если decision=not_allowed, вызови end_user_dialogue с outcome=not_allowed и reason, затем объясни резиденту основание и необходимые действия; беседа остаётся активной. Если decision=indeterminate или инструмент недоступен/вернул ошибку, не закрывай беседу; сообщи, что требуется дополнительное решение. outcome=interrupted используй только для фактического прерывания контакта, а не вместо обычного завершения по просьбе резидента. После принятия решения система сохранит финальное сообщение и отдельно зафиксирует завершение. Не закрывай беседу из-за молчания, тайм-аута, несогласия или неприятного тона. Не используй эти операции для оценки поведения, квалификации нарушений или назначения санкций. Завершение беседы не означает выполнения или закрытия связанного Governance-поручения."}}, messages...)
		messages = append(messages, ai.Message{Role: "system", Content: "Отдельно учитывай право представителя завершить приём по §6.7 Chat Interaction Policy: если цель контакта достигнута, дальнейшее обсуждение не требуется или контакт нужно перенаправить, ты вправе принять самостоятельное решение о штатном завершении. Для этого вызови governance_execute operation=end_user_dialogue outcome=completed с фактическим основанием. Это отдельное решение представителя, а не следствие отправки отчёта или окончания хода разговора; сервер повторно проверит действующую политику. Если инструмент вернул ok=false, decision=not_allowed или indeterminate, не утверждай, что беседа закрыта; оставь её активной и объясни дальнейший порядок. Не завершай контакт автоматически из-за молчания, тайм-аута или эмоционального тона."})
	}

	if dialogueBinding != nil {
		ctx = ai.WithGovernanceParticipant(ctx, dialogueBinding.ParticipantID)
		ctx = ai.WithGovernanceExecutionAssignment(ctx, dialogueBinding.AssignmentID)
		ctx = ai.WithGovernanceExecutionProcess(ctx, dialogueBinding.ProcessID)
		ctx = ai.WithGovernanceExecutionID(ctx, dialogueBinding.ExecutionID)
		messages = append([]ai.Message{{Role: "system", Content: "Ты ведёшь многотуровую беседу с резидентом по активному Governance-поручению. Продолжай диалог по существу. Не объявляй поручение завершённым по фразе или предположению. Если резидент явно просит закончить именно беседу (например, «я хочу закончить», «давай закончим разговор»), сначала вызови governance_execute с operation=record_user_dialogue_end_request и reason, затем обязательно вызови governance_execute с operation=check_user_dialogue_end. Не определяй допустимость самостоятельно: следуй результату проверки. При decision=allowed сообщи резиденту о завершении и следующем шаге, затем вызови end_user_dialogue с outcome=completed и reason. При decision=not_allowed вызови end_user_dialogue с outcome=not_allowed, затем объясни основание; беседа остаётся активной. При indeterminate или ошибке не закрывай беседу и сообщи, что требуется дополнительное решение. end_user_dialogue повторяет проверку; при ok=false не объявляй беседу закрытой и следуй новому decision. Проверка выполняется сервером по опубликованной версии политики resident-conversation-end; если результат indeterminate, не закрывай беседу. Не считай фразы об усталости или желании закончить упражнение просьбой закрыть беседу. outcome=interrupted используй только для фактического прерывания контакта. Не используй end_user_dialogue для оценки поведения или назначения санкций. Только когда все пункты Governance-поручения действительно выполнены, сформируй объективный структурированный отчёт и вызови governance_execute с operation=complete_user_dialogue и полем result. Передача отчёта Owner и закрытие беседы — разные факты; завершение беседы само по себе не закрывает поручение. Не вызывай assignment_action для этого поручения. После успешной отправки сообщи пользователю, что результат передан Owner на проверку."}}, messages...)
		messages = append(messages, ai.Message{Role: "system", Content: "Разделяй отправку отчёта и завершение контакта. governance_execute operation=complete_user_dialogue только передаёт результат Owner и не закрывает беседу. После успешной отправки отчёта, если цель контакта действительно достигнута и ты как представитель принимаешь отдельное решение завершить приём по §6.7 Chat Interaction Policy, вызови отдельную операцию governance_execute operation=end_user_dialogue outcome=completed с основанием. Эта операция повторно проверит действующую политику. Если вернулся ok=false с decision=not_allowed или indeterminate, не утверждай, что беседа закрыта; оставь её активной и объясни основание или необходимость дополнительного решения. Если контакт должен продолжаться, не вызывай end_user_dialogue. Передача отчёта Owner сама по себе не является решением о завершении контакта."})
	}

	chatResult, err := orchestration.ChatWithDecisionAndEmbeddingForRole(
		ctx,
		userID,
		roleContext.ID,
		messages,
		decision,
		queryEmbedding,
		h.Service.EmbeddingModel(),
		conversationID,
		currentHistoryFloorID,
	)

	answer, usedModel := chatResult.Answer, chatResult.Model

	if err != nil {
		if errors.Is(err, ai.ErrNotConfigured) {
			writeAIError(w, http.StatusServiceUnavailable, "Внешний ИИ не настроен.")
			return
		}

		writeAIChatError(
			w,
			http.StatusBadGateway,
			"Не удалось получить ответ от внешнего ИИ. Проверьте настройки провайдера и повторите попытку.",
			conversationID,
		)
		return
	}

	interventionItems := []ai.Intervention{}
	manager := h.Interventions

	if manager == nil {
		if dbReader, ok := h.DataAccess.(*ai.DataAccess); ok && dbReader != nil && dbReader.DB != nil {
			manager = ai.NewInterventionManager(dbReader.DB)
		}
	}

	if candidates := ai.NewInitiationEngine().Evaluate(roleContext, chatResult.BehaviorAnalysis); len(candidates) > 0 && manager != nil {
		for _, candidate := range candidates {
			item, proposeErr := manager.Propose(ctx, userID, conversationID, candidate)
			if proposeErr != nil {
				log.Printf(
					"[AI][warn] event=ai.intervention.proposal_failed trigger=%q error=%q",
					candidate.TriggerCode,
					proposeErr,
				)
				continue
			}
			interventionItems = append(interventionItems, item)
		}
	}

	conversationStatus := "active"
	if h.Conversations != nil {
		saved, saveErr := h.Conversations.Append(
			ctx, conversationID, "assistant", answer,
			map[string]any{
				"provider": h.Service.PublicStatus()["provider"], "model": usedModel,
				"active_role": roleContext.ID, "role_authority": roleContext.Authority,
				"decision": decision, "data_sources_requested": chatResult.SourcesRequested,
				"data_sources_queried": chatResult.SourcesQueried, "data_sources_used": chatResult.SourcesUsed,
				"data_source_warnings": chatResult.SourceWarnings, "data_records_read": chatResult.RecordsRead,
				"context_tool_calls": chatResult.ToolCalls, "context_tool_offered": chatResult.ContextToolOffered,
				"context_unavailable": chatResult.ContextUnavailable, "behavior_analysis": chatResult.BehaviorAnalysis,
				"interventions": interventionItems,
			},
		)
		if saveErr != nil {
			log.Printf("[AI][error] event=ai.conversation.assistant_save_failed error=%q", saveErr)
		} else {
			if vector, model, embedErr := h.Service.Embed(ctx, answer); embedErr == nil {
				if indexErr := h.Conversations.IndexEmbedding(ctx, saved.ID, vector, model); indexErr != nil {
					log.Printf("[AI][warn] event=ai.conversation.assistant_embedding_failed message_id=%d error=%q", saved.ID, indexErr)
				}
			} else {
				log.Printf("[AI][debug] event=ai.conversation.assistant_embedding_unavailable error=%q", embedErr)
			}
			if finalized, closeErr := h.Conversations.FinalizePendingUserDialogueEnd(ctx, conversationID); closeErr != nil {
				log.Printf("[AI][error] event=ai.conversation.finalize_failed conversation_id=%q error=%q", conversationID, closeErr)
			} else {
				conversationStatus = finalized
			}
		}
		if current, getErr := h.Conversations.Get(ctx, userID, conversationID); getErr == nil {
			conversationStatus = current.Status
		}
	}

	writeAIJSON(
		w,
		http.StatusOK,
		map[string]any{
			"message":                answer,
			"provider":               h.Service.PublicStatus()["provider"].(string),
			"model":                  usedModel,
			"conversation_id":        conversationID,
			"conversation_status":    conversationStatus,
			"active_role":            roleContext.ID,
			"role_title":             roleContext.Title,
			"role_authority":         roleContext.Authority,
			"decision":               decision,
			"data_sources_requested": chatResult.SourcesRequested,
			"data_sources_queried":   chatResult.SourcesQueried,
			"data_sources_used":      chatResult.SourcesUsed,
			"data_source_warnings":   chatResult.SourceWarnings,
			"data_records_read":      chatResult.RecordsRead,
			"context_tool_calls":     chatResult.ToolCalls,
			"context_tool_offered":   chatResult.ContextToolOffered,
			"context_unavailable":    chatResult.ContextUnavailable,
			"behavior_analysis":      chatResult.BehaviorAnalysis,
			"interventions":          interventionItems,
		},
	)
}

func (h *AIChatHandler) authorizeUserOperation(ctx context.Context, operation, resourceType, resourceID string) (bool, error) {
	if h == nil || h.UserOperationAuthorizer == nil {
		return false, errors.New("user operation AuthorizationService is unavailable")
	}
	decision, err := h.UserOperationAuthorizer.AuthorizeUserOperation(ctx, operation, resourceType, resourceID)
	if err != nil {
		return false, err
	}
	return decision.Outcome == "allowed", nil
}

func (h *AIChatHandler) authorizeConversationOperationDecision(ctx context.Context, operation string, conversation ai.Conversation) (ai.UserOperationAuthorizationDecision, error) {
	if h == nil || h.UserOperationAuthorizer == nil {
		return ai.UserOperationAuthorizationDecision{}, errors.New("user operation AuthorizationService is unavailable")
	}
	// Both the conversation-specific constraint and the AI-role constraint apply.
	// A denial or indeterminate result on either target blocks the operation.
	for _, target := range []struct{ resourceType, resourceID string }{
		{"ai_role", conversation.Role},
		{"conversation", conversation.ID},
	} {
		decision, err := h.UserOperationAuthorizer.AuthorizeUserOperation(ctx, operation, target.resourceType, target.resourceID)
		if err != nil || decision.Outcome != "allowed" {
			return decision, err
		}
	}
	return ai.UserOperationAuthorizationDecision{Outcome: "allowed"}, nil
}

func (h *AIChatHandler) authorizeConversationOperation(ctx context.Context, operation string, conversation ai.Conversation) (bool, error) {
	decision, err := h.authorizeConversationOperationDecision(ctx, operation, conversation)
	return decision.Outcome == "allowed", err
}

// authorizeConversationOperationForRole evaluates a role switch against both
// the target AI role and the already-existing conversation. A role-level allow
// must never bypass a conversation-specific deny or allow_only constraint.
func (h *AIChatHandler) authorizeConversationOperationForRole(ctx context.Context, operation string, conversation ai.Conversation, targetRole string) (bool, error) {
	if h == nil || h.UserOperationAuthorizer == nil {
		return false, errors.New("user operation AuthorizationService is unavailable")
	}
	for _, target := range []struct{ resourceType, resourceID string }{
		{"ai_role", targetRole},
		{"conversation", conversation.ID},
	} {
		decision, err := h.UserOperationAuthorizer.AuthorizeUserOperation(ctx, operation, target.resourceType, target.resourceID)
		if err != nil {
			return false, err
		}
		if decision.Outcome != "allowed" {
			return false, nil
		}
	}
	return true, nil
}

func (h *AIChatHandler) accessCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h == nil || h.RoleResolver == nil || h.UserOperationAuthorizer == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Сервис проверки доступа не подключён.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	defer r.Body.Close()
	var input struct {
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeAIError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	role, err := h.RoleResolver.ResolveRole(r.Context(), input.Role, "curator")
	if err != nil {
		writeAIError(w, http.StatusBadRequest, "Выбранная AI-роль недоступна.")
		return
	}
	preflightTargets := []struct{ operation, resourceType, resourceID string }{
		{"conversation.access.request", "ai_role", string(role.ID)},
		{"conversation.create", "ai_role", string(role.ID)},
		{"conversation.create", "conversation", "*"},
		{"conversation.message.send", "ai_role", string(role.ID)},
		{"conversation.message.send", "conversation", "*"},
	}
	for _, target := range preflightTargets {
		decision, authErr := h.UserOperationAuthorizer.AuthorizeUserOperation(r.Context(), target.operation, target.resourceType, target.resourceID)
		if authErr != nil {
			writeAIError(w, http.StatusServiceUnavailable, "Не удалось получить актуальное решение Policy Engine.")
			return
		}
		if decision.Outcome != "allowed" {
			writeAIJSON(w, http.StatusForbidden, map[string]any{
				"outcome": decision.Outcome, "rationale": decision.Rationale,
				"matched_rule_ids": decision.MatchedRuleIDs, "missing_context": decision.MissingContext,
			})
			return
		}
	}
	legacyAllowed, legacyErr := checkConversationOperationPermission(r, h.DB, "conversation.message.send")
	if legacyErr != nil {
		writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить административное разрешение на отправку сообщения.")
		return
	}
	if !legacyAllowed {
		writeAIJSON(w, http.StatusForbidden, map[string]any{
			"outcome": "not_allowed", "rationale": "Отправка сообщений запрещена административной настройкой.",
		})
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{
		"outcome": "allowed", "role": string(role.ID),
		"rationale": "Доступ к AI-роли подтверждён; сервер повторно проверит его при создании беседы.",
	})
}

func (h *AIChatHandler) conversations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h.Conversations == nil {
		writeAIJSON(w, http.StatusOK, map[string]any{"conversations": []any{}})
		return
	}
	items, err := h.Conversations.List(r.Context(), "local-user", 50)
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось получить список диалогов.")
		return
	}
	visible := make([]ai.Conversation, 0, len(items))
	for _, item := range items {
		allowed, authErr := h.authorizeConversationOperation(r.Context(), "conversation.list", item)
		if authErr != nil {
			log.Printf("[Authorization][error] event=conversation_list_authorization_unavailable conversation_id=%s error=%q", item.ID, authErr)
			writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к списку бесед.")
			return
		}
		if allowed {
			visible = append(visible, item)
		}
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"conversations": visible})
}
func (h *AIChatHandler) memories(w http.ResponseWriter, r *http.Request) {
	if h.Memories == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Хранилище памяти не подключено.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := h.Memories.List(r.Context(), "local-user", 200)
		if err != nil {
			writeAIError(w, http.StatusInternalServerError, "Не удалось получить память.")
			return
		}
		writeAIJSON(w, http.StatusOK, map[string]any{"memories": items})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeAIError(w, http.StatusBadRequest, "memory id is required")
			return
		}
		err := h.Memories.Delete(r.Context(), "local-user", id)
		if errors.Is(err, sql.ErrNoRows) {
			writeAIError(w, http.StatusNotFound, "Запись памяти не найдена.")
			return
		}
		if err != nil {
			writeAIError(w, http.StatusInternalServerError, "Не удалось удалить запись памяти.")
			return
		}
		writeAIJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		w.Header().Set("Allow", "GET, DELETE")
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

type conversationPermission struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Operation   string `json:"operation"`
	Decision    string `json:"decision"`
	Rationale   string `json:"rationale"`
	Enforcement string `json:"enforcement"`
}

func conversationOperationForIntent(intent string) string {
	switch intent {
	case "conversation.question.ask":
		return "conversation.question.ask"
	case "conversation.disagreement.express":
		return "conversation.disagreement.express"
	case "conversation.difficulty.report":
		return "conversation.difficulty.report"
	case "conversation.end.request":
		return "conversation.end.request"
	default:
		return "conversation.message.send"
	}
}

func (h *AIChatHandler) conversationPermissions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h == nil || h.Conversations == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Хранилище бесед недоступно.")
		return
	}
	id := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/conversations/"), "/permissions"), "/")
	if id == "" || strings.Contains(id, "/") {
		writeAIError(w, http.StatusBadRequest, "Некорректный идентификатор беседы.")
		return
	}
	conversation, err := h.Conversations.Get(r.Context(), aiSingleUserID, id)
	if err != nil {
		writeAIError(w, http.StatusNotFound, "Беседа не найдена.")
		return
	}
	readAllowed, authErr := h.authorizeConversationOperation(r.Context(), "conversation.read", conversation)
	if authErr != nil {
		writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к беседе.")
		return
	}
	if !readAllowed {
		writeAIError(w, http.StatusForbidden, "Доступ к этой беседе ограничен действующим ограничением.")
		return
	}

	messageDecision := "allowed"
	messageReason := "Беседа активна. Сервер принимает сообщения только для активной беседы."
	if conversation.Status != "active" {
		messageDecision = "not_allowed"
		messageReason = "Беседа неактивна; отправка новых сообщений заблокирована сервером."
	}
	permissions := []conversationPermission{
		{ID: "message.send", Label: "Отправить сообщение", Operation: "conversation.message.send", Decision: messageDecision, Rationale: messageReason, Enforcement: "conversation_operation_permissions + active conversation"},
		{ID: "question.ask", Label: "Задать вопрос", Operation: "conversation.question.ask", Decision: messageDecision, Rationale: "Самостоятельное административное разрешение; сообщение передаётся через общий канал чата.", Enforcement: "conversation_operation_permissions"},
		{ID: "disagreement.express", Label: "Выразить несогласие", Operation: "conversation.disagreement.express", Decision: messageDecision, Rationale: "Самостоятельное административное разрешение; сообщение передаётся через общий канал чата.", Enforcement: "conversation_operation_permissions"},
		{ID: "difficulty.report", Label: "Сообщить о затруднении", Operation: "conversation.difficulty.report", Decision: messageDecision, Rationale: "Самостоятельное административное разрешение; сообщение передаётся через общий канал чата.", Enforcement: "conversation_operation_permissions"},
		{ID: "end.request", Label: "Запросить завершение беседы", Operation: "conversation.end.request", Decision: messageDecision, Rationale: "Разрешает подать запрос; допустимость завершения отдельно решает опубликованная политика.", Enforcement: "conversation_operation_permissions"},
		{ID: "end.complete", Label: "Завершить контакт", Operation: "conversation.end.complete", Decision: "indeterminate", Rationale: "Ожидается проверка опубликованной политики resident-conversation-end.", Enforcement: "conversation_operation_permissions + resident-conversation-end"},
	}
	var endPolicy any
	endCompleteIndex := len(permissions) - 1
	if h.Governance == nil || h.Governance.PolicyEngine == nil {
		permissions[endCompleteIndex].Decision = "indeterminate"
		permissions[endCompleteIndex].Rationale = "Policy Engine завершения беседы не подключён."
	} else {
		decision, previewErr := h.Governance.PolicyEngine.PreviewConversationEnd(r.Context(), id)
		if previewErr != nil {
			log.Printf("[Policy][warn] event=conversation.permissions_preview_failed conversation_id=%s error=%q", id, previewErr)
			permissions[endCompleteIndex].Decision = "indeterminate"
			permissions[endCompleteIndex].Rationale = "Не удалось получить актуальное решение опубликованной политики."
		} else {
			permissions[endCompleteIndex].Decision = decision.Decision
			permissions[endCompleteIndex].Rationale = decision.Rationale
			permissions[endCompleteIndex].Enforcement = decision.RuleSetID
			endPolicy = map[string]any{
				"policy_id": decision.PolicyID, "policy_version": decision.PolicyVersion,
				"rule_set_id": decision.RuleSetID, "rule_set_version": decision.RuleSetVersion,
				"matched_rule_ids": decision.MatchedRuleIDs, "missing_context": decision.MissingContext,
				"context_source": decision.Context.ContextSource, "context_source_ref": decision.Context.ContextSourceRef,
				"context_updated_at": decision.Context.ContextUpdatedAt,
			}
		}
	}
	// The new individual-constraint Policy Engine decision is shown alongside
	// the legacy administrative permission. Conversation-end completion remains
	// governed exclusively by the resident-conversation-end policy below.
	for i := range permissions {
		if permissions[i].Operation != "conversation.end.complete" {
			accessDecision, accessErr := h.authorizeConversationOperationDecision(r.Context(), permissions[i].Operation, conversation)
			if accessErr != nil {
				permissions[i].Decision = "indeterminate"
				permissions[i].Rationale = "Не удалось получить актуальное решение Policy Engine по индивидуальным ограничениям доступа."
				continue
			}
			if accessDecision.Outcome != "allowed" {
				permissions[i].Decision = accessDecision.Outcome
				if permissions[i].Decision != "not_allowed" && permissions[i].Decision != "indeterminate" {
					permissions[i].Decision = "indeterminate"
				}
				permissions[i].Rationale = accessDecision.Rationale
				continue
			}
		}
		allowed, permissionErr := checkConversationOperationPermission(r, h.DB, permissions[i].Operation)
		if permissionErr != nil {
			permissions[i].Decision = "indeterminate"
			permissions[i].Rationale = "Не удалось прочитать административное разрешение."
			continue
		}
		if !allowed {
			permissions[i].Decision = "not_allowed"
			permissions[i].Rationale = "Операция запрещена административной настройкой."
			continue
		}
		if permissions[i].Operation == "conversation.end.complete" {
			// An administrative allow never bypasses the separately published policy.
			if endPolicy == nil {
				permissions[i].Decision = "indeterminate"
			} else if permissions[i].Decision == "indeterminate" {
				// Keep the policy engine's technical uncertainty visible.
			}
		} else if messageDecision != "allowed" {
			permissions[i].Decision = "not_allowed"
			permissions[i].Rationale = messageReason
		} else {
			permissions[i].Decision = "allowed"
		}
	}
	writeAIJSON(w, http.StatusOK, map[string]any{
		"conversation_id": id, "conversation_status": conversation.Status,
		"permissions": permissions, "end_policy": endPolicy,
		"refreshed_at": time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *AIChatHandler) conversation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h.Conversations == nil {
		writeAIError(w, http.StatusNotFound, "Диалог не найден.")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/conversations/"), "/")
	c, err := h.Conversations.Get(r.Context(), "local-user", id)
	if err != nil {
		writeAIError(w, http.StatusNotFound, "Диалог не найден.")
		return
	}
	allowed, authErr := h.authorizeConversationOperation(r.Context(), "conversation.read", c)
	if authErr != nil {
		writeAIError(w, http.StatusServiceUnavailable, "Не удалось проверить доступ к беседе.")
		return
	}
	if !allowed {
		writeAIError(w, http.StatusForbidden, "Доступ к этой беседе ограничен действующим ограничением.")
		return
	}
	msgs, err := h.Conversations.History(r.Context(), id, 100)
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось загрузить диалог.")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"conversation": c, "messages": msgs})
}

var errGovernanceDialogueInactive = errors.New("Governance dialogue execution is no longer active")

type governanceDialogueBinding struct {
	AssignmentID  string
	ProcessID     string
	ExecutionID   string
	ParticipantID string
	RoleID        string
}

func (h *AIChatHandler) resolveGovernanceDialogueBinding(ctx context.Context, conversation ai.Conversation) (*governanceDialogueBinding, error) {
	var state struct {
		GovernanceAssignment struct {
			AssignmentID string `json:"assignment_id"`
			ExecutionID  string `json:"execution_id"`
			RoleID       string `json:"role_id"`
		} `json:"governance_assignment"`
	}
	if len(conversation.State) == 0 || string(conversation.State) == "null" {
		return nil, nil
	}
	if err := json.Unmarshal(conversation.State, &state); err != nil {
		return nil, fmt.Errorf("decode conversation state: %w", err)
	}
	b := state.GovernanceAssignment
	if b.AssignmentID == "" {
		return nil, nil
	}
	if h.DB == nil {
		return nil, fmt.Errorf("Governance dialogue validation database is unavailable")
	}
	var binding governanceDialogueBinding
	var assignmentStatus, dispatchStatus, processStatus, mode string
	err := h.DB.QueryRowContext(ctx, `
		SELECT a.id::text,a.process_id::text,a.assigned_to,a.status,
		       d.execution_id::text,d.status,p.status,COALESCE(a.execution_spec->>'mode','')
		FROM public.governance_assignments a
		JOIN public.governance_assignment_dispatch d ON d.assignment_id=a.id
		JOIN public.governance_process_instances p ON p.id=a.process_id
		WHERE a.id=$1::uuid`,
		b.AssignmentID).Scan(&binding.AssignmentID, &binding.ProcessID, &binding.ParticipantID,
		&assignmentStatus, &binding.ExecutionID, &dispatchStatus, &processStatus, &mode)
	if err != nil {
		return nil, fmt.Errorf("load active Governance dialogue binding: %w", err)
	}
	if mode != "user_dialogue" || processStatus != "running" ||
		(assignmentStatus != "assigned" && assignmentStatus != "accepted") ||
		dispatchStatus != "execution_started" || binding.ExecutionID != b.ExecutionID {
		return nil, errGovernanceDialogueInactive
	}
	binding.RoleID = strings.TrimSpace(b.RoleID)
	if binding.RoleID == "" {
		binding.RoleID = conversation.Role
	}
	if binding.RoleID != conversation.Role {
		return nil, errGovernanceDialogueInactive
	}
	return &binding, nil
}

// reindexConversationEmbeddings backfills old conversation messages in small,
// resumable batches. It is an explicit POST because each message makes a paid
// (or rate-limited) embedding API request.
func (h *AIChatHandler) reindexConversationEmbeddings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h == nil || h.Service == nil || h.Conversations == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Сервис embeddings или хранилище бесед не подключены.")
		return
	}
	model := h.Service.EmbeddingModel()
	if model == "" {
		writeAIError(w, http.StatusServiceUnavailable, "В llm.embedding_model не задана embedding-модель.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	defer r.Body.Close()
	var request struct {
		AfterID int64 `json:"after_id"`
		Limit   int   `json:"limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeAIError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	if request.AfterID < 0 {
		writeAIError(w, http.StatusBadRequest, "after_id cannot be negative")
		return
	}
	if request.Limit == 0 {
		request.Limit = 10
	}
	if request.Limit < 1 || request.Limit > maxAIEmbeddingBatchSize {
		writeAIError(w, http.StatusBadRequest, fmt.Sprintf("limit must be between 1 and %d", maxAIEmbeddingBatchSize))
		return
	}

	const userID = aiSingleUserID
	items, err := h.Conversations.MessagesNeedingEmbedding(r.Context(), userID, model, request.AfterID, request.Limit)
	if err != nil {
		log.Printf("[AI][warn] event=ai.conversation.embedding_backfill_list_failed error=%q", err)
		writeAIError(w, http.StatusInternalServerError, "Не удалось получить список сообщений для индексации.")
		return
	}
	nextAfterID := request.AfterID
	processed := 0
	for _, item := range items {
		vector, usedModel, embedErr := h.Service.Embed(r.Context(), item.Content)
		if embedErr != nil {
			remaining, _ := h.Conversations.CountMessagesNeedingEmbedding(r.Context(), userID, model)
			log.Printf("[AI][warn] event=ai.conversation.embedding_backfill_failed message_id=%d processed=%d error=%q", item.MessageID, processed, embedErr)
			writeAIJSON(w, http.StatusOK, map[string]any{
				"processed": processed, "next_after_id": nextAfterID, "remaining": remaining,
				"failed_message_id": item.MessageID, "error": embedErr.Error(), "done": false,
			})
			return
		}
		if err := h.Conversations.IndexEmbedding(r.Context(), item.MessageID, vector, usedModel); err != nil {
			remaining, _ := h.Conversations.CountMessagesNeedingEmbedding(r.Context(), userID, model)
			log.Printf("[AI][warn] event=ai.conversation.embedding_backfill_store_failed message_id=%d processed=%d error=%q", item.MessageID, processed, err)
			writeAIJSON(w, http.StatusOK, map[string]any{
				"processed": processed, "next_after_id": nextAfterID, "remaining": remaining,
				"failed_message_id": item.MessageID, "error": "не удалось сохранить embedding", "done": false,
			})
			return
		}
		processed++
		nextAfterID = item.MessageID
	}
	remaining, err := h.Conversations.CountMessagesNeedingEmbedding(r.Context(), userID, model)
	if err != nil {
		log.Printf("[AI][warn] event=ai.conversation.embedding_backfill_count_failed error=%q", err)
		writeAIError(w, http.StatusInternalServerError, "Не удалось проверить остаток сообщений для индексации.")
		return
	}
	log.Printf("[AI][info] event=ai.conversation.embedding_backfill_batch processed=%d remaining=%d model=%q", processed, remaining, model)
	writeAIJSON(w, http.StatusOK, map[string]any{
		"processed": processed, "next_after_id": nextAfterID, "remaining": remaining, "done": remaining == 0,
	})
}

// trimAIHistory keeps a recent sliding window and a hard character budget.
// It always preserves the latest user message; no role gets a special policy.
func trimAIHistory(messages []ai.Message, maxMessages, maxChars int) []ai.Message {
	if len(messages) == 0 {
		return messages
	}
	if maxMessages > 0 && len(messages) > maxMessages {
		messages = messages[len(messages)-maxMessages:]
	}
	start := len(messages)
	used := 0
	for i := len(messages) - 1; i >= 0; i-- {
		length := len([]rune(messages[i].Content))
		if maxChars > 0 && used+length > maxChars && start < len(messages) {
			break
		}
		used += length
		start = i
		if maxChars > 0 && used >= maxChars {
			break
		}
	}
	return append([]ai.Message(nil), messages[start:]...)
}

func formatAIMemoryContext(memories []ai.Memory, maxChars int) string {
	if len(memories) == 0 || maxChars <= 0 {
		return ""
	}
	const header = "РЕЛЕВАНТНАЯ ДОЛГОВРЕМЕННАЯ ПАМЯТЬ (найденные записи; используй только относящееся к текущему запросу):\n"
	var b strings.Builder
	b.WriteString(header)
	for _, memory := range memories {
		line := fmt.Sprintf("- [%s; %s] %s\n", memory.Type, memory.CreatedAt, strings.TrimSpace(memory.Content))
		remaining := maxChars - len([]rune(b.String()))
		if remaining <= 0 {
			break
		}
		runes := []rune(line)
		if len(runes) > remaining {
			if remaining < 80 {
				break
			}
			line = string(runes[:remaining-1]) + "…"
		}
		b.WriteString(line)
		if len([]rune(b.String())) >= maxChars {
			break
		}
	}
	if b.Len() == len(header) {
		return ""
	}
	return b.String()
}

func explicitMemoryRequest(text string) (string, string, bool) {
	t := strings.TrimSpace(text)
	lower := strings.ToLower(t)
	prefixes := []struct{ p, k string }{{"запомни, что ", "fact"}, {"запомни что ", "fact"}, {"запомни: ", "fact"}, {"моя цель — ", "goal"}, {"моя цель - ", "goal"}, {"моя цель: ", "goal"}, {"я предпочитаю ", "preference"}, {"мне нравится ", "preference"}, {"мы договорились, что ", "agreement"}, {"мы договорились что ", "agreement"}}
	for _, x := range prefixes {
		if strings.HasPrefix(lower, x.p) {
			v := strings.TrimSpace(t[len(x.p):])
			if len([]rune(v)) >= 8 {
				return x.k, v, true
			}
		}
	}
	return "", "", false
}

func validateAIConversation(messages []ai.Message) error {
	if len(messages) == 0 || len(messages) > maxAIRequestMessages {
		return errors.New("messages must contain between 1 and 24 items")
	}
	total := 0
	for i, message := range messages {
		if message.Role != "user" && message.Role != "assistant" {
			return errors.New("message role must be user or assistant")
		}
		content := strings.TrimSpace(message.Content)
		if content == "" || len([]rune(content)) > maxAIMessageChars {
			return errors.New("each message must contain 1 to 8000 characters")
		}
		total += len([]rune(content))
		if total > maxAIContextChars {
			return errors.New("conversation context is too long")
		}
		if i == len(messages)-1 && message.Role != "user" {
			return errors.New("the last message must be from the user")
		}
	}
	return nil
}

func writeAIChatError(w http.ResponseWriter, status int, message, conversationID string) {
	body := map[string]string{"error": message}
	if conversationID != "" {
		body["conversation_id"] = conversationID
	}
	writeAIJSON(w, status, body)
}

func writeAIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAIError(w http.ResponseWriter, status int, message string) {
	writeAIJSON(w, status, map[string]string{"error": message})
}

// exerciseEvidence exposes bounded, read-only detailed exercise telemetry for
// the single local-user deployment. It never accepts a user_id from the client.
func (h *AIChatHandler) exerciseEvidence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h == nil || h.ContextBuilder == nil {
		writeAIError(w, http.StatusServiceUnavailable, "AI context data access is not configured")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			writeAIError(w, http.StatusBadRequest, "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	const userID = aiSingleUserID
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	courseID := strings.TrimSpace(r.URL.Query().Get("course_id"))
	exerciseID := strings.TrimSpace(r.URL.Query().Get("exercise_id"))
	if len(sessionID) > 128 || len(courseID) > 256 || len(exerciseID) > 256 {
		writeAIError(w, http.StatusBadRequest, "session_id, course_id, or exercise_id is too long")
		return
	}
	result, err := h.ContextBuilder.QueryExerciseEvidence(r.Context(), userID, ai.ExerciseEvidenceQuery{
		SessionID:  sessionID,
		CourseID:   courseID,
		ExerciseID: exerciseID,
		Limit:      limit,
	})
	if err != nil {
		log.Printf("[AI][warn] event=ai.exercise_evidence.query_failed error=%q", err)
		writeAIError(w, http.StatusInternalServerError, "Не удалось получить историю ответов упражнения.")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{
		"user_id": userID, "count": len(result), "limit": limit, "events": result,
	})
}

// dataSources publishes the source registry to the internal AI layer.
func (h *AIChatHandler) dataSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"sources": ai.DataSources()})
}

// readData is a bounded, read-only on-demand retrieval endpoint. Identity is
// deliberately fixed to local-user and cannot be overridden by request input.
func (h *AIChatHandler) readData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h == nil || h.DataAccess == nil {
		writeAIError(w, http.StatusServiceUnavailable, "AI Data Access is not configured")
		return
	}
	q := r.URL.Query()
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			writeAIError(w, http.StatusBadRequest, "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	offset := 0
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > 1000000 {
			writeAIError(w, http.StatusBadRequest, "offset must be between 0 and 1000000")
			return
		}
		offset = parsed
	}
	parseTime := func(key string) (*time.Time, bool) {
		raw := strings.TrimSpace(q.Get(key))
		if raw == "" {
			return nil, true
		}
		value, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, false
		}
		return &value, true
	}
	from, ok := parseTime("from")
	if !ok {
		writeAIError(w, http.StatusBadRequest, "from must be RFC3339")
		return
	}
	to, ok := parseTime("to")
	if !ok {
		writeAIError(w, http.StatusBadRequest, "to must be RFC3339")
		return
	}
	for key, max := range map[string]int{"session_id": 128, "course_id": 256, "exercise_id": 256, "concept_id": 256, "event_type": 128, "q": 1000, "source": 64} {
		if len([]rune(q.Get(key))) > max {
			writeAIError(w, http.StatusBadRequest, key+" is too long")
			return
		}
	}
	sourceID := strings.TrimSpace(q.Get("source"))
	result, err := h.DataAccess.Read(r.Context(), aiSingleUserID, ai.DataReadRequest{
		SourceID: sourceID, SessionID: strings.TrimSpace(q.Get("session_id")),
		CourseID: strings.TrimSpace(q.Get("course_id")), ExerciseID: strings.TrimSpace(q.Get("exercise_id")),
		ConceptID: strings.TrimSpace(q.Get("concept_id")), Query: strings.TrimSpace(q.Get("q")),
		EventType: strings.TrimSpace(q.Get("event_type")), From: from, To: to, Limit: limit, Offset: offset,
	})
	if err != nil {
		if errors.Is(err, ai.ErrUnknownDataSource) || errors.Is(err, ai.ErrDataSourceUnavailable) || strings.Contains(err.Error(), "query is required") || strings.Contains(err.Error(), "unsupported user scope") || strings.Contains(err.Error(), "limit must") || strings.Contains(err.Error(), "offset is out of range") {
			writeAIError(w, http.StatusBadRequest, err.Error())
			return
		}
		log.Printf("[AI][warn] event=ai.data_access.read_failed source=%q error=%q", sourceID, err)
		writeAIError(w, http.StatusInternalServerError, "Не удалось прочитать источник данных SisFlow.")
		return
	}
	writeAIJSON(w, http.StatusOK, result)
}

func (h *AIChatHandler) interventionManager() *ai.InterventionManager {
	if h == nil {
		return nil
	}
	if h.Interventions != nil {
		return h.Interventions
	}
	if dbReader, ok := h.DataAccess.(*ai.DataAccess); ok && dbReader != nil && dbReader.DB != nil {
		return ai.NewInterventionManager(dbReader.DB)
	}
	return nil
}

func (h *AIChatHandler) interventions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	manager := h.interventionManager()
	if manager == nil {
		writeAIJSON(w, http.StatusOK, map[string]any{"interventions": []ai.Intervention{}, "available": false})
		return
	}
	items, err := manager.List(r.Context(), aiSingleUserID, 50)
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось получить предложения ИИ.")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"interventions": items, "available": true})
}

func (h *AIChatHandler) interventionResource(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/interventions/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeAIError(w, http.StatusBadRequest, "invalid intervention id")
		return
	}
	if len(parts) == 2 && parts[1] == "feedback" {
		h.interventionFeedback(w, r, parts[0])
		return
	}
	if len(parts) == 2 && parts[1] == "events" {
		h.interventionEvents(w, r, parts[0])
		return
	}
	if len(parts) != 1 {
		writeAIError(w, http.StatusBadRequest, "invalid intervention path")
		return
	}
	h.intervention(w, r, parts[0])
}

func (h *AIChatHandler) intervention(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPatch {
		w.Header().Set("Allow", http.MethodPatch)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	manager := h.interventionManager()
	if manager == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Хранилище предложений ИИ не настроено.")
		return
	}
	if strings.TrimSpace(id) == "" {
		writeAIError(w, http.StatusBadRequest, "invalid intervention id")
		return
	}
	var input struct {
		Status string `json:"status"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4096))
	if err := dec.Decode(&input); err != nil {
		writeAIError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	item, err := manager.SetStatus(r.Context(), aiSingleUserID, id, input.Status)
	if err != nil {
		if errors.Is(err, ai.ErrInterventionNotFound) {
			writeAIError(w, http.StatusNotFound, "Предложение не найдено или уже закрыто.")
			return
		}
		if errors.Is(err, ai.ErrInvalidInterventionStatus) {
			writeAIError(w, http.StatusBadRequest, "Допустимые статусы: accepted, dismissed, completed.")
			return
		}
		writeAIError(w, http.StatusInternalServerError, "Не удалось обновить предложение.")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"intervention": item})
}

func (h *AIChatHandler) interventionFeedback(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	manager := h.interventionManager()
	if manager == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Хранилище предложений ИИ не настроено.")
		return
	}
	var input struct {
		Usefulness *int   `json:"usefulness"`
		Comment    string `json:"comment"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4096))
	if err := dec.Decode(&input); err != nil {
		writeAIError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	event, err := manager.RecordFeedback(r.Context(), aiSingleUserID, id, input.Usefulness, input.Comment)
	if err != nil {
		if errors.Is(err, ai.ErrInterventionNotFound) {
			writeAIError(w, http.StatusNotFound, "Предложение не найдено.")
			return
		}
		if errors.Is(err, ai.ErrInvalidInterventionFeedback) {
			writeAIError(w, http.StatusBadRequest, "Оценка должна быть от 1 до 5; укажите оценку или комментарий длиной до 1000 символов.")
			return
		}
		writeAIError(w, http.StatusInternalServerError, "Не удалось сохранить обратную связь.")
		return
	}
	writeAIJSON(w, http.StatusCreated, map[string]any{"feedback": event})
}

func (h *AIChatHandler) interventionEvents(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	manager := h.interventionManager()
	if manager == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Хранилище предложений ИИ не настроено.")
		return
	}
	events, err := manager.ListEvents(r.Context(), aiSingleUserID, id, 50)
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось получить историю предложения.")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"events": events})
}
