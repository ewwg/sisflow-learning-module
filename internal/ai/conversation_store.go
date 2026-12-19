package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	ErrConversationNotFound = errors.New("AI conversation not found")
	ErrConversationClosed   = errors.New("AI conversation is already closed")
	ErrDialogueEndPending   = errors.New("AI conversation already has an end decision")
)

type Conversation struct {
	ID            string          `json:"id"`
	UserID        string          `json:"user_id"`
	Role          string          `json:"role"`
	Title         string          `json:"title"`
	State         json.RawMessage `json:"state"`
	Summary       string          `json:"summary"`
	Status        string          `json:"status"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	LastMessageAt *time.Time      `json:"last_message_at,omitempty"`
}

type StoredMessage struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type ConversationAuditMessage struct {
	ID        int64           `json:"id"`
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	Metadata  json.RawMessage `json:"metadata"`
	CreatedAt time.Time       `json:"created_at"`
}

type ConversationStore struct {
	DB           *sql.DB
	RoleResolver RoleResolver
}

func (s *ConversationStore) resolveRole(ctx context.Context, requested string) (string, error) {
	if s != nil && s.RoleResolver != nil {
		resolved, err := s.RoleResolver.ResolveRole(ctx, requested, string(RoleCurator))
		if err != nil {
			return "", err
		}
		return string(resolved.ID), nil
	}
	return normalizeRole(requested), nil
}

func (s *ConversationStore) Create(ctx context.Context, userID, role string) (Conversation, error) {
	if s == nil || s.DB == nil {
		return Conversation{}, errors.New("conversation store database is unavailable")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		userID = defaultContextUserID
	}
	role, err := s.resolveRole(ctx, role)
	if err != nil {
		return Conversation{}, err
	}
	var c Conversation
	err = s.DB.QueryRowContext(ctx, `INSERT INTO public.ai_conversations(user_id,active_role) VALUES($1,$2)
        RETURNING id::text,user_id,active_role,title,state,summary,CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,created_at,updated_at,last_message_at`, userID, role).
		Scan(&c.ID, &c.UserID, &c.Role, &c.Title, &c.State, &c.Summary, &c.Status, &c.CreatedAt, &c.UpdatedAt, &c.LastMessageAt)
	if err != nil {
		return Conversation{}, fmt.Errorf("create AI conversation: %w", err)
	}
	if _, err := s.AppendOnce(ctx, c.ID, "system", "Начат контакт по запросу резидента.", "interaction-start:"+c.ID, map[string]any{
		"event_type": "interaction_started", "previous_state": "new", "new_state": "active", "initiator": "resident", "role_id": role,
	}); err != nil {
		return Conversation{}, fmt.Errorf("record AI conversation start: %w", err)
	}
	return c, nil
}

// CreateGovernanceAssignmentConversation creates or retrieves an ordinary
// user-facing conversation bound to one Governance assignment execution.
// The execution ID is the idempotency key across dispatch retries.
func (s *ConversationStore) CreateGovernanceAssignmentConversation(
	ctx context.Context,
	userID, role, assignmentID, executionID string,
) (Conversation, error) {
	if s == nil || s.DB == nil {
		return Conversation{}, errors.New("conversation store database is unavailable")
	}
	userID = strings.TrimSpace(userID)
	assignmentID = strings.TrimSpace(assignmentID)
	executionID = strings.TrimSpace(executionID)
	if userID == "" || assignmentID == "" || executionID == "" {
		return Conversation{}, errors.New("user, assignment and execution ids are required")
	}
	resolvedRole, err := s.resolveRole(ctx, role)
	if err != nil {
		return Conversation{}, err
	}
	state, err := json.Marshal(map[string]any{
		"governance_assignment": map[string]string{
			"assignment_id": assignmentID,
			"execution_id":  executionID,
			"role_id":       resolvedRole,
		},
	})
	if err != nil {
		return Conversation{}, err
	}
	var c Conversation
	err = s.DB.QueryRowContext(ctx, `
		INSERT INTO public.ai_conversations(user_id,active_role,state)
		VALUES($1,$2,$3::jsonb)
		ON CONFLICT ((state->'governance_assignment'->>'assignment_id'))
		WHERE state->'governance_assignment' ? 'assignment_id'
		DO UPDATE SET
			lifecycle_status=CASE
				WHEN public.ai_conversations.lifecycle_status IN ('completed','interrupted')
				 AND public.ai_conversations.state->'governance_assignment'->>'execution_id' IS DISTINCT FROM EXCLUDED.state->'governance_assignment'->>'execution_id'
				THEN 'active' ELSE public.ai_conversations.lifecycle_status END,
			state=EXCLUDED.state,updated_at=now()
		WHERE public.ai_conversations.user_id=EXCLUDED.user_id
		  AND public.ai_conversations.active_role=EXCLUDED.active_role
		  AND public.ai_conversations.state->'governance_assignment'->>'assignment_id'=
		      EXCLUDED.state->'governance_assignment'->>'assignment_id'
		RETURNING id::text,user_id,active_role,title,state,summary,CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,created_at,updated_at,last_message_at`,
		userID, resolvedRole, string(state)).Scan(
		&c.ID, &c.UserID, &c.Role, &c.Title, &c.State, &c.Summary,
		&c.Status, &c.CreatedAt, &c.UpdatedAt, &c.LastMessageAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.DB.QueryRowContext(ctx, `
			SELECT id::text,user_id,active_role,title,state,summary,CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,created_at,updated_at,last_message_at
			FROM public.ai_conversations
			WHERE state->'governance_assignment'->>'assignment_id'=$1`,
			assignmentID).Scan(
			&c.ID, &c.UserID, &c.Role, &c.Title, &c.State, &c.Summary,
			&c.Status, &c.CreatedAt, &c.UpdatedAt, &c.LastMessageAt)
	}
	if err != nil {
		return Conversation{}, fmt.Errorf("create or retrieve Governance assignment conversation: %w", err)
	}
	var stateData struct {
		GovernanceAssignment struct {
			AssignmentID string `json:"assignment_id"`
			ExecutionID  string `json:"execution_id"`
			RoleID       string `json:"role_id"`
		} `json:"governance_assignment"`
	}
	if err := json.Unmarshal(c.State, &stateData); err != nil {
		return Conversation{}, fmt.Errorf("decode Governance conversation binding: %w", err)
	}
	binding := stateData.GovernanceAssignment
	if c.UserID != userID || c.Role != resolvedRole ||
		binding.AssignmentID != assignmentID || binding.ExecutionID != executionID ||
		(binding.RoleID != "" && binding.RoleID != resolvedRole) {
		return Conversation{}, errors.New("Governance conversation is already bound to another user, assignment, execution or role")
	}
	if c.Status == "archived" {
		return Conversation{}, errors.New("Governance assignment conversation is archived and cannot be resumed")
	}
	if c.Status == "active" {
		if _, err := s.AppendOnce(ctx, c.ID, "system", "Начат контакт по текущему циклу Governance-поручения.", "user-dialogue-cycle-start:"+executionID, map[string]any{
			"event_type": "interaction_started", "previous_state": "new", "new_state": "active", "initiator": "organization", "assignment_id": assignmentID, "execution_id": executionID, "role_id": resolvedRole,
		}); err != nil {
			return Conversation{}, fmt.Errorf("record Governance dialogue contact start: %w", err)
		}
	}
	return c, nil
}

// CreateGovernanceExecution creates or retrieves the ordinary persistent AI
// conversation associated with one Governance dispatch execution. The
// execution ID is the idempotency key across worker retries.
func (s *ConversationStore) CreateGovernanceExecution(ctx context.Context, userID, role, executionID string) (Conversation, error) {
	if s == nil || s.DB == nil {
		return Conversation{}, errors.New("conversation store database is unavailable")
	}
	userID = strings.TrimSpace(userID)
	executionID = strings.TrimSpace(executionID)
	if userID == "" || executionID == "" {
		return Conversation{}, errors.New("user id and Governance execution id are required")
	}
	resolvedRole, err := s.resolveRole(ctx, role)
	if err != nil {
		return Conversation{}, err
	}
	state, err := json.Marshal(map[string]any{"governance_assignment": map[string]string{"execution_id": executionID}})
	if err != nil {
		return Conversation{}, err
	}
	var c Conversation
	err = s.DB.QueryRowContext(ctx, `
		INSERT INTO public.ai_conversations(user_id,active_role,state)
		VALUES($1,$2,$3::jsonb)
		ON CONFLICT ((state->'governance_assignment'->>'execution_id'))
		WHERE state ? 'governance_assignment'
		DO NOTHING
		RETURNING id::text,user_id,active_role,title,state,summary,CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,created_at,updated_at,last_message_at`,
		userID, resolvedRole, string(state)).Scan(&c.ID, &c.UserID, &c.Role, &c.Title, &c.State, &c.Summary, &c.Status, &c.CreatedAt, &c.UpdatedAt, &c.LastMessageAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.DB.QueryRowContext(ctx, `
			SELECT id::text,user_id,active_role,title,state,summary,CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,created_at,updated_at,last_message_at
			FROM public.ai_conversations
			WHERE state->'governance_assignment'->>'execution_id'=$1`, executionID).
			Scan(&c.ID, &c.UserID, &c.Role, &c.Title, &c.State, &c.Summary, &c.Status, &c.CreatedAt, &c.UpdatedAt, &c.LastMessageAt)
	}
	if err != nil {
		return Conversation{}, fmt.Errorf("create or retrieve Governance AI conversation: %w", err)
	}
	if c.UserID != userID || c.Role != resolvedRole {
		return Conversation{}, fmt.Errorf("Governance execution conversation is already bound to another user or role")
	}
	return c, nil
}

func (s *ConversationStore) Get(ctx context.Context, userID, id string) (Conversation, error) {
	if s == nil || s.DB == nil {
		return Conversation{}, errors.New("conversation store database is unavailable")
	}
	var c Conversation
	err := s.DB.QueryRowContext(ctx, `SELECT id::text,user_id,active_role,title,state,summary,CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,created_at,updated_at,last_message_at
        FROM public.ai_conversations WHERE id=$1::uuid AND user_id=$2`, id, userID).
		Scan(&c.ID, &c.UserID, &c.Role, &c.Title, &c.State, &c.Summary, &c.Status, &c.CreatedAt, &c.UpdatedAt, &c.LastMessageAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, ErrConversationNotFound
	}
	if err != nil {
		return Conversation{}, fmt.Errorf("get AI conversation: %w", err)
	}
	return c, nil
}

func (s *ConversationStore) List(ctx context.Context, userID string, limit int) ([]Conversation, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("conversation store database is unavailable")
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id::text,user_id,active_role,title,state,summary,CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,created_at,updated_at,last_message_at
        FROM public.ai_conversations WHERE user_id=$1 AND status<>'archived' AND CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END IN ('active','completed','interrupted') ORDER BY updated_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list AI conversations: %w", err)
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.UserID, &c.Role, &c.Title, &c.State, &c.Summary, &c.Status, &c.CreatedAt, &c.UpdatedAt, &c.LastMessageAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *ConversationStore) Append(ctx context.Context, conversationID, role, content string, metadata map[string]any) (StoredMessage, error) {
	if s == nil || s.DB == nil {
		return StoredMessage{}, errors.New("conversation store database is unavailable")
	}
	if role != "user" && role != "assistant" && role != "system" {
		return StoredMessage{}, errors.New("invalid message role")
	}
	raw, _ := json.Marshal(metadata)
	var m StoredMessage
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END FROM public.ai_conversations WHERE id=$1::uuid FOR UPDATE`, conversationID).Scan(&status); err != nil {
		return m, fmt.Errorf("lock AI conversation before append: %w", err)
	}
	if status != "active" {
		return m, ErrConversationClosed
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO public.ai_conversation_messages(conversation_id,role,content,metadata,token_estimate)
        VALUES($1::uuid,$2,$3,$4::jsonb,$5) RETURNING id,role,content,created_at`, conversationID, role, content, string(raw), estimateTokens(content)).Scan(&m.ID, &m.Role, &m.Content, &m.CreatedAt)
	if err != nil {
		return m, fmt.Errorf("append AI message: %w", err)
	}
	_, err = tx.ExecContext(ctx, `UPDATE public.ai_conversations SET updated_at=now(),last_message_at=now(),
        title=CASE WHEN title='Новый диалог' AND $2 IN ('user','assistant') THEN LEFT($3,72) ELSE title END WHERE id=$1::uuid`, conversationID, role, content)
	if err != nil {
		return m, err
	}
	if err = tx.Commit(); err != nil {
		return m, err
	}
	return m, nil
}

// AppendOnce persists a message at most once per conversation/idempotency key.
// It is used by Governance dispatch retries so the same execution does not
// duplicate its assignment input or final assistant result.
func (s *ConversationStore) AppendOnce(ctx context.Context, conversationID, role, content, idempotencyKey string, metadata map[string]any) (StoredMessage, error) {
	if s == nil || s.DB == nil {
		return StoredMessage{}, errors.New("conversation store database is unavailable")
	}
	if role != "user" && role != "assistant" && role != "system" {
		return StoredMessage{}, errors.New("invalid message role")
	}
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey == "" {
		return StoredMessage{}, errors.New("message idempotency key is required")
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["idempotency_key"] = idempotencyKey
	raw, err := json.Marshal(metadata)
	if err != nil {
		return StoredMessage{}, fmt.Errorf("encode AI message metadata: %w", err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return StoredMessage{}, err
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END FROM public.ai_conversations WHERE id=$1::uuid FOR UPDATE`, conversationID).Scan(&status); err != nil {
		return StoredMessage{}, fmt.Errorf("lock AI conversation before idempotent append: %w", err)
	}
	if status != "active" {
		return StoredMessage{}, ErrConversationClosed
	}
	var m StoredMessage
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.ai_conversation_messages(conversation_id,role,content,metadata,token_estimate)
		VALUES($1::uuid,$2,$3,$4::jsonb,$5)
		ON CONFLICT (conversation_id, (metadata->>'idempotency_key'))
		WHERE metadata ? 'idempotency_key'
		DO NOTHING
		RETURNING id,role,content,created_at`, conversationID, role, content, string(raw), estimateTokens(content)).
		Scan(&m.ID, &m.Role, &m.Content, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id,role,content,created_at FROM public.ai_conversation_messages WHERE conversation_id=$1::uuid AND metadata->>'idempotency_key'=$2`, conversationID, idempotencyKey).Scan(&m.ID, &m.Role, &m.Content, &m.CreatedAt)
	}
	if err != nil {
		return StoredMessage{}, fmt.Errorf("append idempotent AI message: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.ai_conversations SET updated_at=now(),last_message_at=now(), title=CASE WHEN title='Новый диалог' AND $2 IN ('user','assistant') THEN LEFT($3,72) ELSE title END WHERE id=$1::uuid`, conversationID, role, content); err != nil {
		return StoredMessage{}, err
	}
	if err = tx.Commit(); err != nil {
		return StoredMessage{}, err
	}
	return m, nil
}

