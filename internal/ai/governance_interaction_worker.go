package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/sisflow/learning-module/internal/governance"
)

var ErrNoGovernanceInteraction = errors.New("no dispatchable Governance interaction")
var errGovernanceInteractionSkipped = errors.New("Governance interaction does not target an AI participant")

type governanceInteractionPromptStore interface {
	GovernanceRoleContext(RoleContext) (string, error)
	GovernanceInteractionContract() (string, error)
}

// GovernanceInteractionWorker delivers persisted interactions to active AI
// participants and records their policy-authorized replies. It deliberately
// uses the same RoleResolver, ConversationStore and Orchestrator as assignment
// execution; it does not register role-specific workers.
type GovernanceInteractionWorker struct {
	DB            *sql.DB
	Governance    *GovernanceRuntime
	Roles         RoleResolver
	Prompts       governanceInteractionPromptStore
	Conversations *ConversationStore
	Orchestrator  *Orchestrator
	Lease         time.Duration
	MaxAttempts   int
	Concurrency   int
}

func NewGovernanceInteractionWorker(db *sql.DB, runtime *GovernanceRuntime, roles RoleResolver, prompts governanceInteractionPromptStore, conversations *ConversationStore, orchestrator *Orchestrator) *GovernanceInteractionWorker {
	return &GovernanceInteractionWorker{DB: db, Governance: runtime, Roles: roles, Prompts: prompts, Conversations: conversations, Orchestrator: orchestrator, Lease: 5 * time.Minute, MaxAttempts: 8, Concurrency: 4}
}

