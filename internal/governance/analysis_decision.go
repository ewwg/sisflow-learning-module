package governance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DecideAnalysis records the Owner's explicit decision and resolves the pinned
// Workflow transition in one transaction. Generic context updates cannot make
// or replace this decision.
func (s *GraphStore) DecideAnalysis(ctx context.Context, processID, participantID string, approved bool, reason string) (Process, error) {
	if s == nil || s.DB == nil {
		return Process{}, fmt.Errorf("governance database is not configured")
	}
	if strings.TrimSpace(participantID) == "" {
		return Process{}, fmt.Errorf("server-resolved participant identity is required")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 20000 {
		return Process{}, fmt.Errorf("decision reason is required and must be at most 20000 characters")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Process{}, err
	}
	defer tx.Rollback()

	var p Process
	var rawContext []byte
	err = tx.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,
        COALESCE(organization_graph_id,''),COALESCE(organization_version,0),
        COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,
        context,created_by,created_at,updated_at
        FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`, processID).
		Scan(&p.ID, &p.GraphType, &p.GraphID, &p.GraphVersion, &p.OrganizationGraphID, &p.OrganizationVersion,
			&p.PolicyGraphID, &p.PolicyVersion, &p.CurrentNode, &p.Status, &rawContext, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Process{}, ErrProcessNotFound
	}
	if err != nil {
		return Process{}, err
	}
	if p.Status != "running" {
		return Process{}, fmt.Errorf("process is %s", p.Status)
	}
	if p.CurrentNode != "analysis" {
		return Process{}, fmt.Errorf("analysis decision is only allowed at node analysis (current=%q)", p.CurrentNode)
	}
	if p.OrganizationGraphID == "" || p.PolicyGraphID == "" {
		return Process{}, fmt.Errorf("process has no pinned authority graph versions")
	}
	if err = json.Unmarshal(rawContext, &p.Context); err != nil {
		return Process{}, err
	}
	if p.Context == nil {
		p.Context = map[string]any{}
	}
	if existing, ok := p.Context["analysis"].(map[string]any); ok {
		if _, decided := existing["decided_at"]; decided {
			return Process{}, fmt.Errorf("analysis decision has already been recorded")
		}
	}

	workflowDoc, err := loadGraphTx(ctx, tx, GraphWorkflow, p.GraphID, p.GraphVersion, true, s)
	if err != nil {
		return Process{}, err
	}
	orgDoc, err := loadGraphTx(ctx, tx, GraphOrganization, p.OrganizationGraphID, p.OrganizationVersion, true, s)
	if err != nil {
		return Process{}, err
	}
	policyDoc, err := loadGraphTx(ctx, tx, GraphPolicy, p.PolicyGraphID, p.PolicyVersion, true, s)
	if err != nil {
		return Process{}, err
	}
	var workflow WorkflowGraph
	var org OrganizationGraph
	var policy PolicyGraph
	if err = json.Unmarshal(workflowDoc.Definition, &workflow); err != nil {
		return Process{}, err
	}
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return Process{}, err
	}
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return Process{}, err
	}

	resource := "workflow." + p.GraphID
	principal, err := resolveGovernancePrincipal(org, participantID, resource)
	if err != nil {
		return Process{}, fmt.Errorf("resolve analysis decision actor: %w", err)
	}
	attrs := map[string]any{"process_id": processID, "workflow_id": p.GraphID, "approved": approved}
	var decision PolicyDecision
	registryRequest := GovernanceRegistryAuthorizationRequest{
		ActorID: participantID, Process: p, Operation: "analysis.decide",
		Resource: resource, LegacyOutcome: GovernanceAuthorizationAllowed,
		LegacyGate: "policy_engine", Attributes: attrs,
	}
	var iacErr error
	if participantID == "local-user" {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotComparable
		registryRequest.LegacyGate = "trusted_local_user_registry_only"
	} else {
		decision = (PolicyEngine{}).Evaluate(policy, principal, "analysis.decide", resource, attrs)
		if !decision.Allowed {
			registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
			registryRequest.LegacyGate = "policy_engine"
			registryRequest.LegacyReason = decision.Reason
		}
		iacRequest := IACAccessRequest{SubjectID: participantID, OperationID: "analysis.decide", ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion}
		iacDecision, iacErrLocal := s.authorizeIACWithDecision(ctx, iacRequest)
		iacErr = iacErrLocal
		if registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed {
			registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErrLocal)
		}
	}
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return Process{}, enforceErr
	}
	// IAC remains parity evidence. The Registry decision is authoritative.
	_ = iacErr

	decidedAt := time.Now().UTC()
	analysisContext := map[string]any{}
	if existing, ok := p.Context["analysis"].(map[string]any); ok {
		for key, value := range existing {
			analysisContext[key] = value
		}
	}
	analysisContext["approved"] = approved
	analysisContext["reason"] = reason
	analysisContext["author_id"] = participantID
	analysisContext["decided_at"] = decidedAt.Format(time.RFC3339Nano)
	p.Context["analysis"] = analysisContext
	contextJSON, err := json.Marshal(p.Context)
	if err != nil {
		return Process{}, err
	}
	transition, err := NewWorkflowRuntime(s.Commands).Resolve(workflow, "analysis", "analysis.decide", p.Context)
	if err != nil {
		return Process{}, fmt.Errorf("resolve Owner analysis decision: %w", err)
	}
	from := p.CurrentNode
	p.CurrentNode = transition.To
	for _, node := range workflow.Nodes {
		if node.ID == p.CurrentNode && node.Kind == "terminal" {
			p.Status = "completed"
			break
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.governance_process_instances
        SET current_node=$2,status=$3,context=$4::jsonb,updated_at=now() WHERE id=$1::uuid`,
		p.ID, p.CurrentNode, p.Status, string(contextJSON)); err != nil {
		return Process{}, err
	}
	metadata, _ := json.Marshal(map[string]any{"approved": approved, "reason": reason, "author_id": participantID, "decided_at": decidedAt, "authorization_rule": decision.RuleID})
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events
        (process_id,event_type,actor_id,from_node,to_node,command,metadata)
        VALUES($1::uuid,'analysis_decision_recorded',$2,$3,$4,'analysis.decide',$5::jsonb)`,
		p.ID, participantID, from, p.CurrentNode, string(metadata)); err != nil {
		return Process{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events
        (process_id,event_type,actor_id,from_node,to_node,command,metadata)
        VALUES($1::uuid,'transition_resolved',$2,$3,$4,'analysis.decide',$5::jsonb)`,
		p.ID, participantID, from, p.CurrentNode, string(metadata)); err != nil {
		return Process{}, err
	}
	if p.Status == "completed" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events
            (process_id,event_type,actor_id,from_node,to_node,command,metadata)
            VALUES($1::uuid,'process_completed',$2,$3,$4,'analysis.decide','{}'::jsonb)`, p.ID, participantID, from, p.CurrentNode); err != nil {
			return Process{}, err
		}
	}
	p.UpdatedAt = decidedAt
	if err = tx.Commit(); err != nil {
		return Process{}, err
	}
	return p, nil
}
