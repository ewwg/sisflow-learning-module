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

// StartProcessWithAuthority loads all three published graph versions inside one
// transaction, resolves the actor from the Organization Graph, authorizes the
// start command, and pins all versions to the process instance.
func (s *GraphStore) StartProcessWithAuthority(ctx context.Context, workflowID string, workflowVersion int, organizationID string, organizationVersion int, policyID string, policyVersion int, participantID string, processContext map[string]any) (Process, error) {
	if s == nil || s.DB == nil {
		return Process{}, fmt.Errorf("governance database is not configured")
	}
	if participantID == "" {
		return Process{}, fmt.Errorf("server-resolved participant identity is required")
	}
	if err := validateProcessContextInput(processContext); err != nil {
		return Process{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Process{}, err
	}
	defer tx.Rollback()
	workflowDoc, err := loadGraphTx(ctx, tx, GraphWorkflow, workflowID, workflowVersion, true, s)
	if err != nil {
		return Process{}, err
	}
	organizationDoc, err := loadGraphTx(ctx, tx, GraphOrganization, organizationID, organizationVersion, true, s)
	if err != nil {
		return Process{}, err
	}
	policyDoc, err := loadGraphTx(ctx, tx, GraphPolicy, policyID, policyVersion, true, s)
	if err != nil {
		return Process{}, err
	}
	var workflow WorkflowGraph
	if err = json.Unmarshal(workflowDoc.Definition, &workflow); err != nil {
		return Process{}, err
	}
	var organization OrganizationGraph
	if err = json.Unmarshal(organizationDoc.Definition, &organization); err != nil {
		return Process{}, err
	}
	var policy PolicyGraph
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return Process{}, err
	}
	principal, err := (AuthorityEngine{}).ResolvePrincipal(organization, participantID, "workflow."+workflowID)
	if err != nil {
		return Process{}, fmt.Errorf("resolve process starter: %w", err)
	}
	decision := (PolicyEngine{}).Evaluate(policy, principal, "workflow.start", "workflow."+workflowID, map[string]any{"workflow_id": workflowID})
	startShadow := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Operation: "workflow.start", Resource: "workflow." + workflowID, Attributes: map[string]any{"workflow_id": workflowID}}
	if !decision.Allowed {
		_ = tx.Rollback()
		startShadow.LegacyOutcome = GovernanceAuthorizationNotComparable
		startShadow.LegacyGate = "policy_engine_denied_before_process_creation"
		startShadow.LegacyReason = decision.Reason
		s.evaluateRegistryShadow(ctx, startShadow)
		return Process{}, fmt.Errorf("workflow start denied: %s", decision.Reason)
	}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{
		SubjectID: participantID, OperationID: "workflow.start", ObjectType: "workflow", ObjectID: workflowID,
		Resource: "workflow." + workflowID, Attributes: map[string]any{"workflow_id": workflowID},
		OrganizationGraphID: organizationID, OrganizationVersion: organizationVersion,
		PolicyGraphID: policyID, PolicyVersion: policyVersion,
	})
	startShadow.LegacyOutcome, startShadow.LegacyGate, startShadow.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if iacErr != nil {
		_ = tx.Rollback()
		startShadow.LegacyOutcome = GovernanceAuthorizationNotComparable
		startShadow.LegacyGate = "iac_blocked_before_process_creation"
		s.evaluateRegistryShadow(ctx, startShadow)
		return Process{}, iacErr
	}
	command, ok := s.Commands.Lookup("workflow.start")
	if !ok || command.ExecutionState != "runtime_control" {
		return Process{}, fmt.Errorf("workflow.start is not enabled")
	}
	if processContext == nil {
		processContext = map[string]any{}
	}
	ctxJSON, err := json.Marshal(processContext)
	if err != nil {
		return Process{}, err
	}
	var p Process
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_process_instances(graph_type,graph_id,graph_version,organization_graph_id,organization_version,policy_graph_id,policy_version,current_node,status,context,created_by) VALUES('workflow',$1,$2,$3,$4,$5,$6,$7,'running',$8::jsonb,$9) RETURNING id::text,created_at,updated_at`, workflowID, workflowVersion, organizationID, organizationVersion, policyID, policyVersion, workflow.Entry, string(ctxJSON), participantID).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return Process{}, err
	}
	p.GraphType = GraphWorkflow
	p.GraphID = workflowID
	p.GraphVersion = workflowVersion
	p.OrganizationGraphID = organizationID
	p.OrganizationVersion = organizationVersion
	p.PolicyGraphID = policyID
	p.PolicyVersion = policyVersion
	p.CurrentNode = workflow.Entry
	p.Status = "running"
	p.Context = processContext
	p.CreatedBy = participantID
	metadata, _ := json.Marshal(map[string]any{"workflow_version": workflowVersion, "organization_graph_id": organizationID, "organization_version": organizationVersion, "policy_graph_id": policyID, "policy_version": policyVersion, "authorization_rule": decision.RuleID})
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,to_node,metadata) VALUES($1::uuid,'process_started',$2,$3,$4::jsonb)`, p.ID, participantID, p.CurrentNode, string(metadata)); err != nil {
		return Process{}, err
	}
	if err = tx.Commit(); err != nil {
		return Process{}, err
	}
	startShadow.Process = p
	s.evaluateRegistryShadow(ctx, startShadow)
	return p, nil
}