func (w *GovernanceInteractionWorker) Run(ctx context.Context, interval time.Duration) error {
	if w == nil {
		return fmt.Errorf("Governance interaction worker is not configured")
	}
	if interval <= 0 {
		interval = 2 * time.Second
	}
	workers := w.Concurrency
	if workers < 1 || workers > 16 {
		workers = 4
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				if err := w.DispatchOnce(ctx); err != nil && !errors.Is(err, ErrNoGovernanceInteraction) && ctx.Err() == nil {
					log.Printf("[Governance][interactions] worker=%d iteration failed: %v", workerID, err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}(i + 1)
	}
	<-ctx.Done()
	wg.Wait()
	return ctx.Err()
}

func (w *GovernanceInteractionWorker) DispatchOnce(ctx context.Context) error {
	if w == nil || w.DB == nil || w.Governance == nil || w.Roles == nil || w.Prompts == nil || w.Conversations == nil || w.Orchestrator == nil {
		return fmt.Errorf("Governance interaction worker is not fully configured")
	}
	id, err := w.claim(ctx)
	if err != nil {
		return err
	}
	if id == "" {
		return ErrNoGovernanceInteraction
	}
	if err = w.process(ctx, id); err != nil {
		if errors.Is(err, errGovernanceInteractionSkipped) {
			return w.complete(ctx, id, "skipped", "recipient is not an AI agent")
		}
		if releaseErr := w.retry(ctx, id, err); releaseErr != nil {
			return fmt.Errorf("process interaction: %v; persist retry state: %w", err, releaseErr)
		}
		return err
	}
	return w.complete(ctx, id, "completed", "")
}

func (w *GovernanceInteractionWorker) claim(ctx context.Context) (string, error) {
	lease := w.Lease
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `WITH candidate AS (
		SELECT interaction_id FROM public.governance_interaction_dispatch
		WHERE status IN ('pending','processing') AND available_at<=now()
		  AND (lease_until IS NULL OR lease_until<now())
		ORDER BY created_at,interaction_id FOR UPDATE SKIP LOCKED LIMIT 1
	)
	UPDATE public.governance_interaction_dispatch d
	SET status='processing',attempts=attempts+1,lease_until=now()+($1 * interval '1 second'),updated_at=now()
	FROM candidate c WHERE d.interaction_id=c.interaction_id
	RETURNING d.interaction_id::text`, int64(lease.Seconds())).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

func (w *GovernanceInteractionWorker) process(ctx context.Context, id string) error {
	item, err := w.load(ctx, id)
	if err != nil {
		return err
	}
	if item.Type == "request" {
		if err := w.markRequestInProgress(ctx, item); err != nil {
			return fmt.Errorf("mark interdepartmental request in progress: %w", err)
		}
	}
	orgDoc, orgStatus, err := w.Governance.Store.Get(ctx, governance.GraphOrganization, item.OrganizationGraphID, item.OrganizationVersion)
	if err != nil {
		return fmt.Errorf("load interaction Organization Graph: %w", err)
	}
	_, policyStatus, err := w.Governance.Store.Get(ctx, governance.GraphPolicy, item.PolicyGraphID, item.PolicyVersion)
	if err != nil {
		return fmt.Errorf("load interaction Policy Graph: %w", err)
	}
	if orgStatus != "published" || policyStatus != "published" {
		return fmt.Errorf("interaction authority graphs are no longer published")
	}
	var org governance.OrganizationGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return fmt.Errorf("decode interaction Organization Graph: %w", err)
	}
	var participant *governance.Participant
	for i := range org.Participants {
		if org.Participants[i].ID == item.To {
			participant = &org.Participants[i]
			break
		}
	}
	if participant == nil || participant.Status != "active" {
		return fmt.Errorf("interaction recipient %q is missing or inactive in its pinned Organization Graph", item.To)
	}
	if participant.Kind != "agent" {
		return errGovernanceInteractionSkipped
	}
	principal, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, item.To, interactionResource(item.ProcessID))
	if err != nil {
		return fmt.Errorf("resolve interaction recipient: %w", err)
	}
	if len(principal.Roles) != 1 {
		return fmt.Errorf("AI participant %q must have exactly one active role; found %d", item.To, len(principal.Roles))
	}
	roleID := principal.Roles[0]
	role, err := w.Roles.ResolveRole(ctx, roleID, "")
	if err != nil {
		return fmt.Errorf("resolve recipient AI role %q: %w", roleID, err)
	}
	if string(role.ID) != roleID {
		return fmt.Errorf("role resolver returned %q for requested role %q", role.ID, roleID)
	}
	rolePrompt, err := w.Prompts.GovernanceRoleContext(role)
	if err != nil {
		return fmt.Errorf("load Governance instructions for role %q: %w", roleID, err)
	}
	contract, err := w.Prompts.GovernanceInteractionContract()
	if err != nil {
		return fmt.Errorf("load shared Governance interaction contract: %w", err)
	}
	conversation, err := w.Conversations.CreateGovernanceExecution(ctx, "local-user", roleID, "governance-interaction:"+item.ID)
	if err != nil {
		return fmt.Errorf("open persistent interaction conversation: %w", err)
	}
	input, err := json.Marshal(map[string]any{"interaction": item, "task": "Process this incoming Governance interaction as the recipient role and prepare a response to its sender."})
	if err != nil {
		return err
	}
	if _, err = w.Conversations.AppendOnce(ctx, conversation.ID, "user", string(input), "governance-interaction-input:"+item.ID, map[string]any{"kind": "governance_interaction", "interaction_id": item.ID}); err != nil {
		return fmt.Errorf("persist incoming interaction in role conversation: %w", err)
	}
	if stored, found, lookupErr := w.Conversations.GovernanceExecutionResult(ctx, conversation.ID, "interaction:"+item.ID); lookupErr != nil {
		return lookupErr
	} else if found {
		return w.persistReply(ctx, role, item, stored.Content)
	}
	history, err := w.Conversations.History(ctx, conversation.ID, 100)
	if err != nil {
		return fmt.Errorf("restore interaction conversation history: %w", err)
	}
	messages := make([]Message, 0, len(history)+1)
	messages = append(messages, Message{Role: "system", Content: strings.TrimSpace(rolePrompt) + "\n\n" + strings.TrimSpace(contract)})
	messages = append(messages, history...)
	executionCtx := WithGovernanceParticipant(ctx, item.To)
	depth := 0
	var runtimePayload map[string]any
	if len(item.Payload) > 0 && json.Unmarshal(item.Payload, &runtimePayload) == nil {
		if value, ok := runtimePayload["_governance_interaction_depth"].(float64); ok && value >= 0 {
			depth = int(value)
		}
	}
	executionCtx = WithGovernanceInteractionDepth(executionCtx, depth+1)
	result, err := w.Orchestrator.ChatWithDecisionAndEmbeddingForRole(executionCtx, "local-user", role.ID, messages, Decision{}, nil, "", conversation.ID, 0)
	if err != nil {
		return fmt.Errorf("execute incoming interaction as role %q: %w", roleID, err)
	}
	answer := strings.TrimSpace(result.Answer)
	if answer == "" {
		return fmt.Errorf("recipient role %q returned an empty interaction response", roleID)
	}
	if _, err = w.Conversations.AppendOnce(ctx, conversation.ID, "assistant", answer, "governance-execution-result:interaction:"+item.ID, map[string]any{"kind": "governance_interaction_response", "interaction_id": item.ID, "model": result.Model, "tool_calls": result.ToolCalls}); err != nil {
		return fmt.Errorf("persist interaction response: %w", err)
	}
	return w.persistReply(ctx, role, item, answer)
}

