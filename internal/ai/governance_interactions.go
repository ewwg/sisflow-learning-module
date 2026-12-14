package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	if err := g.Selection.Validate(); err != nil {
		return "", 0, "", 0, fmt.Errorf("active Governance graph selection is invalid: %w", err)
	}
	orgRef, policyRef := g.Selection.Organization, g.Selection.Policy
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
	decision := (governance.AuthorityEngine{}).AuthorizeForRecipient(org, policy, actor, recipient, command, resource, attrs)
	if !decision.Decision.Allowed {
		return "", 0, "", 0, fmt.Errorf("Governance interaction denied: %s", decision.Decision.Reason)
	}
	return orgRef.GraphID, orgRef.Version, policyRef.GraphID, policyRef.Version, nil
}

func (g *GovernanceRuntime) createInteraction(ctx context.Context, actor string, args governanceToolArgs, kind, command string) (any, error) {
	if strings.TrimSpace(args.ProcessID) == "" {
		if processID, _ := ctx.Value(governanceExecutionProcessContextKey{}).(string); strings.TrimSpace(processID) != "" {
			args.ProcessID = strings.TrimSpace(processID)
		}
	}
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
	orgID, orgVersion, policyID, policyVersion, err := g.interactionAuthority(ctx, actor, recipient, args.ProcessID, command, attrs)
	if err != nil {
		return nil, err
	}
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
		if previousProcess != currentProcess {
			return nil, fmt.Errorf("related interaction belongs to another process")
		}
	}
	payload, _ := json.Marshal(args.Payload)
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	tx, err := g.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin Governance interaction transaction: %w", err)
	}
	defer tx.Rollback()
	var item governanceInteraction
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_interactions
		(interaction_type,status,process_id,related_id,sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9::jsonb,$10,$11,$12,$13)
		RETURNING id::text,interaction_type,status,COALESCE(process_id::text,''),COALESCE(related_id::text,''),sender_id,recipient_id,title,body,payload,organization_graph_id,organization_version,policy_graph_id,policy_version,created_at`,
		kind, interactionInitialStatus(kind), strings.TrimSpace(args.ProcessID), strings.TrimSpace(args.RelatedID), actor, recipient, title, body, string(payload), orgID, orgVersion, policyID, policyVersion).
		Scan(&item.ID, &item.Type, &item.Status, &item.ProcessID, &item.RelatedID, &item.From, &item.To, &item.Title, &item.Body, &item.Payload, &item.OrganizationGraphID, &item.OrganizationVersion, &item.PolicyGraphID, &item.PolicyVersion, &item.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("persist Governance %s: %w", kind, err)
	}
	// Delivery state is mutable and therefore lives outside the append-only
	// interaction record. Related interactions are replies and are surfaced to
	// the original sender without being dispatched as a new request.
	deliveryStatus := "pending"
	if item.RelatedID != "" {
		deliveryStatus = "skipped"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO public.governance_interaction_deliveries(interaction_id,status) VALUES($1::uuid,$2) ON CONFLICT (interaction_id) DO NOTHING`, item.ID, deliveryStatus); err != nil {
		return nil, fmt.Errorf("enqueue Governance interaction delivery: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit Governance interaction and delivery: %w", err)
	}
	return map[string]any{"interaction": item, "actor_id": actor}, nil
}

func (g *GovernanceRuntime) listInteractions(ctx context.Context, actor string, limit int) (any, error) {
	if limit < 1 || limit > 100 {
		limit = 30
	}
	rows, err := g.Store.DB.QueryContext(ctx, `SELECT gi.id::text,gi.interaction_type,
		CASE WHEN EXISTS (SELECT 1 FROM public.governance_interactions response WHERE response.related_id=gi.id AND response.sender_id=gi.recipient_id) THEN 'responded' ELSE gi.status END,
		COALESCE(gi.process_id::text,''),COALESCE(gi.related_id::text,''),gi.sender_id,gi.recipient_id,gi.title,gi.body,gi.payload,gi.organization_graph_id,gi.organization_version,gi.policy_graph_id,gi.policy_version,gi.created_at
		FROM public.governance_interactions gi WHERE gi.sender_id=$1 OR gi.recipient_id=$1 ORDER BY gi.created_at DESC,gi.id DESC LIMIT $2`, actor, limit)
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
	err := g.Store.DB.QueryRowContext(ctx, `SELECT gi.id::text,gi.interaction_type,
		CASE WHEN EXISTS (SELECT 1 FROM public.governance_interactions response WHERE response.related_id=gi.id AND response.sender_id=gi.recipient_id) THEN 'responded' ELSE gi.status END,
		COALESCE(gi.process_id::text,''),COALESCE(gi.related_id::text,''),gi.sender_id,gi.recipient_id,gi.title,gi.body,gi.payload,gi.organization_graph_id,gi.organization_version,gi.policy_graph_id,gi.policy_version,gi.created_at
		FROM public.governance_interactions gi WHERE gi.id=$1::uuid AND (gi.sender_id=$2 OR gi.recipient_id=$2)`, id, actor).
		Scan(&v.ID, &v.Type, &v.Status, &v.ProcessID, &v.RelatedID, &v.From, &v.To, &v.Title, &v.Body, &v.Payload, &v.OrganizationGraphID, &v.OrganizationVersion, &v.PolicyGraphID, &v.PolicyVersion, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Governance interaction not found or access denied")
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"interaction": v, "actor_id": actor}, nil
}

func interactionInitialStatus(kind string) string {
	if kind == "request" || kind == "consultation" {
		return "open"
	}
	return "delivered"
}
