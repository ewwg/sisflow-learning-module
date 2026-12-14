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

	"github.com/sisflow/learning-module/internal/governance"
)

type governanceInteractionPromptStore interface {
	GovernanceRoleContext(RoleContext) (string, error)
	GovernanceExecutionContract() (string, error)
}

// GovernanceInteractionWorker delivers persisted inter-role interactions using
// the same role catalog, prompt store, conversation store and Orchestrator as
// Governance assignments. Queue leases survive process restarts.
type GovernanceInteractionWorker struct {
	DB            *sql.DB
	Graphs        *governance.GraphStore
	Roles         RoleResolver
	Prompts       governanceInteractionPromptStore
	Conversations *ConversationStore
	Orchestrator  *Orchestrator
	Governance    *GovernanceRuntime
	PollInterval  time.Duration
	LeaseDuration time.Duration
	MaxAttempts   int
}

type interactionDelivery struct {
	ID, Type, ProcessID, RelatedID, SenderID, RecipientID, Title, Body string
	Payload                                                            []byte
	OrganizationGraphID, PolicyGraphID                                 string
	OrganizationVersion, PolicyVersion                                 int
}

func (w *GovernanceInteractionWorker) Run(ctx context.Context) error {
	if w == nil || w.DB == nil || w.Graphs == nil || w.Roles == nil || w.Prompts == nil || w.Conversations == nil || w.Orchestrator == nil || w.Governance == nil {
		return errors.New("Governance interaction worker is not fully configured")
	}
	interval := w.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := w.ProcessOne(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("[Governance][interaction-delivery] %v", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *GovernanceInteractionWorker) ProcessOne(ctx context.Context) error {
	lease := w.LeaseDuration
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	maxAttempts := w.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 8
	}
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `
        SELECT interaction_id::text FROM public.governance_interaction_deliveries
        WHERE ((status='pending' AND available_at<=now()) OR (status='processing' AND locked_until<now()))
          AND attempts < $1
        ORDER BY available_at,created_at
        LIMIT 1 FOR UPDATE SKIP LOCKED`, maxAttempts).Scan(&id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE public.governance_interaction_deliveries
        SET status='processing',attempts=attempts+1,locked_until=now()+$2::interval,updated_at=now()
        WHERE interaction_id=$1::uuid`, id, lease.String())
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}

	item, err := w.load(ctx, id)
	if err == nil {
		if item.RelatedID != "" { // response records are terminal, never recursively dispatched
			return w.finish(ctx, id, "skipped", "", "")
		}
		err = w.deliver(ctx, item)
	}
	if err != nil {
		_, updateErr := w.DB.ExecContext(ctx, `UPDATE public.governance_interaction_deliveries
            SET status=CASE WHEN attempts >= $2 THEN 'failed' ELSE 'pending' END,
                available_at=now()+LEAST(interval '15 minutes', interval '5 seconds' * power(2,LEAST(attempts,8))),
                locked_until=NULL,last_error=LEFT($3,4000),updated_at=now()
            WHERE interaction_id=$1::uuid`, id, maxAttempts, err.Error())
		if updateErr != nil {
			return fmt.Errorf("delivery failed (%v), and retry state update failed: %w", err, updateErr)
		}
		return err
	}
	return nil
}

func (w *GovernanceInteractionWorker) load(ctx context.Context, id string) (interactionDelivery, error) {
	var v interactionDelivery
	err := w.DB.QueryRowContext(ctx, `SELECT id::text,interaction_type,COALESCE(process_id::text,''),COALESCE(related_id::text,''),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version FROM public.governance_interactions WHERE id=$1::uuid`, id).
		Scan(&v.ID, &v.Type, &v.ProcessID, &v.RelatedID, &v.SenderID, &v.RecipientID, &v.Title, &v.Body, &v.Payload, &v.OrganizationGraphID, &v.OrganizationVersion, &v.PolicyGraphID, &v.PolicyVersion)
	return v, err
}

func (w *GovernanceInteractionWorker) deliver(ctx context.Context, item interactionDelivery) error {
	orgDoc, orgStatus, err := w.Graphs.Get(ctx, governance.GraphOrganization, item.OrganizationGraphID, item.OrganizationVersion)
	if err != nil {
		return fmt.Errorf("load pinned Organization: %w", err)
	}
	if orgStatus != "published" {
		return errors.New("pinned Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return err
	}
	resource := "interaction." + item.ID
	if item.ProcessID != "" {
		resource = "process." + item.ProcessID
	}
	principal, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, item.RecipientID, resource)
	if err != nil {
		return fmt.Errorf("resolve recipient principal: %w", err)
	}
	if len(principal.Roles) != 1 {
		return fmt.Errorf("recipient %q must have exactly one active role; found %d", item.RecipientID, len(principal.Roles))
	}
	role, err := w.Roles.ResolveRole(ctx, principal.Roles[0], "")
	if err != nil {
		return fmt.Errorf("resolve recipient AI role: %w", err)
	}
	rolePrompt, err := w.Prompts.GovernanceRoleContext(role)
	if err != nil {
		return err
	}
	contract, err := w.Prompts.GovernanceExecutionContract()
	if err != nil {
		return err
	}
	conversation, err := w.Conversations.CreateGovernanceExecution(ctx, "local-user", string(role.ID), "interaction:"+item.ID)
	if err != nil {
		return err
	}
	// If a previous attempt persisted the model answer but crashed before
	// creating the response interaction, reuse that answer rather than calling
	// the model again.
	var answer string
	err = w.DB.QueryRowContext(ctx, `SELECT content FROM public.ai_conversation_messages WHERE conversation_id=$1::uuid AND metadata->>'idempotency_key'=$2`, conversation.ID, "governance-interaction-result:"+item.ID).Scan(&answer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	input, _ := json.Marshal(map[string]any{"kind": "governance_inter_role_interaction", "interaction_id": item.ID, "type": item.Type, "from": item.SenderID, "title": item.Title, "body": item.Body, "payload": json.RawMessage(item.Payload), "process_id": item.ProcessID, "instruction": "Ответь отправителю по существу. Используй Governance-инструменты, если нужна дополнительная координация. Не утверждай и не завершай чужие назначения."})
	if _, err = w.Conversations.AppendOnce(ctx, conversation.ID, "user", string(input), "governance-interaction-input:"+item.ID, map[string]any{"kind": "governance_interaction", "interaction_id": item.ID}); err != nil {
		return err
	}
	history, err := w.Conversations.History(ctx, conversation.ID, 100)
	if err != nil {
		return err
	}
	messages := []Message{{Role: "system", Content: strings.TrimSpace(rolePrompt) + "\n\n" + strings.TrimSpace(contract)}}
	messages = append(messages, history...)
	if strings.TrimSpace(answer) == "" {
		executionCtx := WithGovernanceActor(ctx, item.RecipientID)
		result, runErr := w.Orchestrator.ChatWithDecisionAndEmbeddingForRole(executionCtx, "local-user", role.ID, messages, Decision{}, nil, "", conversation.ID, 0)
		if runErr != nil {
			return fmt.Errorf("execute interaction as %s: %w", role.ID, runErr)
		}
		answer = strings.TrimSpace(result.Answer)
		if answer == "" {
			return errors.New("recipient returned an empty answer")
		}
		if _, err = w.Conversations.AppendOnce(ctx, conversation.ID, "assistant", answer, "governance-interaction-result:"+item.ID, map[string]any{"kind": "governance_interaction_result", "interaction_id": item.ID, "model": result.Model}); err != nil {
			return err
		}
	}
	// Any linked message, recommendation, or report is already the durable
	// response. The unique index intentionally covers all response types.
	var linkedReplyID, linkedReplyBody string
	linkedReplyErr := w.DB.QueryRowContext(ctx, `
		SELECT id::text,body
		FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id=$2 AND recipient_id=$3
		  AND interaction_type IN ('message','recommendation','report')
		ORDER BY CASE interaction_type WHEN 'report' THEN 0 WHEN 'recommendation' THEN 1 ELSE 2 END,
		         created_at DESC,id DESC
		LIMIT 1`, item.ID, item.RecipientID, item.SenderID).Scan(&linkedReplyID, &linkedReplyBody)
	if linkedReplyErr != nil && !errors.Is(linkedReplyErr, sql.ErrNoRows) {
		return linkedReplyErr
	}
	if errors.Is(linkedReplyErr, sql.ErrNoRows) {
		raw, marshalErr := json.Marshal(governanceToolArgs{Operation: "submit_report", RecipientID: item.SenderID, Title: "Ответ: " + item.Title, Body: answer, ProcessID: item.ProcessID, RelatedID: item.ID})
		if marshalErr != nil {
			return fmt.Errorf("marshal linked Governance report: %w", marshalErr)
		}
		responseCtx := WithGovernanceActor(ctx, item.RecipientID)
		if _, err = w.Governance.Execute(responseCtx, role.ID, string(raw)); err != nil {
			// A concurrent worker may have persisted the reply after our SELECT.
			// Treat the unique-index conflict as success only if that reply exists.
			var concurrentReplyID string
			lookupErr := w.DB.QueryRowContext(ctx, `
				SELECT id::text FROM public.governance_interactions
				WHERE related_id=$1::uuid AND sender_id=$2 AND recipient_id=$3
				  AND interaction_type IN ('message','recommendation','report')
				LIMIT 1`, item.ID, item.RecipientID, item.SenderID).Scan(&concurrentReplyID)
			if lookupErr != nil {
				return fmt.Errorf("persist policy-authorized response: %w (checking concurrent reply: %v)", err, lookupErr)
			}
		}
	}
	if item.Type == "request" || item.Type == "consultation" {
		if err := w.resumeInitiator(ctx, item); err != nil {
			return fmt.Errorf("resume initiating Governance assignment: %w", err)
		}
	}
	return w.finish(ctx, item.ID, "delivered", conversation.ID, "")
}

func (w *GovernanceInteractionWorker) finish(ctx context.Context, id, status, conversationID, lastError string) error {
	_, err := w.DB.ExecContext(ctx, `UPDATE public.governance_interaction_deliveries SET status=$2,conversation_id=NULLIF($3,'')::uuid,locked_until=NULL,last_error=$4,updated_at=now() WHERE interaction_id=$1::uuid`, id, status, conversationID, lastError)
	return err
}

// resumeInitiator appends the linked response to the original assignment's
// persistent conversation and starts a fresh dispatch cycle. The assignment
// itself remains immutable and is never approved or completed here.
func (w *GovernanceInteractionWorker) resumeInitiator(ctx context.Context, request interactionDelivery) error {
	if request.ProcessID == "" {
		return nil
	}
	var assignmentID, executionID, conversationID string
	err := w.DB.QueryRowContext(ctx, `
		SELECT a.id::text,d.execution_id::text,c.id::text
		FROM public.governance_assignments a
		JOIN public.governance_assignment_dispatch d ON d.assignment_id=a.id
		JOIN public.ai_conversations c ON c.state->'governance_assignment'->>'assignment_id'=a.id::text
		WHERE a.process_id=$1::uuid AND a.assigned_to=$2
		  AND a.status IN ('assigned','accepted') AND a.started_at IS NOT NULL
		  AND d.status='execution_started'
		ORDER BY a.created_at DESC LIMIT 1`, request.ProcessID, request.SenderID).
		Scan(&assignmentID, &executionID, &conversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var replyID, replyBody, replyTitle string
	err = w.DB.QueryRowContext(ctx, `SELECT id::text,body,title FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id=$2 AND recipient_id=$3
		  AND interaction_type IN ('message','recommendation','report')
		ORDER BY CASE interaction_type WHEN 'report' THEN 0 WHEN 'recommendation' THEN 1 ELSE 2 END,
		         created_at DESC,id DESC LIMIT 1`, request.ID, request.RecipientID, request.SenderID).
		Scan(&replyID, &replyBody, &replyTitle)
	if err != nil {
		return err
	}
	input, _ := json.Marshal(map[string]any{"kind": "governance_interaction_reply", "interaction_id": replyID, "request_id": request.ID, "title": replyTitle, "from": request.RecipientID, "body": replyBody, "instruction": "Продолжи исходное назначение с учётом полученного ответа. Не считай ответ утверждением назначения и не утверждай собственное назначение."})
	if _, err = w.Conversations.AppendOnce(ctx, conversationID, "user", string(input), "governance-interaction-resume:"+replyID, map[string]any{"kind": "governance_interaction_resume", "interaction_id": replyID, "assignment_id": assignmentID}); err != nil {
		return err
	}
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var newExecutionID string
	err = tx.QueryRowContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET execution_id=gen_random_uuid(),status='pending',attempts=0,available_at=now(),locked_until=NULL,last_error=NULL,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='execution_started'
		RETURNING execution_id::text`, assignmentID, executionID).Scan(&newExecutionID)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	eventPayload, marshalErr := json.Marshal(map[string]any{"interaction_id": request.ID, "reply_id": replyID, "previous_execution_id": executionID})
	if marshalErr != nil {
		return marshalErr
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		VALUES($1::uuid,$2::uuid,'dispatch_resumed_after_interaction',$3::jsonb)`, assignmentID, newExecutionID, string(eventPayload))
	if err != nil {
		return err
	}
	return tx.Commit()
}