// RecordUserDialogueEndRequest records the resident's explicit request without
// changing the conversation lifecycle or deciding whether the request is allowed.
func (s *ConversationStore) RecordUserDialogueEndRequest(ctx context.Context, conversationID string, sourceMessageID int64, reason string) error {
	conversationID = strings.TrimSpace(conversationID)
	reason = strings.TrimSpace(reason)
	if conversationID == "" || sourceMessageID <= 0 {
		return errors.New("conversation id and source message id are required")
	}
	if reason == "" {
		reason = "Резидент попросил завершить текущий контакт."
	}
	_, err := s.AppendOnce(ctx, conversationID, "system", "Резидент запросил завершение контакта.", "interaction-end-request:"+strconv.FormatInt(sourceMessageID, 10), map[string]any{
		"event_type": "interaction_end_requested", "previous_state": "active", "new_state": "active",
		"initiator": "resident", "source_message_id": sourceMessageID, "reason": reason,
	})
	if err != nil {
		return fmt.Errorf("record resident end request: %w", err)
	}
	return nil
}

// HasUserDialogueEndRequest verifies that the current persisted resident message
// was explicitly recorded as an end request before policy evaluation.
func (s *ConversationStore) HasUserDialogueEndRequest(ctx context.Context, conversationID string, sourceMessageID int64) (bool, error) {
	if s == nil || s.DB == nil || strings.TrimSpace(conversationID) == "" || sourceMessageID <= 0 {
		return false, errors.New("conversation store, conversation id and source message id are required")
	}
	var exists bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM public.ai_conversation_messages WHERE conversation_id=$1::uuid AND metadata->>'event_type'='interaction_end_requested' AND metadata->>'source_message_id'=$2)`, conversationID, strconv.FormatInt(sourceMessageID, 10)).Scan(&exists)
	return exists, err
}

// RequestUserDialogueEnd records a representative's explicit decision to end
// the current contact. The conversation remains active until the assistant's
// final message is persisted by the HTTP handler.
func (s *ConversationStore) RequestUserDialogueEnd(ctx context.Context, conversationID, actor, outcome, reason string, sourceMessageID int64) error {
	if s == nil || s.DB == nil {
		return errors.New("conversation store database is unavailable")
	}
	conversationID = strings.TrimSpace(conversationID)
	actor = strings.TrimSpace(actor)
	outcome = strings.TrimSpace(outcome)
	reason = strings.TrimSpace(reason)
	if conversationID == "" || actor == "" || sourceMessageID <= 0 || (outcome != "completed" && outcome != "interrupted" && outcome != "not_allowed") {
		return errors.New("conversation id, actor, source message id and a valid end outcome are required")
	}
	if reason == "" {
		return errors.New("end decision reason is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,state FROM public.ai_conversations WHERE id=$1::uuid FOR UPDATE`, conversationID).Scan(&status, &raw); err != nil {
		return fmt.Errorf("load conversation for end decision: %w", err)
	}
	if status != "active" {
		return ErrConversationClosed
	}
	if outcome == "not_allowed" {
		metadata, _ := json.Marshal(map[string]any{"event_type": "interaction_end_decided", "previous_state": "active", "new_state": "active", "initiator": "organization", "allowed": false, "outcome": outcome, "actor_id": actor, "reason": reason, "source_message_id": sourceMessageID, "idempotency_key": "interaction-end-decision:" + strconv.FormatInt(sourceMessageID, 10)})
		if _, err := tx.ExecContext(ctx, `INSERT INTO public.ai_conversation_messages(conversation_id,role,content,metadata) VALUES($1::uuid,'system',$2,$3::jsonb) ON CONFLICT (conversation_id, (metadata->>'idempotency_key')) WHERE metadata ? 'idempotency_key' DO NOTHING`, conversationID, "Представитель Организации решил, что завершение контакта сейчас не допускается.", string(metadata)); err != nil {
			return fmt.Errorf("append denied conversation end decision event: %w", err)
		}
		return tx.Commit()
	}
	var state map[string]any
	if len(raw) == 0 {
		state = map[string]any{}
	} else if err := json.Unmarshal(raw, &state); err != nil {
		return fmt.Errorf("decode conversation state: %w", err)
	}
	if state == nil {
		state = map[string]any{}
	}
	if existing, ok := state["user_dialogue_lifecycle"].(map[string]any); ok {
		if _, pending := existing["end_decision"]; pending {
			return ErrDialogueEndPending
		}
	}
	decision := map[string]any{"outcome": outcome, "actor_id": actor, "reason": reason, "source_message_id": sourceMessageID, "decided_at": time.Now().UTC().Format(time.RFC3339Nano)}
	lifecycle, _ := state["user_dialogue_lifecycle"].(map[string]any)
	if lifecycle == nil {
		lifecycle = map[string]any{}
	}
	lifecycle["end_decision"] = decision
	state["user_dialogue_lifecycle"] = lifecycle
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode conversation end decision: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE public.ai_conversations SET state=$2::jsonb,updated_at=now() WHERE id=$1::uuid AND lifecycle_status='active' AND status<>'archived'`, conversationID, string(encoded)); err != nil {
		return fmt.Errorf("persist conversation end decision: %w", err)
	}
	metadata, _ := json.Marshal(map[string]any{"event_type": "interaction_end_decided", "previous_state": "active", "new_state": "active", "initiator": "organization", "allowed": true, "outcome": outcome, "actor_id": actor, "reason": reason, "source_message_id": sourceMessageID})
	if _, err := tx.ExecContext(ctx, `INSERT INTO public.ai_conversation_messages(conversation_id,role,content,metadata) VALUES($1::uuid,'system',$2,$3::jsonb)`, conversationID, "Представитель Организации принял решение о завершении контакта.", string(metadata)); err != nil {
		return fmt.Errorf("append conversation end decision event: %w", err)
	}
	return tx.Commit()
}

// FinalizePendingUserDialogueEnd closes a conversation only after its final
// assistant response has been persisted. It is safe to retry.
func (s *ConversationStore) FinalizePendingUserDialogueEnd(ctx context.Context, conversationID string) (string, error) {
	if s == nil || s.DB == nil {
		return "", errors.New("conversation store database is unavailable")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var status string
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN status='archived' THEN 'archived' ELSE COALESCE(lifecycle_status,'archived') END,state FROM public.ai_conversations WHERE id=$1::uuid FOR UPDATE`, conversationID).Scan(&status, &raw); err != nil {
		return "", fmt.Errorf("load conversation for finalization: %w", err)
	}
	if status == "completed" || status == "interrupted" {
		return status, tx.Commit()
	}
	if status != "active" {
		return status, ErrConversationClosed
	}
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		return "", fmt.Errorf("decode conversation state: %w", err)
	}
	lifecycle, _ := state["user_dialogue_lifecycle"].(map[string]any)
	decision, _ := lifecycle["end_decision"].(map[string]any)
	if decision == nil {
		return status, tx.Commit()
	}
	outcome, _ := decision["outcome"].(string)
	if outcome != "completed" && outcome != "interrupted" {
		return "", errors.New("conversation end decision has invalid outcome")
	}
	decision["closed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	decision["finalized"] = true
	encoded, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE public.ai_conversations SET lifecycle_status=$2,state=$3::jsonb,updated_at=now() WHERE id=$1::uuid AND lifecycle_status='active' AND status<>'archived'`, conversationID, outcome, string(encoded)); err != nil {
		return "", fmt.Errorf("close AI conversation: %w", err)
	}
	eventType := "interaction_completed"
	content := "Контакт штатно завершён."
	if outcome == "interrupted" {
		eventType = "interaction_interrupted"
		content = "Контакт прерван."
	}
	metadata, _ := json.Marshal(map[string]any{"event_type": eventType, "previous_state": "active", "new_state": outcome, "initiator": "organization", "actor_id": decision["actor_id"], "reason": decision["reason"], "outcome": outcome, "source_message_id": decision["source_message_id"]})
	if _, err := tx.ExecContext(ctx, `INSERT INTO public.ai_conversation_messages(conversation_id,role,content,metadata) VALUES($1::uuid,'system',$2,$3::jsonb)`, conversationID, content, string(metadata)); err != nil {
		return "", fmt.Errorf("append conversation terminal event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return outcome, nil
}

// GovernanceExecutionResult returns a previously persisted final result, if any.
func (s *ConversationStore) GovernanceExecutionResult(ctx context.Context, conversationID, executionID string) (StoredMessage, bool, error) {
	if s == nil || s.DB == nil {
		return StoredMessage{}, false, errors.New("conversation store database is unavailable")
	}
	var m StoredMessage
	err := s.DB.QueryRowContext(ctx, `SELECT id,role,content,created_at FROM public.ai_conversation_messages WHERE conversation_id=$1::uuid AND metadata->>'idempotency_key'=$2`, conversationID, "governance-execution-result:"+executionID).Scan(&m.ID, &m.Role, &m.Content, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return StoredMessage{}, false, nil
	}
	if err != nil {
		return StoredMessage{}, false, fmt.Errorf("load persisted Governance execution result: %w", err)
	}
	return m, true, nil
}

// MessageByIdempotencyKey returns a persisted message for a stable key.
func (s *ConversationStore) MessageByIdempotencyKey(ctx context.Context, conversationID, key string) (StoredMessage, bool, error) {
	if s == nil || s.DB == nil {
		return StoredMessage{}, false, errors.New("conversation store database is unavailable")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return StoredMessage{}, false, errors.New("message idempotency key is required")
	}
	var message StoredMessage
	err := s.DB.QueryRowContext(ctx, `
		SELECT id,role,content,created_at
		FROM public.ai_conversation_messages
		WHERE conversation_id=$1::uuid AND metadata->>'idempotency_key'=$2
		LIMIT 1`, conversationID, key).Scan(&message.ID, &message.Role, &message.Content, &message.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return StoredMessage{}, false, nil
	}
	if err != nil {
		return StoredMessage{}, false, fmt.Errorf("find AI conversation message by idempotency key: %w", err)
	}
	return message, true, nil
}

func (s *ConversationStore) History(ctx context.Context, conversationID string, limit int) ([]Message, error) {
	if limit < 1 || limit > 100 {
		limit = 30
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,role,content FROM (SELECT id,role,content,created_at FROM public.ai_conversation_messages
        WHERE conversation_id=$1::uuid AND role IN ('user','assistant') ORDER BY created_at DESC,id DESC LIMIT $2) q ORDER BY created_at,id`, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("load AI conversation history: %w", err)
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Role, &m.Content); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// AuditHistory returns every persisted message, including system lifecycle
// events and metadata, for a policy analyzer. It enforces the same user
// ownership boundary as the ordinary conversation history endpoint.
func (s *ConversationStore) AuditHistory(ctx context.Context, userID, conversationID string, limit int) ([]ConversationAuditMessage, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("conversation store database is unavailable")
	}
	if _, err := s.Get(ctx, userID, conversationID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 1000 {
		limit = 500
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id,role,content,metadata,created_at
		FROM (
			SELECT id,role,content,metadata,created_at
			FROM public.ai_conversation_messages
			WHERE conversation_id=$1::uuid
			ORDER BY created_at DESC,id DESC
			LIMIT $2
		) recent
		ORDER BY created_at,id`, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("load AI conversation audit history: %w", err)
	}
	defer rows.Close()
	out := []ConversationAuditMessage{}
	for rows.Next() {
		var message ConversationAuditMessage
		if err := rows.Scan(&message.ID, &message.Role, &message.Content, &message.Metadata, &message.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, message)
	}
	return out, rows.Err()
}

func normalizeRole(role string) string {
	return string(NewRoleEngine().Resolve(role, string(RoleCurator)).ID)
}
func estimateTokens(s string) int { return (len([]rune(s)) + 3) / 4 }

func (s *ConversationStore) HistoryForUser(ctx context.Context, userID, conversationID string, limit int) ([]Message, error) {
	if _, err := s.Get(ctx, userID, conversationID); err != nil {
		return nil, err
	}
	return s.History(ctx, conversationID, limit)
}

func (s *ConversationStore) SetRole(ctx context.Context, userID, conversationID, role string) (string, error) {
	resolvedRole, resolveErr := s.resolveRole(ctx, role)
	if resolveErr != nil {
		return "", resolveErr
	}
	var active string
	err := s.DB.QueryRowContext(ctx, `UPDATE public.ai_conversations SET active_role=$3,updated_at=now() WHERE id=$1::uuid AND user_id=$2 RETURNING active_role`, conversationID, userID, resolvedRole).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrConversationNotFound
	}
	if err != nil {
		return "", fmt.Errorf("update AI conversation role: %w", err)
	}
	return active, nil
}

// ConversationMessageMatch is a semantically relevant message from this user's
// previous conversation history.
type ConversationMessageMatch struct {
	ConversationID string    `json:"conversation_id"`
	ActiveRole     string    `json:"active_role"`
	Role           string    `json:"role"`
	Content        string    `json:"content"`
	CreatedAt      time.Time `json:"created_at"`
	Similarity     float64   `json:"similarity"`
}

type ConversationEmbeddingCandidate struct {
	MessageID int64  `json:"message_id"`
	Content   string `json:"content"`
}

// IndexEmbedding stores the vector representation of a persisted conversation
// message. Raw message content remains in ai_conversation_messages.
func (s *ConversationStore) IndexEmbedding(ctx context.Context, messageID int64, embedding []float64, model string) error {
	if s == nil || s.DB == nil {
		return errors.New("conversation store database is unavailable")
	}
	if messageID <= 0 || len(embedding) != 1536 || strings.TrimSpace(model) == "" {
		return errors.New("valid message id, 1536-dimensional embedding and model are required")
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO public.ai_conversation_message_embeddings(message_id,embedding,embedding_model)
		VALUES($1,$2::vector,$3)
		ON CONFLICT(message_id) DO UPDATE
		SET embedding=EXCLUDED.embedding,embedding_model=EXCLUDED.embedding_model,created_at=now()`,
		messageID, vectorLiteral(embedding), model)
	if err != nil {
		return fmt.Errorf("index AI conversation message: %w", err)
	}
	return nil
}

