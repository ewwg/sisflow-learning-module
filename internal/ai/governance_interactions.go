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

type governanceInteraction struct {
	ID                  string          `json:"id"`
	Type                string          `json:"type"`
	Status              string          `json:"status"`
	ProcessID           string          `json:"process_id,omitempty"`
	RelatedID           string          `json:"related_id,omitempty"`
	From                string          `json:"from"`
	To                  string          `json:"to"`
	Title               string          `json:"title"`
	Body                string          `json:"body"`
	Payload             json.RawMessage `json:"payload,omitempty"`
	OrganizationGraphID string          `json:"organization_graph_id"`
	OrganizationVersion int             `json:"organization_version"`
	PolicyGraphID       string          `json:"policy_graph_id"`
	PolicyVersion       int             `json:"policy_version"`
	CreatedAt           time.Time       `json:"created_at"`
}

func (g *GovernanceRuntime) interactionAuthority(ctx context.Context, actor, recipient, processID, command string, attrs map[string]any) (string, int, string, int, error) {
	var orgRef, policyRef governance.GraphReference
	resource := "interaction.*"
	if strings.TrimSpace(processID) != "" {
		p, err := g.Store.GetProcess(ctx, processID)
		if err != nil {
			return "", 0, "", 0, err
		}
		if p.OrganizationGraphID == "" || p.PolicyGraphID == "" || p.OrganizationVersion < 1 || p.PolicyVersion < 1 {
			return "", 0, "", 0, fmt.Errorf("process has no pinned Organization/Policy graphs")
		}
		orgRef = governance.GraphReference{GraphID: p.OrganizationGraphID, Version: p.OrganizationVersion}
		policyRef = governance.GraphReference{GraphID: p.PolicyGraphID, Version: p.PolicyVersion}
		resource = "process." + p.ID
	} else {
		if err := g.Selection.Validate(); err != nil {
			return "", 0, "", 0, fmt.Errorf("active Governance graph selection is invalid: %w", err)
		}
		orgRef, policyRef = g.Selection.Organization, g.Selection.Policy
	}
	orgDoc, orgStatus, err := g.Store.Get(ctx, governance.GraphOrganization, orgRef.GraphID, orgRef.Version)
	if err != nil {
		return "", 0, "", 0, err
	}
	policyDoc, policyStatus, err := g.Store.Get(ctx, governance.GraphPolicy, policyRef.GraphID, policyRef.Version)
	if err != nil {
		return "", 0, "", 0, err
	}
	if orgStatus != "published" || policyStatus != "published" {
		return "", 0, "", 0, fmt.Errorf("interaction authority graphs must be published")
	}
	var org governance.OrganizationGraph
	var policy governance.PolicyGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return "", 0, "", 0, err
	}
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return "", 0, "", 0, err
	}
	if _, recipientErr := (governance.AuthorityEngine{}).ResolvePrincipal(org, recipient, resource); recipientErr != nil {
		validRecipients := activeGovernanceInteractionRecipients(org, resource)
		return "", 0, "", 0, fmt.Errorf(
			"recipient_id %q is not an active participant with a role in pinned Organization Graph %s@v%d: %v; valid participant IDs: %s",
			recipient, orgRef.GraphID, orgRef.Version, recipientErr, strings.Join(validRecipients, ", "),
		)
	}
	log.Printf(
		"governance interaction authorization: actor=%q recipient=%q command=%q resource=%q process_id=%q org=%s@%d policy=%s@%d",
		actor,
		recipient,
		command,
		resource,
		processID,
		orgRef.GraphID,
		orgRef.Version,
		policyRef.GraphID,
		policyRef.Version,
	)

	log.Printf(
		"DEBUG organization decoded: graph=%s@%d participants=%+v recipient=%q",
		orgRef.GraphID,
		orgRef.Version,
		org.Participants,
		recipient,
	)

	decision := (governance.AuthorityEngine{}).AuthorizeForRecipient(org, policy, actor, recipient, command, resource, attrs)
	if !decision.Decision.Allowed {
		return "", 0, "", 0, fmt.Errorf("Governance interaction denied: %s", decision.Decision.Reason)
	}
	if err := g.Store.AuthorizeIAC(ctx, governance.IACAccessRequest{
		SubjectID: actor, OperationID: command, ObjectType: "governance_interaction", ObjectID: "runtime",
		Resource: resource, TargetSubjectID: recipient, Attributes: attrs,
		OrganizationGraphID: orgRef.GraphID, OrganizationVersion: orgRef.Version,
		PolicyGraphID: policyRef.GraphID, PolicyVersion: policyRef.Version,
	}); err != nil {
		return "", 0, "", 0, err
	}
	return orgRef.GraphID, orgRef.Version, policyRef.GraphID, policyRef.Version, nil
}

