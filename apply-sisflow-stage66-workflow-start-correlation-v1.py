#!/usr/bin/env python3
# Fix Stage 6.6 workflow.start correlation without re-evaluating Registry.
# Expected base: 9c3c2bcf56fb5657885ac38faff4f65fd3d501ae.
from pathlib import Path

ROOT = Path(__file__).resolve().parent
TARGETS = {
    "store": ROOT / "internal/governance/store.go",
    "authority": ROOT / "internal/governance/authority_store.go",
    "e2e": ROOT / "internal/ai/governance_authorization_lifecycle_postgres_e2e_test.go",
}
for name, path in TARGETS.items():
    if not path.is_file():
        raise SystemExit(f"Missing required file ({name}): {path}")
src = {name: path.read_text(encoding="utf-8") for name, path in TARGETS.items()}

def replace_function(text, signature, replacement, label):
    start = text.find(signature)
    if start < 0:
        raise SystemExit(f"{label}: function signature not found; no files written")
    next_func = text.find("\nfunc ", start + len(signature))
    end = len(text) if next_func < 0 else next_func + 1
    return text[:start] + replacement.rstrip() + "\n\n" + text[end:]

def replace_once(text, old, new, label):
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{label}: expected exactly one anchor, found {count}; no files written")
    return text.replace(old, new, 1)

store = src["store"]
observe_fn = r'''func (s *GraphStore) ObserveRegistryDecision(ctx context.Context, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("Governance database is not configured")
	}
	return observeGovernanceRegistryDecision(ctx, s.DB, request, decision, registryErr)
}

// ObserveRegistryDecisionTx writes the already-evaluated Registry decision in
// the caller's transaction. It never invokes the Registry or AuthorizationService.
func (s *GraphStore) ObserveRegistryDecisionTx(ctx context.Context, tx *sql.Tx, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if s == nil || s.DB == nil || tx == nil {
		return fmt.Errorf("Governance database transaction is not configured")
	}
	return observeGovernanceRegistryDecision(ctx, tx, request, decision, registryErr)
}

type governanceParityObservationExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func observeGovernanceRegistryDecision(ctx context.Context, exec governanceParityObservationExecutor, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Governance Registry request ID is required")
	}
	if registryErr == nil && decision.RequestID != request.RequestID {
		registryErr = fmt.Errorf("Governance Registry correlation id %q does not match request %q", decision.RequestID, request.RequestID)
	}
	if registryErr == nil && decision.Outcome != GovernanceAuthorizationAllowed && decision.Outcome != GovernanceAuthorizationNotAllowed && decision.Outcome != GovernanceAuthorizationIndeterminate {
		registryErr = fmt.Errorf("Governance Registry returned invalid outcome %q", decision.Outcome)
	}
	if request.LegacyOutcome != GovernanceAuthorizationAllowed && request.LegacyOutcome != GovernanceAuthorizationNotAllowed && request.LegacyOutcome != GovernanceAuthorizationIndeterminate && request.LegacyOutcome != GovernanceAuthorizationNotComparable {
		request.LegacyOutcome = GovernanceAuthorizationNotComparable
	}
	status := governanceParityStatus(request.LegacyOutcome, decision.Outcome, registryErr)
	if err := persistGovernanceParityObservationWithExecutor(ctx, exec, request, decision, status, registryErr); err != nil {
		return err
	}
	return registryErr
}'''
store = replace_function(store, "func (s *GraphStore) ObserveRegistryDecision(", observe_fn, "replace ObserveRegistryDecision")

