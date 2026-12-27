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
	"github.com/sisflow/learning-module/notifications"
)

// interdepartmentalHeadPair is derived from the pinned Organization Graph. It
// deliberately does not maintain a list of department IDs or role names.
func (g *GovernanceRuntime) interdepartmentalHeadPair(ctx context.Context, graphID string, version int, senderID, recipientID string) (bool, error) {
	doc, status, err := g.Store.Get(ctx, governance.GraphOrganization, graphID, version)
	if err != nil {
		return false, err
	}
	if status != "published" {
		return false, fmt.Errorf("Organization Graph %s@%d is not published", graphID, version)
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(doc.Definition, &org); err != nil {
		return false, fmt.Errorf("decode Organization Graph: %w", err)
	}
	return isInterdepartmentalDepartmentHeadPair(org, senderID, recipientID), nil
}

func isInterdepartmentalDepartmentHeadPair(org governance.OrganizationGraph, senderID, recipientID string) bool {
	senderDepartment, recipientDepartment := "", ""
	for _, department := range org.Departments {
		if department.Status != "active" {
			continue
		}
		if department.HeadParticipantID == senderID {
			senderDepartment = department.ID
		}
		if department.HeadParticipantID == recipientID {
			recipientDepartment = department.ID
		}
	}
	return senderDepartment != "" && recipientDepartment != "" && senderDepartment != recipientDepartment
}

func parseGovernanceRequestDueAt(raw string, now time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fmt.Errorf("due_at is required for a request between department heads")
	}
	dueAt, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("due_at must be an ISO 8601 timestamp with timezone (RFC3339): %w", err)
	}
	if !dueAt.After(now) {
		return time.Time{}, fmt.Errorf("due_at must be in the future")
	}
	return dueAt, nil
}

func enqueueGovernanceRequestEventTx(ctx context.Context, store *governance.GraphStore, tx *sql.Tx, eventID, eventType, userKey, requestID, title, dueAt string) error {
	if store == nil || store.PolicyOutbox == nil {
		return nil
	}
	return store.PolicyOutbox.EnqueueTx(ctx, tx, notifications.PolicyEvent{
		ID: eventID, Type: eventType, UserKey: "local-user",
		Payload: map[string]any{"request_id": requestID, "title": title, "due_at": dueAt, "target_participant_id": userKey, "resource_type": "governance_interaction_request", "resource_id": requestID},
	})
}