// AdvanceProcessWithAuthority re-resolves the actor against the immutable
// Organization and Policy versions pinned when the process was started.
func (s *GraphStore) AdvanceProcessWithAuthority(ctx context.Context, processID, participantID, command string, contextPatch map[string]any) (Process, error) {
	return s.advanceProcessWithAuthority(ctx, processID, participantID, command, contextPatch, false)
}

// advanceProcessWithAuthority permits the assignment-to-execution transition
// only for the dispatch engine after an explicitly started assignment is claimed.
func (s *GraphStore) advanceProcessWithAuthority(ctx context.Context, processID, participantID, command string, contextPatch map[string]any, dispatchInternal bool) (Process, error) {
	p, err := s.GetProcess(ctx, processID)
	if err != nil {
		return Process{}, err
	}
	if command == "workflow.advance" && p.CurrentNode == "assignment" {
		if !dispatchInternal {
			return Process{}, fmt.Errorf("workflow.advance from assignment to execution is reserved for an explicitly started assignment dispatch")
		}
		var active bool
		err = s.DB.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1
			FROM public.governance_assignments a
			JOIN public.governance_assignment_dispatch d ON d.assignment_id=a.id
			WHERE a.process_id=$1::uuid
			  AND a.started_at IS NOT NULL
			  AND d.status='processing'
		)`, processID).Scan(&active)
		if err != nil {
			return Process{}, fmt.Errorf("verify active assignment dispatch before execution stage: %w", err)
		}
		if !active {
			return Process{}, fmt.Errorf("Governance Process cannot enter execution without an explicitly started assignment dispatch")
		}
	}
	if p.OrganizationGraphID == "" || p.PolicyGraphID == "" {
		return Process{}, fmt.Errorf("process has no pinned authority graph versions; legacy process cannot be advanced through Authority Engine")
	}
	orgDoc, _, err := s.Get(ctx, GraphOrganization, p.OrganizationGraphID, p.OrganizationVersion)
	if err != nil {
		return Process{}, err
	}
	policyDoc, _, err := s.Get(ctx, GraphPolicy, p.PolicyGraphID, p.PolicyVersion)
	if err != nil {
		return Process{}, err
	}
	var org OrganizationGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return Process{}, err
	}
	var policy PolicyGraph
	if err = json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return Process{}, err
	}
	resource := "workflow." + p.GraphID
	principal, err := (AuthorityEngine{}).ResolvePrincipal(org, participantID, resource)
	if err != nil {
		return Process{}, fmt.Errorf("resolve process actor: %w", err)
	}
	attributes := map[string]any{"process_id": processID, "workflow_id": p.GraphID}
	// AdvanceProcess applies the IAC gate after its existing Policy Engine gate.
	// This also covers the Dispatch-owned internal transition.
	// Existing AdvanceProcess performs the row lock and atomic transition/event write.
	// Participant-initiated transitions are Registry-enforced. The Dispatch-
	// owned assignment -> execution transition remains on its separate trusted
	// internal path and is not silently folded into this cutover slice.
	return s.advanceProcess(ctx, processID, command, principal, policy, resource, attributes, contextPatch, !dispatchInternal)
}

// EnsureProcessExecutionStage moves a pinned process from assignment to
// execution exactly once. Repeated dispatch retries are idempotent when the
// process is already at execution.
func (s *GraphStore) EnsureProcessExecutionStage(ctx context.Context, processID string) error {
	process, err := s.GetProcess(ctx, processID)
	if err != nil {
		return err
	}
	if process.CurrentNode == "execution" {
		return nil
	}
	if process.CurrentNode != "assignment" {
		return fmt.Errorf("Governance Process %s must be at assignment or execution before dispatch (current=%q)", processID, process.CurrentNode)
	}
	if strings.TrimSpace(process.CreatedBy) == "" {
		return fmt.Errorf("Governance Process %s has no trusted creator for dispatch transition", processID)
	}
	_, err = s.advanceProcessWithAuthority(ctx, processID, process.CreatedBy, "workflow.advance", nil, true)
	if err != nil {
		// Another dispatch retry may have won the transition between the read
		// and update. Accept only the exact target node as an idempotent result.
		latest, readErr := s.GetProcess(ctx, processID)
		if readErr == nil && latest.Status == "running" && latest.CurrentNode == "execution" {
			return nil
		}
		return err
	}
	return nil
}

func loadGraphTx(ctx context.Context, tx *sql.Tx, kind GraphType, id string, version int, publishedOnly bool, s *GraphStore) (Document, error) {
	var raw []byte
	var status string
	query := `SELECT definition,status FROM public.governance_graph_definitions WHERE graph_type=$1 AND graph_id=$2 AND version=$3`
	if publishedOnly {
		query += ` AND status='published'`
	}
	err := tx.QueryRowContext(ctx, query, kind, id, version).Scan(&raw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrGraphNotFound
	}
	if err != nil {
		return Document{}, err
	}
	var doc Document
	if err = json.Unmarshal(raw, &doc); err != nil {
		return Document{}, err
	}
	if err = ValidateDocument(doc, s.Registry, s.Commands); err != nil {
		return Document{}, fmt.Errorf("stored %s graph is invalid: %w", kind, err)
	}
	return doc, nil
}

// ReauthorizeProcessPolicy changes only the Policy Graph pin of a running
// process. The Owner is resolved against the process's immutable Organization
// snapshot and the authorization decision is made by the newly selected Policy.
func (s *GraphStore) ReauthorizeProcessPolicy(ctx context.Context, processID, participantID, policyID string, policyVersion int, reason string) (Process, error) {
	if s == nil || s.DB == nil {
		return Process{}, fmt.Errorf("governance database is not configured")
	}
	if strings.TrimSpace(reason) == "" {
		return Process{}, fmt.Errorf("reauthorization reason is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Process{}, err
	}
	defer tx.Rollback()
	var p Process
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,COALESCE(organization_graph_id,''),COALESCE(organization_version,0),COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,context,created_by,created_at,updated_at FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`, processID).Scan(&p.ID, &p.GraphType, &p.GraphID, &p.GraphVersion, &p.OrganizationGraphID, &p.OrganizationVersion, &p.PolicyGraphID, &p.PolicyVersion, &p.CurrentNode, &p.Status, &raw, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Process{}, ErrProcessNotFound
	}
	if err != nil {
		return Process{}, err
	}
	if err = json.Unmarshal(raw, &p.Context); err != nil {
		return Process{}, err
	}
	if p.Status != "running" {
		return Process{}, fmt.Errorf("only running processes can be reauthorized")
	}
	if p.OrganizationGraphID == "" || p.PolicyGraphID == "" {
		return Process{}, fmt.Errorf("legacy process has no pinned authority graphs")
	}
	orgDoc, _, err := s.Get(ctx, GraphOrganization, p.OrganizationGraphID, p.OrganizationVersion)
	if err != nil {
		return Process{}, err
	}
	newPolicyDoc, status, err := s.Get(ctx, GraphPolicy, policyID, policyVersion)
	if err != nil {
		return Process{}, err
	}
	if status != "published" {
		return Process{}, fmt.Errorf("target Policy Graph must be published")
	}
	var org OrganizationGraph
	var policy PolicyGraph
	if err = json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return Process{}, err
	}
	if err = json.Unmarshal(newPolicyDoc.Definition, &policy); err != nil {
		return Process{}, err
	}
	principal, err := (AuthorityEngine{}).ResolvePrincipal(org, participantID, "workflow."+p.GraphID)
	if err != nil {
		return Process{}, err
	}
	decision := (PolicyEngine{}).Evaluate(policy, principal, "process.policy.reauthorize", "workflow."+p.GraphID, map[string]any{"process_id": processID, "from_policy_graph_id": p.PolicyGraphID, "from_policy_version": p.PolicyVersion, "to_policy_graph_id": policyID, "to_policy_version": policyVersion})
	reauthAttrs := map[string]any{"process_id": processID, "from_policy_graph_id": p.PolicyGraphID, "from_policy_version": p.PolicyVersion, "to_policy_graph_id": policyID, "to_policy_version": policyVersion}
	reauthShadow := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Process: p, Operation: "process.policy.reauthorize", Resource: "workflow." + p.GraphID, Attributes: reauthAttrs}
	if !decision.Allowed {
		_ = tx.Rollback()
		reauthShadow.LegacyOutcome = GovernanceAuthorizationNotComparable
		reauthShadow.LegacyGate = "policy_engine_denied_before_pin_switch"
		reauthShadow.LegacyReason = decision.Reason
		s.evaluateRegistryShadow(ctx, reauthShadow)
		return Process{}, fmt.Errorf("process policy reauthorization denied: %s", decision.Reason)
	}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, IACAccessRequest{SubjectID: participantID, OperationID: "process.policy.reauthorize", ObjectType: "workflow", ObjectID: processID, Resource: "workflow." + p.GraphID, Attributes: reauthAttrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion})
	reauthShadow.LegacyOutcome, reauthShadow.LegacyGate, reauthShadow.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if iacErr != nil {
		_ = tx.Rollback()
		reauthShadow.LegacyOutcome = GovernanceAuthorizationNotComparable
		reauthShadow.LegacyGate = "iac_blocked_before_pin_switch"
		s.evaluateRegistryShadow(ctx, reauthShadow)
		return Process{}, iacErr
	}
	// The transaction-local marker is consumed only by the immutable-pin trigger
	// and is scoped to this exact process row.
	var marker string
	if err = tx.QueryRowContext(ctx, `SELECT set_config('sisflow.governance_policy_reauthorization_process_id',$1,true)`, processID).Scan(&marker); err != nil {
		return Process{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.governance_process_instances SET policy_graph_id=$2,policy_version=$3,updated_at=now() WHERE id=$1::uuid`, processID, policyID, policyVersion); err != nil {
		return Process{}, err
	}
	metadata, _ := json.Marshal(map[string]any{"from_policy_graph_id": p.PolicyGraphID, "from_policy_version": p.PolicyVersion, "to_policy_graph_id": policyID, "to_policy_version": policyVersion, "reason": reason, "authorization_rule": decision.RuleID})
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,command,metadata) VALUES($1::uuid,'process_policy_reauthorized',$2,'process.policy.reauthorize',$3::jsonb)`, processID, participantID, string(metadata)); err != nil {
		return Process{}, err
	}
	p.PolicyGraphID = policyID
	p.PolicyVersion = policyVersion
	if err = tx.QueryRowContext(ctx, `SELECT updated_at FROM public.governance_process_instances WHERE id=$1::uuid`, processID).Scan(&p.UpdatedAt); err != nil {
		return Process{}, err
	}
	if err = tx.Commit(); err != nil {
		return Process{}, err
	}
	reauthShadow.Process = p
	s.evaluateRegistryShadow(ctx, reauthShadow)
	return p, nil
}

// ProcessEvent is an immutable audit record for a workflow process.
type ProcessEvent struct {
	ID        int64          `json:"id"`
	ProcessID string         `json:"process_id"`
	EventType string         `json:"event_type"`
	ActorID   string         `json:"actor_id"`
	FromNode  string         `json:"from_node,omitempty"`
	ToNode    string         `json:"to_node,omitempty"`
	Command   string         `json:"command,omitempty"`
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
}

func (s *GraphStore) GetProcessEvents(ctx context.Context, processID string) ([]ProcessEvent, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("governance database is not configured")
	}
	if _, err := s.GetProcess(ctx, processID); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,process_id::text,event_type,actor_id,COALESCE(from_node,''),COALESCE(to_node,''),COALESCE(command,''),metadata,created_at FROM public.governance_process_events WHERE process_id=$1::uuid ORDER BY created_at,id`, processID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProcessEvent{}
	for rows.Next() {
		var e ProcessEvent
		var raw []byte
		if err = rows.Scan(&e.ID, &e.ProcessID, &e.EventType, &e.ActorID, &e.FromNode, &e.ToNode, &e.Command, &raw, &e.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &e.Metadata); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