persist_fn = r'''func (s *GraphStore) persistGovernanceParityObservation(ctx context.Context, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, status string, registryErr error) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("Governance database is not configured")
	}
	return persistGovernanceParityObservationWithExecutor(ctx, s.DB, request, decision, status, registryErr)
}

func persistGovernanceParityObservationWithExecutor(ctx context.Context, exec governanceParityObservationExecutor, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, status string, registryErr error) error {
	details, err := json.Marshal(map[string]any{
		"legacy_gate": request.LegacyGate, "legacy_reason": request.LegacyReason,
		"registry_rationale": decision.Rationale, "matched_rule_ids": decision.MatchedRuleIDs,
		"missing_context": decision.MissingContext, "attributes": request.Attributes,
	})
	if err != nil {
		return fmt.Errorf("encode parity observation details: %w", err)
	}
	errorText := ""
	if registryErr != nil {
		errorText = registryErr.Error()
	}
	processID := strings.TrimSpace(request.Process.ID)
	if processID == "" {
		processID = ""
	}
	_, err = exec.ExecContext(ctx, `
		INSERT INTO public.governance_authorization_parity_observations (
		 request_id, operation, actor_id, process_id, resource, target_id,
		 workflow_graph_id, workflow_graph_version, organization_graph_id, organization_version,
		 source_policy_graph_id, source_policy_version, legacy_outcome, legacy_gate,
		 registry_outcome, registry_policy_id, registry_policy_version, registry_rule_set_id,
		 registry_rule_set_version, registry_audit_id, parity_status, registry_error, details
		) VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,NULLIF($6,''),$7,$8,$9,$10,$11,$12,$13,$14,
		 NULLIF($15,''),NULLIF($16,''),NULLIF($17,0),NULLIF($18,''),NULLIF($19,0),NULLIF($20,0),$21,NULLIF($22,''),$23::jsonb)
	`, request.RequestID, request.Operation, request.ActorID, processID, request.Resource, request.TargetID,
		request.Process.GraphID, request.Process.GraphVersion, request.Process.OrganizationGraphID, request.Process.OrganizationVersion,
		request.Process.PolicyGraphID, request.Process.PolicyVersion, request.LegacyOutcome, request.LegacyGate,
		decision.Outcome, decision.PolicyID, decision.PolicyVersion, decision.RuleSetID, decision.RuleSetVersion,
		decision.AuditID, status, errorText, string(details))
	if err != nil {
		return fmt.Errorf("insert Governance parity observation: %w", err)
	}
	return nil
}'''
store = replace_function(store, "func (s *GraphStore) persistGovernanceParityObservation(", persist_fn, "replace parity persistence")

eval_fn = r'''func (s *GraphStore) evaluateRegistryRequest(ctx context.Context, request GovernanceRegistryAuthorizationRequest) (GovernanceRegistryAuthorizationRequest, GovernanceRegistryAuthorizationDecision, error) {
	if s == nil || s.DB == nil {
		return request, GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("Governance database is not configured")
	}
	if strings.TrimSpace(request.RequestID) == "" {
		request.RequestID = fmt.Sprintf("governance-enforcement:%d:%s:%s:%s",
			time.Now().UTC().UnixNano(), request.Operation, request.ActorID, request.Process.ID)
	}
	if s.RegistryAuthorizer == nil {
		return request, GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("Governance Registry authorizer is not configured")
	}
	decision, err := s.RegistryAuthorizer.AuthorizeGovernanceOperation(ctx, request)
	return request, decision, err
}

// enforceRegistryRequest evaluates the universal Registry exactly once, persists
// the correlated decision, and fails closed on resolver, engine, audit, or
// parity-observation errors. Legacy Policy Engine and IAC results are evidence
// for parity only; they cannot grant access when the Registry denies.
func (s *GraphStore) enforceRegistryRequest(ctx context.Context, request GovernanceRegistryAuthorizationRequest) error {
	request, decision, registryErr := s.evaluateRegistryRequest(ctx, request)
	if err := s.ObserveRegistryDecision(ctx, request, decision, registryErr); err != nil {
		return fmt.Errorf("Governance Registry decision/audit persistence failed closed: %w", err)
	}
	return governanceRegistryEnforcementError(decision, nil)
}'''
store = replace_function(store, "func (s *GraphStore) enforceRegistryRequest(", eval_fn, "replace enforcement helper")

authority = src["authority"]
old_success = '''	// Release the graph-validation transaction before AuthorizationService uses
	// the shared DB pool. Re-open and revalidate the exact published pins before INSERT.
	if tx != nil {
		_ = tx.Rollback()
		tx = nil
	}
	if err = s.enforceRegistryRequest(ctx, startRequest); err != nil {
		return Process{}, err
	}
	tx, err = s.DB.BeginTx(ctx, nil)'''
new_success = '''	// Evaluate Registry once while no SQL transaction is held. The Authorization
	// Service writes its own durable decision audit. The parity observation is
	// inserted later in the process transaction, after the new process ID exists.
	startRequest, registryDecision, registryErr := s.evaluateRegistryRequest(ctx, startRequest)
	if registryErr != nil || registryDecision.Outcome != GovernanceAuthorizationAllowed {
		if observeErr := s.ObserveRegistryDecision(ctx, startRequest, registryDecision, registryErr); observeErr != nil {
			return Process{}, fmt.Errorf("persist denied workflow.start Registry observation: %w", observeErr)
		}
		return Process{}, governanceRegistryEnforcementError(registryDecision, nil)
	}

	// Re-open and revalidate the exact published pins before INSERT.
	tx, err = s.DB.BeginTx(ctx, nil)'''