func activeGovernanceInteractionRecipients(org governance.OrganizationGraph, resource string) []string {
	ids := make([]string, 0, len(org.Participants))
	for _, participant := range org.Participants {
		if participant.Status != "active" {
			continue
		}
		if _, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, participant.ID, resource); err == nil {
			ids = append(ids, participant.ID)
		}
	}
	return ids
}

func (g *GovernanceRuntime) createInteraction(ctx context.Context, actor string, args governanceToolArgs, kind, command string) (any, error) {
	recipient := strings.TrimSpace(args.RecipientID)
	title := strings.TrimSpace(args.Title)
	body := strings.TrimSpace(args.Body)
	if recipient == "" || title == "" || body == "" {
		return nil, fmt.Errorf("recipient_id, title and body are required")
	}
	if len(title) > 240 || len(body) > 20000 {
		return nil, fmt.Errorf("title must be at most 240 characters and body at most 20000 characters")
	}
	attrs := map[string]any{"interaction_type": kind, "recipient_id": recipient, "process_id": strings.TrimSpace(args.ProcessID)}
	if relatedID := strings.TrimSpace(args.RelatedID); relatedID != "" {
		var otherParty string
		var relatedProcess sql.NullString
		checkErr := g.Store.DB.QueryRowContext(ctx, `SELECT CASE WHEN sender_id=$2 THEN recipient_id ELSE sender_id END, process_id::text
			FROM public.governance_interactions WHERE id=$1::uuid AND (sender_id=$2 OR recipient_id=$2)`, relatedID, actor).Scan(&otherParty, &relatedProcess)
		if errors.Is(checkErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("related interaction not found or access denied")
		}
		if checkErr != nil {
			return nil, checkErr
		}
		if otherParty != recipient {
			return nil, fmt.Errorf("related interaction must belong to the same participant pair")
		}
		currentProcess := strings.TrimSpace(args.ProcessID)
		previousProcess := ""
		if relatedProcess.Valid {
			previousProcess = relatedProcess.String
		}
		if currentProcess == "" && previousProcess != "" {
			args.ProcessID = previousProcess
			attrs["process_id"] = previousProcess
		} else if previousProcess != currentProcess {
			return nil, fmt.Errorf("related interaction belongs to another process")
		}
	}
	orgID, orgVersion, policyID, policyVersion, err := g.interactionAuthority(ctx, actor, recipient, args.ProcessID, command, attrs)
	if err != nil {
		return nil, err
	}
	interdepartmentalRequest := false
	var requestDueAt time.Time
	if kind == "request" {
		interdepartmentalRequest, err = g.interdepartmentalHeadPair(ctx, orgID, orgVersion, actor, recipient)
		if err != nil {
			return nil, err
		}
		if interdepartmentalRequest {
			requestDueAt, err = parseGovernanceRequestDueAt(args.DueAt, time.Now())
			if err != nil {
				return nil, err
			}
		} else if strings.TrimSpace(args.DueAt) != "" {
			requestDueAt, err = time.Parse(time.RFC3339, strings.TrimSpace(args.DueAt))
			if err != nil {
				return nil, fmt.Errorf("due_at must be an ISO 8601 timestamp with timezone (RFC3339): %w", err)
			}
		}
	}
	payloadValues := map[string]any{}
	for key, value := range args.Payload {
		if key != "_governance_interaction_depth" {
			payloadValues[key] = value
		}
	}
	if depth, ok := ctx.Value(governanceInteractionDepthContextKey{}).(int); ok {
		payloadValues["_governance_interaction_depth"] = depth
	}
	payload, _ := json.Marshal(payloadValues)
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	var item governanceInteraction
	tx, err := g.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_interactions
		(interaction_type,status,process_id,related_id,sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9::jsonb,$10,$11,$12,$13)
		RETURNING id::text,interaction_type,status,COALESCE(process_id::text,''),COALESCE(related_id::text,''),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at`,
		kind, interactionInitialStatus(kind), strings.TrimSpace(args.ProcessID), strings.TrimSpace(args.RelatedID), actor, recipient, title, body, string(payload), orgID, orgVersion, policyID, policyVersion).
		Scan(&item.ID, &item.Type, &item.Status, &item.ProcessID, &item.RelatedID, &item.From, &item.To, &item.Title, &item.Body, &item.Payload, &item.OrganizationGraphID, &item.OrganizationVersion, &item.PolicyGraphID, &item.PolicyVersion, &item.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("persist Governance %s: %w", kind, err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_dispatch(interaction_id) VALUES($1::uuid) ON CONFLICT DO NOTHING`, item.ID); err != nil {
		return nil, fmt.Errorf("enqueue Governance %s: %w", kind, err)
	}
	if interdepartmentalRequest {
		dueText := requestDueAt.Format(time.RFC3339)
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_requests(interaction_id,due_at,status) VALUES($1::uuid,$2,'open')`, item.ID, requestDueAt); err != nil {
			return nil, fmt.Errorf("create interdepartmental request lifecycle: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_request_events(interaction_id,event_type,actor_id,payload) VALUES($1::uuid,'created',$2,jsonb_build_object('due_at',$3::text,'recipient_id',$4::text))`, item.ID, actor, dueText, recipient); err != nil {
			return nil, fmt.Errorf("record interdepartmental request creation: %w", err)
		}
		if err = enqueueGovernanceRequestEventTx(ctx, g.Store, tx, "governance-request-received:"+item.ID, "governance_request_received", recipient, item.ID, title, dueText); err != nil {
			return nil, fmt.Errorf("enqueue interdepartmental request notification: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit Governance %s: %w", kind, err)
	}
	result := map[string]any{"interaction": item, "actor_id": actor}
	if interdepartmentalRequest {
		result["request_lifecycle"] = map[string]any{"status": "open", "due_at": requestDueAt.Format(time.RFC3339), "review_required": true}
	}
	if kind == "request" || kind == "consultation" {
		aiRecipient, recipientErr := g.isAIInteractionRecipient(ctx, orgID, orgVersion, recipient)
		if recipientErr != nil {
			return nil, recipientErr
		}
		if !aiRecipient {
			result["response_pending"] = true
		} else if depth, _ := ctx.Value(governanceInteractionDepthContextKey{}).(int); depth < 3 {
			if reply, found, waitErr := g.waitForInteractionReply(ctx, item.ID, actor); waitErr != nil {
				return nil, waitErr
			} else if found {
				result["response"] = reply
			} else {
				result["response_pending"] = true
			}
		} else {
			result["response_pending"] = true
		}
	}
	return result, nil
}