func (w *GovernanceInteractionWorker) markRequestInProgress(ctx context.Context, item governanceInteraction) error {
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var dueAt time.Time
	err = tx.QueryRowContext(ctx, `UPDATE public.governance_interaction_requests
		SET status='in_progress', reviewed_at=COALESCE(reviewed_at,now()), updated_at=now()
		WHERE interaction_id=$1::uuid AND status IN ('open','accepted')
		RETURNING due_at`, item.ID).Scan(&dueAt)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_request_events(interaction_id,event_type,actor_id,payload)
		VALUES($1::uuid,'reviewed',$2,jsonb_build_object('due_at',$3::text)) ON CONFLICT DO NOTHING`, item.ID, item.To, dueAt.Format(time.RFC3339)); err != nil {
		return err
	}
	if err = enqueueGovernanceRequestEventTx(ctx, w.Governance.Store, tx,
		"governance-request-reviewed:"+item.ID, "governance_request_reviewed", item.From, item.ID, item.Title, dueAt.Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

func (w *GovernanceInteractionWorker) completeInterdepartmentalRequest(ctx context.Context, original governanceInteraction, responseID string) error {
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var dueAt time.Time
	err = tx.QueryRowContext(ctx, `UPDATE public.governance_interaction_requests
		SET status='responded', responded_at=COALESCE(responded_at,now()), response_interaction_id=COALESCE(response_interaction_id,$2::uuid), updated_at=now()
		WHERE interaction_id=$1::uuid AND status IN ('open','accepted','in_progress','overdue','escalated')
		RETURNING due_at`, original.ID, responseID).Scan(&dueAt)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_request_events(interaction_id,event_type,actor_id,payload)
		VALUES($1::uuid,'responded',$2,jsonb_build_object('response_interaction_id',$3::text)) ON CONFLICT DO NOTHING`, original.ID, original.To, responseID); err != nil {
		return err
	}
	if err = enqueueGovernanceRequestEventTx(ctx, w.Governance.Store, tx,
		"governance-request-answered:"+original.ID, "governance_request_answered", original.From, original.ID, original.Title, dueAt.Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// GovernanceInteractionDeadlineWorker performs idempotent deadline transitions.
// It escalates facts to Owner; it never applies sanctions or changes authority.
type GovernanceInteractionDeadlineWorker struct {
	DB         *sql.DB
	Governance *GovernanceRuntime
}

func NewGovernanceInteractionDeadlineWorker(db *sql.DB, runtime *GovernanceRuntime) *GovernanceInteractionDeadlineWorker {
	return &GovernanceInteractionDeadlineWorker{DB: db, Governance: runtime}
}

func (w *GovernanceInteractionDeadlineWorker) Run(ctx context.Context, interval time.Duration) error {
	if w == nil || w.DB == nil || w.Governance == nil || w.Governance.Store == nil {
		return fmt.Errorf("Governance interaction deadline worker is not configured")
	}
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := w.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
			// The server owns worker supervision; a failed batch is retried next tick.
			logGovernanceRequestDeadlineError(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *GovernanceInteractionDeadlineWorker) ProcessOnce(ctx context.Context) error {
	rows, err := w.DB.QueryContext(ctx, `SELECT r.interaction_id::text, i.sender_id, i.recipient_id, i.title,
		i.organization_graph_id, i.organization_version, i.policy_graph_id, i.policy_version, r.due_at
		FROM public.governance_interaction_requests r
		JOIN public.governance_interactions i ON i.id=r.interaction_id
		WHERE r.status IN ('open','accepted','in_progress') AND r.due_at<=now()
		ORDER BY r.due_at, r.interaction_id LIMIT 100`)
	if err != nil {
		return err
	}
	type overdueRequest struct {
		id, sender, recipient, title, graphID, policyGraphID string
		version, policyVersion                               int
		dueAt                                                time.Time
	}
	var pending []overdueRequest
	for rows.Next() {
		var item overdueRequest
		if err := rows.Scan(&item.id, &item.sender, &item.recipient, &item.title, &item.graphID, &item.version, &item.policyGraphID, &item.policyVersion, &item.dueAt); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	var firstErr error
	for _, item := range pending {
		if err := w.escalateOne(ctx, item.id, item.sender, item.recipient, item.title, item.graphID, item.version, item.policyGraphID, item.policyVersion, item.dueAt); err != nil && firstErr == nil {
			// Do not let one request pinned to an older Policy Graph (which may
			// not contain this operation) starve later requests pinned to a
			// version that explicitly authorizes deadline escalation.
			firstErr = err
		}
	}
	return firstErr
}

func (w *GovernanceInteractionDeadlineWorker) escalateOne(ctx context.Context, id, sender, recipient, title, graphID string, version int, policyGraphID string, policyVersion int, dueAt time.Time) error {
	doc, status, err := w.Governance.Store.Get(ctx, governance.GraphOrganization, graphID, version)
	if err != nil {
		return err
	}
	if status != "published" {
		return fmt.Errorf("request %s pinned Organization Graph is not published", id)
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(doc.Definition, &org); err != nil {
		return err
	}
	ownerID := ""
	for _, assignment := range org.RoleAssignments {
		if assignment.Status == "active" && assignment.RoleID == "owner" {
			ownerID = assignment.ParticipantID
			break
		}
	}
	if ownerID == "" {
		return fmt.Errorf("cannot escalate request %s: Owner participant is not assigned in pinned Organization Graph", id)
	}
	if strings.TrimSpace(policyGraphID) == "" || policyVersion < 1 {
		return fmt.Errorf("cannot escalate request %s: pinned Policy Graph is incomplete", id)
	}
	if w.Governance.Store.RegistryAuthorizer == nil {
		return fmt.Errorf("cannot escalate request %s: Governance Registry AuthorizationService is unavailable", id)
	}
	requestID := fmt.Sprintf("governance-deadline-escalation:%s:%d:%d", id, time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
	decision, authErr := w.Governance.Store.RegistryAuthorizer.AuthorizeGovernanceOperation(ctx, governance.GovernanceRegistryAuthorizationRequest{
		ActorID:    governanceDeadlineWorkerPrincipal,
		Operation:  "governance.request.deadline_escalate",
		Resource:   "interaction.*",
		TargetID:   ownerID,
		RequestID:  requestID,
		Process:    governance.Process{OrganizationGraphID: graphID, OrganizationVersion: version, PolicyGraphID: policyGraphID, PolicyVersion: policyVersion},
		Attributes: map[string]any{"request_id": id, "request_due_at": dueAt.Format(time.RFC3339), "escalation_target": "owner"},
	})
	if err := governanceRegistryEnforcementError(decision, authErr); err != nil {
		return fmt.Errorf("cannot escalate request %s: Registry authorization failed closed: %w", id, err)
	}
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE public.governance_interaction_requests
		SET status='escalated', overdue_at=COALESCE(overdue_at,now()), escalated_at=COALESCE(escalated_at,now()), updated_at=now()
		WHERE interaction_id=$1::uuid AND status IN ('open','accepted','in_progress') AND due_at<=now()`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return tx.Commit()
	}
	payload := map[string]any{"due_at": dueAt.Format(time.RFC3339), "recipient_id": recipient, "owner_id": ownerID, "title": title, "resource_type": "governance_interaction_request", "resource_id": id, "authorization_request_id": requestID, "authorization_audit_id": decision.AuditID, "organization_graph_id": graphID, "organization_version": version, "policy_graph_id": policyGraphID, "policy_version": policyVersion}
	encoded, _ := json.Marshal(payload)
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_request_events(interaction_id,event_type,actor_id,payload) VALUES($1::uuid,'overdue',$3,$2::jsonb) ON CONFLICT DO NOTHING`, id, string(encoded), governanceDeadlineWorkerPrincipal); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_request_events(interaction_id,event_type,actor_id,payload) VALUES($1::uuid,'escalated',$3,$2::jsonb) ON CONFLICT DO NOTHING`, id, string(encoded), governanceDeadlineWorkerPrincipal); err != nil {
		return err
	}
	if err = enqueueGovernanceRequestEventTx(ctx, w.Governance.Store, tx, "governance-request-overdue:"+id, "governance_request_overdue", sender, id, title, dueAt.Format(time.RFC3339)); err != nil {
		return err
	}
	if err = enqueueGovernanceRequestEventTx(ctx, w.Governance.Store, tx, "governance-request-escalated:"+id, "governance_request_escalated", ownerID, id, title, dueAt.Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

func logGovernanceRequestDeadlineError(err error) {
	log.Printf("[Governance][requests] deadline worker iteration failed: %v", err)
}

func (g *GovernanceRuntime) declineInterdepartmentalRequest(ctx context.Context, actor string, args governanceToolArgs) (any, error) {
	requestID := strings.TrimSpace(args.InteractionID)
	reason := strings.TrimSpace(args.Reason)
	if requestID == "" || reason == "" {
		return nil, fmt.Errorf("interaction_id and reason are required to decline a request")
	}
	if len(reason) > 4000 {
		return nil, fmt.Errorf("decline reason must be at most 4000 characters")
	}
	var original governanceInteraction
	var dueAt time.Time
	err := g.Store.DB.QueryRowContext(ctx, `SELECT i.id::text,i.interaction_type,i.status,COALESCE(i.process_id::text,''),COALESCE(i.related_id::text,''),i.sender_id,i.recipient_id,i.title,i.body,i.payload,i.organization_graph_id,i.organization_version,i.policy_graph_id,i.policy_version,i.created_at,r.due_at
		FROM public.governance_interactions i JOIN public.governance_interaction_requests r ON r.interaction_id=i.id
		WHERE i.id=$1::uuid AND i.interaction_type='request' AND i.recipient_id=$2
		AND r.status IN ('open','accepted','in_progress','overdue','escalated')`, requestID, actor).Scan(
		&original.ID, &original.Type, &original.Status, &original.ProcessID, &original.RelatedID, &original.From, &original.To, &original.Title, &original.Body, &original.Payload, &original.OrganizationGraphID, &original.OrganizationVersion, &original.PolicyGraphID, &original.PolicyVersion, &original.CreatedAt, &dueAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("active interdepartmental request not found for recipient")
	}
	if err != nil {
		return nil, err
	}
	attrs := map[string]any{"interaction_type": "report", "recipient_id": original.From, "process_id": original.ProcessID, "related_id": original.ID, "request_decision": "declined"}
	if err := g.authorizeCurrentGovernanceInteraction(ctx, actor, original.From, original.ProcessID, "governance.report.submit", attrs); err != nil {
		return nil, err
	}
	declineTitle := "Мотивированный отказ: " + original.Title
	if len(declineTitle) > 240 {
		declineTitle = declineTitle[:240]
	}
	payload, _ := json.Marshal(map[string]any{"in_reply_to": original.ID, "request_decision": "declined", "reason": reason})
	tx, err := g.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var responseID string
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_interactions(interaction_type,status,process_id,related_id,sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES('report','delivered',NULLIF($1,'')::uuid,$2::uuid,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11)
		ON CONFLICT (related_id,sender_id) WHERE related_id IS NOT NULL DO NOTHING RETURNING id::text`, original.ProcessID, original.ID, actor, original.From, declineTitle, reason, string(payload), original.OrganizationGraphID, original.OrganizationVersion, original.PolicyGraphID, original.PolicyVersion).Scan(&responseID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("a response to this request already exists; inspect the request before retrying")
	}
	if err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE public.governance_interaction_requests SET status='declined',decline_reason=$2,response_interaction_id=$3::uuid,responded_at=now(),updated_at=now()
		WHERE interaction_id=$1::uuid AND status IN ('open','accepted','in_progress','overdue','escalated')`, original.ID, reason, responseID)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("request is no longer available for decline")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_request_events(interaction_id,event_type,actor_id,payload) VALUES($1::uuid,'declined',$2,jsonb_build_object('response_interaction_id',$3::text,'reason',$4::text)) ON CONFLICT DO NOTHING`, original.ID, actor, responseID, reason); err != nil {
		return nil, err
	}
	if err = enqueueGovernanceRequestEventTx(ctx, g.Store, tx, "governance-request-declined:"+original.ID, "governance_request_declined", original.From, original.ID, original.Title, dueAt.Format(time.RFC3339)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "request_id": original.ID, "status": "declined", "response_interaction_id": responseID, "reason": reason}, nil
}

func (g *GovernanceRuntime) closeInterdepartmentalRequest(ctx context.Context, actor string, args governanceToolArgs) (any, error) {
	requestID := strings.TrimSpace(args.InteractionID)
	if requestID == "" {
		return nil, fmt.Errorf("interaction_id is required")
	}
	var recipient, processID, title, status string
	var dueAt time.Time
	err := g.Store.DB.QueryRowContext(ctx, `SELECT i.recipient_id,COALESCE(i.process_id::text,''),i.title,r.due_at,r.status
		FROM public.governance_interactions i JOIN public.governance_interaction_requests r ON r.interaction_id=i.id
		WHERE i.id=$1::uuid AND i.sender_id=$2`, requestID, actor).Scan(&recipient, &processID, &title, &dueAt, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("request not found for sender")
	}
	if err != nil {
		return nil, err
	}
	if status != "responded" && status != "declined" {
		return nil, fmt.Errorf("only responded or declined requests can be closed; current status is %q", status)
	}
	attrs := map[string]any{"interaction_type": "request", "recipient_id": recipient, "process_id": processID, "related_id": requestID}
	if err := g.authorizeCurrentGovernanceInteraction(ctx, actor, recipient, "", "governance.request.close", attrs); err != nil {
		return nil, err
	}
	tx, err := g.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE public.governance_interaction_requests SET status='closed',closed_at=now(),updated_at=now() WHERE interaction_id=$1::uuid AND status IN ('responded','declined')`, requestID)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("request state changed before it could be closed")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_request_events(interaction_id,event_type,actor_id,payload) VALUES($1::uuid,'closed',$2,'{}'::jsonb) ON CONFLICT DO NOTHING`, requestID, actor); err != nil {
		return nil, err
	}
	if err = enqueueGovernanceRequestEventTx(ctx, g.Store, tx, "governance-request-closed:"+requestID, "governance_request_closed", actor, requestID, title, dueAt.Format(time.RFC3339)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "request_id": requestID, "status": "closed"}, nil
}