authority = replace_once(authority, old_success, new_success, "workflow.start Registry evaluation block")

old_event = '''	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,to_node,metadata) VALUES($1::uuid,'process_started',$2,$3,$4::jsonb)`, p.ID, participantID, p.CurrentNode, string(metadata)); err != nil {
		return Process{}, err
	}
	if err = tx.Commit(); err != nil {'''
new_event = '''	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,to_node,metadata) VALUES($1::uuid,'process_started',$2,$3,$4::jsonb)`, p.ID, participantID, p.CurrentNode, string(metadata)); err != nil {
		return Process{}, err
	}
	// Persist the exact decision already evaluated above. Do not call Registry
	// again: process creation and its correlated parity observation commit atomically.
	startRequest.Process = p
	if err = s.ObserveRegistryDecisionTx(ctx, tx, startRequest, registryDecision, nil); err != nil {
		return Process{}, fmt.Errorf("persist workflow.start parity observation in process transaction: %w", err)
	}
	if err = tx.Commit(); err != nil {'''
authority = replace_once(authority, old_event, new_event, "workflow.start transaction observation")

e2e = src["e2e"]
old_check = '''	for _, operation := range expected {
		counts, ok := seen[operation]
		if !ok || counts.total == 0 {
			t.Errorf("operation %s emitted no durable parity observation", operation)
			continue
		}
		if counts.nonMatches != 0 || counts.matches != counts.total {
			t.Errorf("operation %s parity total=%d matches=%d non_matches=%d", operation, counts.total, counts.matches, counts.nonMatches)
		}
	}

	for _, approved := range []string{"true", "false"} {'''
new_check = '''	for _, operation := range expected {
		counts, ok := seen[operation]
		if !ok || counts.total == 0 {
			t.Errorf("operation %s emitted no durable parity observation", operation)
			continue
		}
		if counts.nonMatches != 0 || counts.matches != counts.total {
			t.Errorf("operation %s parity total=%d matches=%d non_matches=%d", operation, counts.total, counts.matches, counts.nonMatches)
		}
	}

	// Every successful start must be linked to its created process and to the
	// exact durable AuthorizationService decision audit; no second Registry
	// evaluation is performed to manufacture this observation.
	var startObservations, distinctStartProcesses, brokenStartAuditLinks int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*), count(DISTINCT p.process_id),
		       count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL
		                         OR a.correlation_id IS DISTINCT FROM p.request_id)
		FROM public.governance_authorization_parity_observations p
		LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.operation='workflow.start'
		  AND p.process_id IN ($1::uuid,$2::uuid,$3::uuid)`,
		mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&startObservations, &distinctStartProcesses, &brokenStartAuditLinks); err != nil {
		t.Fatalf("verify workflow.start process correlation and Registry audit links: %v", err)
	}
	if startObservations != 3 || distinctStartProcesses != 3 || brokenStartAuditLinks != 0 {
		t.Fatalf("workflow.start observations=%d want=3 distinct_processes=%d want=3 broken_audit_links=%d want=0",
			startObservations, distinctStartProcesses, brokenStartAuditLinks)
	}

	for _, approved := range []string{"true", "false"} {'''
e2e = replace_once(e2e, old_check, new_check, "add workflow.start E2E correlation assertion")

if '"database/sql"' not in store.split("import (", 1)[1].split(")", 1)[0]:
    raise SystemExit("store.go must import database/sql; no files written")
if "ObserveRegistryDecisionTx" not in store or "persistGovernanceParityObservationWithExecutor" not in store:
    raise SystemExit("transactional observation helpers missing; no files written")
if "startRequest.Process = p" not in authority:
    raise SystemExit("workflow.start process correlation assignment missing; no files written")

for name, content in (("store", store), ("authority", authority), ("e2e", e2e)):
    TARGETS[name].write_text(content, encoding="utf-8", newline="\n")

print("Stage 6.6 workflow.start correlation fix applied.")
print("Changed:")
print("  internal/governance/store.go")
print("  internal/governance/authority_store.go")
print("  internal/ai/governance_authorization_lifecycle_postgres_e2e_test.go")
print("Registry is evaluated once; its exact decision and process-linked parity observation commit atomically.")
print("Denied/indeterminate starts persist an observation without creating a process.")
print("Run gofmt and PostgreSQL lifecycle E2E before accepting this slice.")