func (w *GovernanceInteractionWorker) load(ctx context.Context, id string) (governanceInteraction, error) {
	var item governanceInteraction
	err := w.DB.QueryRowContext(ctx, `SELECT id::text,interaction_type,status,COALESCE(process_id::text,''),COALESCE(related_id::text,''),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at
		FROM public.governance_interactions WHERE id=$1::uuid`, id).Scan(&item.ID, &item.Type, &item.Status, &item.ProcessID, &item.RelatedID, &item.From, &item.To, &item.Title, &item.Body, &item.Payload, &item.OrganizationGraphID, &item.OrganizationVersion, &item.PolicyGraphID, &item.PolicyVersion, &item.CreatedAt)
	if err != nil {
		return governanceInteraction{}, fmt.Errorf("load Governance interaction %s: %w", id, err)
	}
	return item, nil
}

func (w *GovernanceInteractionWorker) persistReply(ctx context.Context, role RoleContext, original governanceInteraction, answer string) error {
	answer = strings.TrimSpace(answer)
	if len(answer) > 20000 {
		return fmt.Errorf("interaction response exceeds 20000 characters")
	}
	actor := original.To
	command, kind := "governance.message.send", "message"
	if original.Type == "request" || original.Type == "consultation" {
		command, kind = "governance.report.submit", "report"
	}
	if err := w.Governance.requireRoleGovernancePermission(ctx, role.ID, command); err != nil {
		return err
	}
	orgDoc, orgStatus, err := w.Governance.Store.Get(ctx, governance.GraphOrganization, original.OrganizationGraphID, original.OrganizationVersion)
	if err != nil {
		return err
	}
	policyDoc, policyStatus, err := w.Governance.Store.Get(ctx, governance.GraphPolicy, original.PolicyGraphID, original.PolicyVersion)
	if err != nil {
		return err
	}
	if orgStatus != "published" || policyStatus != "published" {
		return fmt.Errorf("cannot reply: pinned Organization/Policy Graph is not published")
	}
	var org governance.OrganizationGraph
	var policy governance.PolicyGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return err
	}
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return err
	}
	attrs := map[string]any{"interaction_type": kind, "recipient_id": original.From, "process_id": original.ProcessID, "related_id": original.ID}
	resource := interactionResource(original.ProcessID)
	decision := (governance.AuthorityEngine{}).AuthorizeForRecipient(org, policy, actor, original.From, command, resource, attrs)
	if !decision.Decision.Allowed {
		return fmt.Errorf("Governance interaction reply denied: %s", decision.Decision.Reason)
	}
	if err := w.Governance.Store.AuthorizeIAC(ctx, governance.IACAccessRequest{
		SubjectID: actor, OperationID: command, ObjectType: "governance_interaction", ObjectID: "runtime",
		Resource: resource, TargetSubjectID: original.From, Attributes: attrs,
		OrganizationGraphID: original.OrganizationGraphID, OrganizationVersion: original.OrganizationVersion,
		PolicyGraphID: original.PolicyGraphID, PolicyVersion: original.PolicyVersion,
	}); err != nil {
		return err
	}
	// A previous attempt may already have persisted any supported reply type.
	// Reuse that durable reply instead of trying to create a second response
	// (the partial unique index remains the final concurrency guard).
	var existingReplyID string
	existingReplyErr := w.DB.QueryRowContext(ctx, `
		SELECT id::text FROM public.governance_interactions
		WHERE related_id=$1::uuid AND sender_id=$2 AND recipient_id=$3
		  AND interaction_type IN ('message','recommendation','report')
		ORDER BY CASE interaction_type WHEN 'report' THEN 0 WHEN 'recommendation' THEN 1 ELSE 2 END,
		         created_at DESC,id DESC
		LIMIT 1`, original.ID, actor, original.From).Scan(&existingReplyID)
	if existingReplyErr == nil {
		return w.completeInterdepartmentalRequest(ctx, original, existingReplyID)
	}
	if !errors.Is(existingReplyErr, sql.ErrNoRows) {
		return fmt.Errorf("check existing Governance interaction reply: %w", existingReplyErr)
	}
	title := "Ответ: " + original.Title
	if len(title) > 240 {
		title = title[:240]
	}
	payload, _ := json.Marshal(map[string]any{"in_reply_to": original.ID, "response_to_type": original.Type})
	var responseID string
	err = w.DB.QueryRowContext(ctx, `INSERT INTO public.governance_interactions
		(interaction_type,status,process_id,related_id,sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES($1,'delivered',NULLIF($2,'')::uuid,$3::uuid,$4,$5,$6,$7,$8::jsonb,$9,$10,$11,$12)
		ON CONFLICT (related_id,sender_id) WHERE related_id IS NOT NULL DO NOTHING
		RETURNING id::text`,
		kind, original.ProcessID, original.ID, actor, original.From, title, answer, string(payload), original.OrganizationGraphID, original.OrganizationVersion, original.PolicyGraphID, original.PolicyVersion).Scan(&responseID)
	if errors.Is(err, sql.ErrNoRows) {
		err = w.DB.QueryRowContext(ctx, `SELECT id::text FROM public.governance_interactions WHERE related_id=$1::uuid AND sender_id=$2`, original.ID, actor).Scan(&responseID)
	}
	if err != nil {
		return fmt.Errorf("persist Governance interaction reply: %w", err)
	}
	return w.completeInterdepartmentalRequest(ctx, original, responseID)
}