// SearchSimilarMessages retrieves semantically related messages across this
// user's conversations, excluding the message currently being indexed.
func (s *ConversationStore) SearchSimilarMessages(ctx context.Context, userID string, embedding []float64, excludeMessageID int64, limit int) ([]ConversationMessageMatch, error) {
	return s.searchSimilarMessages(ctx, userID, embedding, excludeMessageID, "", limit)
}

// SearchSimilarMessagesExcludingConversation retrieves relevant messages from
// the user's other conversations. The active role is returned as provenance,
// but retrieval is intentionally shared across roles.
func (s *ConversationStore) SearchSimilarMessagesExcludingConversation(ctx context.Context, userID string, embedding []float64, excludeMessageID int64, excludeConversationID string, limit int) ([]ConversationMessageMatch, error) {
	return s.searchSimilarMessages(ctx, userID, embedding, excludeMessageID, strings.TrimSpace(excludeConversationID), limit)
}

func (s *ConversationStore) searchSimilarMessages(ctx context.Context, userID string, embedding []float64, excludeMessageID int64, excludeConversationID string, limit int) ([]ConversationMessageMatch, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("conversation store database is unavailable")
	}
	if len(embedding) != 1536 {
		return nil, errors.New("conversation search requires a 1536-dimensional embedding")
	}
	if limit < 1 || limit > 20 {
		limit = 5
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT c.id::text,c.active_role,m.role,m.content,m.created_at,
		       (1-(e.embedding <=> $2::vector))::double precision AS similarity
		FROM public.ai_conversation_message_embeddings e
		JOIN public.ai_conversation_messages m ON m.id=e.message_id
		JOIN public.ai_conversations c ON c.id=m.conversation_id
		WHERE c.user_id=$1
		  AND m.role IN ('user','assistant')
		  AND m.id<>$3
		  AND (NULLIF($5,'') IS NULL OR c.id<>NULLIF($5,'')::uuid)
		  AND (1-(e.embedding <=> $2::vector)) >= 0.65
		ORDER BY e.embedding <=> $2::vector
		LIMIT $4`,
		userID, vectorLiteral(embedding), excludeMessageID, limit, excludeConversationID)
	if err != nil {
		return nil, fmt.Errorf("search semantic AI conversation history: %w", err)
	}
	defer rows.Close()
	out := make([]ConversationMessageMatch, 0, limit)
	for rows.Next() {
		var item ConversationMessageMatch
		if err := rows.Scan(&item.ConversationID, &item.ActiveRole, &item.Role, &item.Content, &item.CreatedAt, &item.Similarity); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// MessagesNeedingEmbedding returns a bounded page of conversation messages
// that have no vector or were indexed with a different embedding model.
func (s *ConversationStore) MessagesNeedingEmbedding(ctx context.Context, userID, model string, afterID int64, limit int) ([]ConversationEmbeddingCandidate, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("conversation store database is unavailable")
	}
	if strings.TrimSpace(model) == "" {
		return nil, errors.New("embedding model is required")
	}
	if afterID < 0 {
		return nil, errors.New("after_id cannot be negative")
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT m.id,m.content
		FROM public.ai_conversation_messages m
		JOIN public.ai_conversations c ON c.id=m.conversation_id
		LEFT JOIN public.ai_conversation_message_embeddings e ON e.message_id=m.id
		WHERE c.user_id=$1
		  AND m.role IN ('user','assistant')
		  AND m.id>$2
		  AND (e.message_id IS NULL OR e.embedding_model IS DISTINCT FROM $3)
		ORDER BY m.id
		LIMIT $4`, userID, afterID, model, limit)
	if err != nil {
		return nil, fmt.Errorf("list conversation messages needing embeddings: %w", err)
	}
	defer rows.Close()
	items := make([]ConversationEmbeddingCandidate, 0, limit)
	for rows.Next() {
		var item ConversationEmbeddingCandidate
		if err := rows.Scan(&item.MessageID, &item.Content); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *ConversationStore) CountMessagesNeedingEmbedding(ctx context.Context, userID, model string) (int, error) {
	if s == nil || s.DB == nil {
		return 0, errors.New("conversation store database is unavailable")
	}
	if strings.TrimSpace(model) == "" {
		return 0, errors.New("embedding model is required")
	}
	var count int
	err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM public.ai_conversation_messages m
		JOIN public.ai_conversations c ON c.id=m.conversation_id
		LEFT JOIN public.ai_conversation_message_embeddings e ON e.message_id=m.id
		WHERE c.user_id=$1
		  AND m.role IN ('user','assistant')
		  AND (e.message_id IS NULL OR e.embedding_model IS DISTINCT FROM $2)`, userID, model).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count conversation messages needing embeddings: %w", err)
	}
	return count, nil
}