func (g *GovernanceRuntime) isAIInteractionRecipient(ctx context.Context, graphID string, version int, recipientID string) (bool, error) {
	doc, status, err := g.Store.Get(ctx, governance.GraphOrganization, graphID, version)
	if err != nil {
		return false, err
	}
	if status != "published" {
		return false, fmt.Errorf("interaction Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err = json.Unmarshal(doc.Definition, &org); err != nil {
		return false, err
	}
	for _, participant := range org.Participants {
		if participant.ID == recipientID && participant.Status == "active" {
			return participant.Kind == "agent", nil
		}
	}
	return false, fmt.Errorf("interaction recipient %q is missing or inactive", recipientID)
}

func (g *GovernanceRuntime) listInteractions(ctx context.Context, actor string, limit int) (any, error) {
	if limit < 1 || limit > 100 {
		limit = 30
	}
	rows, err := g.Store.DB.QueryContext(ctx, `SELECT id::text,interaction_type,status,COALESCE(process_id::text,''),COALESCE(related_id::text,''),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at
		FROM public.governance_interactions WHERE sender_id=$1 OR recipient_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2`, actor, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []governanceInteraction{}
	for rows.Next() {
		var v governanceInteraction
		if err = rows.Scan(&v.ID, &v.Type, &v.Status, &v.ProcessID, &v.RelatedID, &v.From, &v.To, &v.Title, &v.Body, &v.Payload, &v.OrganizationGraphID, &v.OrganizationVersion, &v.PolicyGraphID, &v.PolicyVersion, &v.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"interactions": items, "actor_id": actor}, nil
}

func (g *GovernanceRuntime) getInteraction(ctx context.Context, actor, id string) (any, error) {
	var v governanceInteraction
	err := g.Store.DB.QueryRowContext(ctx, `SELECT id::text,interaction_type,status,COALESCE(process_id::text,''),COALESCE(related_id::text,''),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at
		FROM public.governance_interactions WHERE id=$1::uuid AND (sender_id=$2 OR recipient_id=$2)`, id, actor).
		Scan(&v.ID, &v.Type, &v.Status, &v.ProcessID, &v.RelatedID, &v.From, &v.To, &v.Title, &v.Body, &v.Payload, &v.OrganizationGraphID, &v.OrganizationVersion, &v.PolicyGraphID, &v.PolicyVersion, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Governance interaction not found or access denied")
	}
	if err != nil {
		return nil, err
	}
	var lifecycle map[string]any
	var dueAt time.Time
	var requestStatus, declineReason string
	var responseID sql.NullString
	var reviewedAt, respondedAt, overdueAt, escalatedAt, closedAt sql.NullTime
	requestErr := g.Store.DB.QueryRowContext(ctx, `SELECT status,due_at,reviewed_at,responded_at,overdue_at,escalated_at,closed_at,COALESCE(decline_reason,''),response_interaction_id::text
		FROM public.governance_interaction_requests WHERE interaction_id=$1::uuid`, id).Scan(&requestStatus, &dueAt, &reviewedAt, &respondedAt, &overdueAt, &escalatedAt, &closedAt, &declineReason, &responseID)
	if requestErr == nil {
		lifecycle = map[string]any{"status": requestStatus, "due_at": dueAt}
		if declineReason != "" {
			lifecycle["decline_reason"] = declineReason
		}
		if responseID.Valid {
			lifecycle["response_interaction_id"] = responseID.String
		}
		if reviewedAt.Valid {
			lifecycle["reviewed_at"] = reviewedAt.Time
		}
		if respondedAt.Valid {
			lifecycle["responded_at"] = respondedAt.Time
		}
		if overdueAt.Valid {
			lifecycle["overdue_at"] = overdueAt.Time
		}
		if escalatedAt.Valid {
			lifecycle["escalated_at"] = escalatedAt.Time
		}
		if closedAt.Valid {
			lifecycle["closed_at"] = closedAt.Time
		}
	} else if !errors.Is(requestErr, sql.ErrNoRows) {
		return nil, requestErr
	}
	result := map[string]any{"interaction": v, "actor_id": actor}
	if lifecycle != nil {
		result["request_lifecycle"] = lifecycle
		eventRows, eventErr := g.Store.DB.QueryContext(ctx, `SELECT event_type,actor_id,payload,created_at FROM public.governance_interaction_request_events WHERE interaction_id=$1::uuid ORDER BY created_at,id`, id)
		if eventErr != nil {
			return nil, eventErr
		}
		events := make([]map[string]any, 0)
		for eventRows.Next() {
			var eventType, eventActor string
			var payload []byte
			var createdAt time.Time
			if scanErr := eventRows.Scan(&eventType, &eventActor, &payload, &createdAt); scanErr != nil {
				eventRows.Close()
				return nil, scanErr
			}
			var decoded map[string]any
			_ = json.Unmarshal(payload, &decoded)
			events = append(events, map[string]any{"event_type": eventType, "actor_id": eventActor, "payload": decoded, "created_at": createdAt})
		}
		if eventErr = eventRows.Err(); eventErr != nil {
			eventRows.Close()
			return nil, eventErr
		}
		eventRows.Close()
		result["request_events"] = events
	}
	return result, nil
}

func interactionInitialStatus(kind string) string {
	if kind == "request" || kind == "consultation" {
		return "open"
	}
	return "delivered"
}

// waitForInteractionReply lets a request/consultation tool call resume with the
// recipient's answer when the delivery worker completes within the caller's
// deadline. The bounded wait is deliberately skipped for deeply nested calls.
func (g *GovernanceRuntime) waitForInteractionReply(ctx context.Context, interactionID, senderID string) (governanceInteraction, bool, error) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(90 * time.Second)
	defer timeout.Stop()
	for {
		var reply governanceInteraction
		err := g.Store.DB.QueryRowContext(ctx, `SELECT id::text,interaction_type,status,COALESCE(process_id::text,''),COALESCE(related_id::text,''),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at
			FROM public.governance_interactions WHERE related_id=$1::uuid AND recipient_id=$2 AND sender_id<>$2 ORDER BY created_at DESC LIMIT 1`, interactionID, senderID).
			Scan(&reply.ID, &reply.Type, &reply.Status, &reply.ProcessID, &reply.RelatedID, &reply.From, &reply.To, &reply.Title, &reply.Body, &reply.Payload, &reply.OrganizationGraphID, &reply.OrganizationVersion, &reply.PolicyGraphID, &reply.PolicyVersion, &reply.CreatedAt)
		if err == nil {
			return reply, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return governanceInteraction{}, false, err
		}
		var dispatchStatus string
		statusErr := g.Store.DB.QueryRowContext(ctx, `SELECT status FROM public.governance_interaction_dispatch WHERE interaction_id=$1::uuid`, interactionID).Scan(&dispatchStatus)
		if statusErr != nil && !errors.Is(statusErr, sql.ErrNoRows) {
			return governanceInteraction{}, false, statusErr
		}
		switch dispatchStatus {
		case "failed":
			return governanceInteraction{}, false, fmt.Errorf("recipient AI role failed to process Governance interaction %s", interactionID)
		case "skipped":
			return governanceInteraction{}, false, nil
		case "completed":
			return governanceInteraction{}, false, fmt.Errorf("Governance interaction %s completed without a reply", interactionID)
		}
		select {
		case <-ctx.Done():
			return governanceInteraction{}, false, ctx.Err()
		case <-timeout.C:
			return governanceInteraction{}, false, nil
		case <-ticker.C:
		}
	}
}