func interactionResource(processID string) string {
	if strings.TrimSpace(processID) != "" {
		return "process." + strings.TrimSpace(processID)
	}
	return "interaction.*"
}

func (w *GovernanceInteractionWorker) complete(ctx context.Context, id, status, message string) error {
	_, err := w.DB.ExecContext(ctx, `UPDATE public.governance_interaction_dispatch
		SET status=$2,last_error=NULLIF($3,''),lease_until=NULL,completed_at=CASE WHEN $2 IN ('completed','skipped') THEN now() ELSE NULL END,updated_at=now()
		WHERE interaction_id=$1::uuid`, id, status, message)
	return err
}

func (w *GovernanceInteractionWorker) retry(ctx context.Context, id string, cause error) error {
	max := w.MaxAttempts
	if max < 1 {
		max = 8
	}
	attempts, err := w.currentAttemptForRetry(ctx, id)
	if err != nil {
		return fmt.Errorf("load interaction retry attempt: %w", err)
	}
	delay := governanceInteractionRetryDelay(attempts)
	_, err = w.DB.ExecContext(ctx, `UPDATE public.governance_interaction_dispatch
		SET status=CASE WHEN attempts >= $2 THEN 'failed' ELSE 'pending' END,
		    available_at=CASE WHEN attempts >= $2 THEN available_at ELSE now()+($4 * interval '1 second') END,
		    lease_until=NULL,last_error=LEFT($3,2000),updated_at=now()
		WHERE interaction_id=$1::uuid`, id, max, cause.Error(), int64(delay.Seconds()))
	return err
}

// Attempts is incremented when the queue row is claimed. The first failed
// delivery therefore schedules its retry after 10 seconds (5s * 2^1).
func governanceInteractionRetryDelay(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	delay := 5 * time.Second * time.Duration(1<<min(attempts, 8))
	if delay > 15*time.Minute {
		return 15 * time.Minute
	}
	return delay
}

func (w *GovernanceInteractionWorker) currentAttemptForRetry(ctx context.Context, id string) (int, error) {
	var attempts int
	err := w.DB.QueryRowContext(ctx, `SELECT attempts FROM public.governance_interaction_dispatch WHERE interaction_id=$1::uuid`, id).Scan(&attempts)
	return attempts, err
}
