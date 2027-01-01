package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/policy"
)

// TestGovernanceProcessReadAuthorizationPostgresE2E exercises the actual
// Governance tool execution path against PostgreSQL. It verifies that the
// process-pinned Registry decision is authoritative and that its correlated
// decision/parity audits are persisted before process data is returned.
func TestGovernanceProcessReadAuthorizationPostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Governance process authorization PostgreSQL E2E")
	}

	// Keep the diagnostic run long enough to identify the blocked stage. The
	// stage logger below reports where time is spent; this is not a success
	// criterion and does not relax fail-closed behavior.
	t.Setenv("SISFLOW_AUTHORIZATION_DIAGNOSTICS", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	monitorCtx, stopMonitor := context.WithCancel(ctx)
	defer stopMonitor()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-monitorCtx.Done():
				return
			case <-ticker.C:
				stats := db.Stats()
				log.Printf("Governance E2E DB pool: open=%d in_use=%d idle=%d wait_count=%d wait_duration=%s max_open=%d",
					stats.OpenConnections, stats.InUse, stats.Idle, stats.WaitCount, stats.WaitDuration, stats.MaxOpenConnections)
			}
		}
	}()

	var workflowID string
	var workflowVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT graph_id, version
		FROM public.governance_graph_definitions
		WHERE graph_type='workflow' AND status='published'
		ORDER BY version DESC, graph_id LIMIT 1
	`).Scan(&workflowID, &workflowVersion); err != nil {
		t.Fatalf("published Workflow Graph is required: %v", err)
	}

	var organizationID string
	var organizationVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT graph_id, version
		FROM public.governance_graph_definitions
		WHERE graph_type='organization' AND status='published'
		ORDER BY version DESC, graph_id LIMIT 1
	`).Scan(&organizationID, &organizationVersion); err != nil {
		t.Fatalf("published Organization Graph is required: %v", err)
	}

	const policyID = "sisflow-ai-governance-policy"
	var policyVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT version FROM public.governance_graph_definitions
		WHERE graph_type='policy' AND graph_id=$1 AND status='published'
		ORDER BY version DESC LIMIT 1
	`, policyID).Scan(&policyVersion); err != nil {
		t.Fatalf("published Governance Policy Graph %s is required: %v", policyID, err)
	}

	registryPolicyID, expectedRuleSetID := governanceRegistryIdentityForPolicyGraphVersion(policyVersion)
	if registryPolicyID == "" || expectedRuleSetID == "" {
		t.Fatalf("no Governance Registry identity configured for Policy Graph %s@%d", policyID, policyVersion)
	}
	var registryPolicyVersion, pinnedRuleSetVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT rs.policy_version, p.rule_set_version
		FROM public.governance_policy_registry_pins p
		JOIN public.policy_registry_rule_sets rs
		  ON rs.rule_set_id=p.rule_set_id AND rs.version=p.rule_set_version
		JOIN public.policy_registry_documents d
		  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version AND d.status='published'
		WHERE p.graph_type='policy'
		  AND p.policy_graph_id=$1 AND p.policy_graph_version=$2
		  AND p.rule_set_id=$3
		  AND rs.policy_id=$4
		  AND rs.decision_type_id='governance.action' AND rs.scope='governance'
	`, policyID, policyVersion, expectedRuleSetID, registryPolicyID).Scan(&registryPolicyVersion, &pinnedRuleSetVersion); err != nil {
		t.Fatalf("published Governance Registry Rule Set pin for %s@%d is required: %v", policyID, policyVersion, err)
	}
	if registryPolicyVersion < 1 || pinnedRuleSetVersion < 1 {
		t.Fatalf("invalid Governance Registry pin: policy version=%d, Rule Set version=%d", registryPolicyVersion, pinnedRuleSetVersion)
	}

	store := governance.NewGraphStore(db)
	orgDoc, orgStatus, err := store.Get(ctx, governance.GraphOrganization, organizationID, organizationVersion)
	if err != nil {
		t.Fatalf("load published Organization Graph: %v", err)
	}
	if orgStatus != "published" {
		t.Fatalf("Organization Graph status=%q, want published", orgStatus)
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		t.Fatalf("decode Organization Graph: %v", err)
	}
	for _, participantID := range []string{"trainer", "curator"} {
		found := false
		for _, participant := range org.Participants {
			if participant.ID == participantID && participant.Kind == "agent" && participant.Status == "active" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("published Organization Graph %s@%d must contain active agent %q", organizationID, organizationVersion, participantID)
		}
	}

	for _, roleID := range []string{"trainer", "curator"} {
		var enabled bool
		if err := db.QueryRowContext(ctx, `
			SELECT EXISTS(SELECT 1 FROM public.ai_roles WHERE role_id=$1 AND enabled=true)
		`, roleID).Scan(&enabled); err != nil {
			t.Fatalf("check enabled AI role %q: %v", roleID, err)
		}
		if !enabled {
			t.Fatalf("enabled AI role %q is required for the real Governance tool path", roleID)
		}
	}

	var suffix string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&suffix); err != nil {
		t.Fatalf("generate isolated fixture suffix: %v", err)
	}

	var processID, decoyProcessID, directiveID, assignmentID string
	cleanup := func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if processID != "" {
			_, _ = db.ExecContext(cleanCtx, `
				DELETE FROM public.policy_authorization_decisions
				WHERE caller='governance.runtime' AND resource_type='workflow' AND resource_id=$1
			`, processID)
		}
		if decoyProcessID != "" {
			_, _ = db.ExecContext(cleanCtx, `
				DELETE FROM public.policy_authorization_decisions
				WHERE (caller='governance.runtime' OR caller='governance.security_e2e')
				  AND resource_type='workflow' AND resource_id=$1
			`, decoyProcessID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_events WHERE process_id=$1::uuid`, decoyProcessID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_instances WHERE id=$1::uuid`, decoyProcessID)
		}
		if assignmentID != "" {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, assignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, assignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, assignmentID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignments WHERE id=$1::uuid`, assignmentID)
		}
		if directiveID != "" {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directive_events WHERE directive_id=$1::uuid`, directiveID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_directives WHERE id=$1::uuid`, directiveID)
		}
		if processID != "" {
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_events WHERE process_id=$1::uuid`, processID)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_process_instances WHERE id=$1::uuid`, processID)
		}
	}
	t.Cleanup(cleanup)

	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.governance_process_instances
			(graph_id,graph_version,current_node,status,context,created_by,
			 organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES ($1,$2,'execution','running','{}'::jsonb,'local-user',$3,$4,$5,$6)
		RETURNING id::text
	`, workflowID, workflowVersion, organizationID, organizationVersion, policyID, policyVersion).Scan(&processID); err != nil {
		t.Fatalf("insert isolated Governance process: %v", err)
	}

	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.governance_directives(process_id,title,body,created_by)
		VALUES ($1::uuid,$2,$3,'local-user')
		RETURNING id::text
	`, processID, "Authorization E2E "+suffix, "Isolated process-read authorization fixture").Scan(&directiveID); err != nil {
		t.Fatalf("insert isolated Governance directive: %v", err)
	}

	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.governance_assignments
			(directive_id,process_id,title,instructions,assigned_to,status,created_by,started_at,started_by)
		VALUES ($1::uuid,$2::uuid,$3,$4,'trainer','assigned','local-user',now(),'local-user')
		RETURNING id::text
	`, directiveID, processID, "Authorization E2E "+suffix, "Isolated assigned process-read fixture").Scan(&assignmentID); err != nil {
		t.Fatalf("insert active Trainer assignment: %v", err)
	}

	// A second real process provides a resource that exists in PostgreSQL but
	// is not the process bound into the SubjectRef. It deliberately has no
	// Trainer assignment.
	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.governance_process_instances
			(graph_id,graph_version,current_node,status,context,created_by,
			 organization_graph_id,organization_version,policy_graph_id,policy_version)
		VALUES ($1,$2,'execution','running','{}'::jsonb,'local-user',$3,$4,$5,$6)
		RETURNING id::text
	`, workflowID, workflowVersion, organizationID, organizationVersion, policyID, policyVersion).Scan(&decoyProcessID); err != nil {
		t.Fatalf("insert isolated unassigned Governance process: %v", err)
	}

	process, err := store.GetProcess(ctx, processID)
	if err != nil {
		t.Fatalf("load isolated process: %v", err)
	}
	runtime := &GovernanceRuntime{Store: store}

	// Execute the same Governance tool operations used by AI roles. The actor
	// binding is supplied through the trusted execution context, not tool JSON.
	cases := []struct {
		name        string
		actor       string
		operation   string
		wantAllowed bool
	}{
		{"assigned agent reads process", "trainer", "read_process", true},
		{"unassigned agent cannot read process", "curator", "read_process", false},
		{"assigned agent reads process events", "trainer", "read_process_events", true},
		{"unassigned agent cannot read process events", "curator", "read_process_events", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requestCtx := WithGovernanceParticipant(ctx, tc.actor)
			role := RoleTrainer
			if tc.actor == "curator" {
				role = RoleCurator
			}
			raw := fmt.Sprintf(`{"operation":%q,"process_id":%q}`, tc.operation, processID)
			_, callErr := runtime.Execute(requestCtx, role, raw)
			if tc.wantAllowed && callErr != nil {
				t.Fatalf("expected operation to be allowed for %s: %v", tc.actor, callErr)
			}
			if !tc.wantAllowed {
				if callErr == nil {
					t.Fatalf("expected operation to be denied for unassigned actor %s", tc.actor)
				}
				// A timeout, Registry failure, missing data, or any unrelated
				// error is not proof of a policy denial. Registry must return its
				// explicit authorization-denied result.
				if !strings.Contains(callErr.Error(), "Governance Registry denied operation:") {
					t.Fatalf("expected explicit Registry authorization denial for %s, got unrelated error: %v", tc.actor, callErr)
				}
			}
		})
	}

	// Stage 6.5 persists the comparison independently from the Registry's
	// decision audit. All four process read attempts (including the two denials)
	// must have a durable parity observation with the same process identity.
	var parityTotal, parityMatches, parityMismatches, parityErrors, correlatedAudits int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE parity_status='match'),
		       count(*) FILTER (WHERE parity_status='mismatch'),
		       count(*) FILTER (WHERE parity_status='evaluation_error'),
		       count(*) FILTER (WHERE registry_audit_id IS NOT NULL)
		FROM public.governance_authorization_parity_observations
		WHERE process_id=$1::uuid AND operation IN ('process.read','process.events.read')
	`, processID).Scan(&parityTotal, &parityMatches, &parityMismatches, &parityErrors, &correlatedAudits); err != nil {
		t.Fatalf("read durable Governance parity observations: %v", err)
	}
	if parityTotal != 4 || parityMatches != 4 || parityMismatches != 0 || parityErrors != 0 || correlatedAudits != 4 {
		t.Fatalf("Governance read parity observations total=%d matches=%d mismatches=%d errors=%d correlated_audits=%d; want 4/4/0/0/4", parityTotal, parityMatches, parityMismatches, parityErrors, correlatedAudits)
	}
	var correlationMismatches int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM public.governance_authorization_parity_observations p
		JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
		WHERE p.process_id=$1::uuid AND p.operation IN ('process.read','process.events.read')
		  AND a.correlation_id IS DISTINCT FROM p.request_id
	`, processID).Scan(&correlationMismatches); err != nil {
		t.Fatalf("verify Registry audit correlation ids: %v", err)
	}
	if correlationMismatches != 0 {
		t.Fatalf("%d Registry audits do not match parity request IDs", correlationMismatches)
	}
	var parityObservationID int64
	if err := db.QueryRowContext(ctx, `SELECT max(id) FROM public.governance_authorization_parity_observations WHERE process_id=$1::uuid`, processID).Scan(&parityObservationID); err != nil {
		t.Fatalf("load parity observation id for append-only checks: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE public.governance_authorization_parity_observations SET legacy_gate='tampered' WHERE id=$1`, parityObservationID); err == nil {
		t.Fatal("Governance parity observation UPDATE unexpectedly succeeded")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM public.governance_authorization_parity_observations WHERE id=$1`, parityObservationID); err == nil {
		t.Fatal("Governance parity observation DELETE unexpectedly succeeded")
	}

	// Exercise the real PostgreSQL-backed AuthorizationService directly.
	// SubjectRef is resolved against the first process; ResourceRef is then
	// deliberately substituted with a different, existing process. The
	// server-side Subject/Resource binding guard must reject this before
	// facts are loaded or an audit decision is written.
	authorizer, err := newGovernanceProcessReadAuthorizer(db)
	if err != nil {
		t.Fatalf("create PostgreSQL-backed Governance authorizer: %v", err)
	}
	// Direct AuthorizationService calls must use the same structured trusted
	// resource reference as AuthorizeOperation. A bare process UUID is no
	// longer a valid ResourceRef after the resolver began validating the
	// process/resource/target tuple.
	resourceRefForWithAttributes := func(processID string, attributes map[string]any) string {
		t.Helper()
		raw, marshalErr := json.Marshal(governanceProcessResourceRef{
			ProcessID:  processID,
			Resource:   "workflow." + process.GraphID,
			Attributes: attributes,
		})
		if marshalErr != nil {
			t.Fatalf("encode trusted Governance resource reference: %v", marshalErr)
		}
		return string(raw)
	}
	resourceRefFor := func(processID string) string {
		return resourceRefForWithAttributes(processID, nil)
	}
	mismatchRequestID := "governance-security-e2e-binding:" + suffix
	_, mismatchErr := authorizer.service.Authorize(ctx,
		policy.AuthorizationPrincipal{
			Kind: "governance_participant", ID: "trainer",
			Caller: "governance.security_e2e", RequestID: mismatchRequestID,
		},
		policy.AuthorizationCommand{
			DecisionTypeID: "governance.action", Operation: "process.read", Scope: "governance",
			SubjectRef: "trainer|" + processID, ResourceRef: resourceRefFor(decoyProcessID),
		},
	)
	if mismatchErr == nil {
		t.Fatal("AuthorizationService accepted a ResourceRef for a process different from the process bound to SubjectRef")
	}
	var mismatchAuditCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM public.policy_authorization_decisions
		WHERE correlation_id=$1
	`, mismatchRequestID).Scan(&mismatchAuditCount); err != nil {
		t.Fatalf("check audit absence for rejected subject/resource substitution: %v", err)
	}
	if mismatchAuditCount != 0 {
		t.Fatalf("subject/resource substitution wrote %d audit decisions before resolution completed; want 0", mismatchAuditCount)
	}

	// Positive control for the provider's source of truth: the Trainer is
	// authenticated and has a valid role, but has no assignment, initiation,
	// or ownership relation to the decoy process. The real provider must read
	// PostgreSQL and return resource.process.access=false. The request also
	// attempts to spoof that fact and related ownership/role attributes in its
	// opaque resource selector; none may override server-resolved context.
	negativeRequestID := "governance-security-e2e-unassigned:" + suffix
	negativeResult, err := authorizer.service.Authorize(ctx,
		policy.AuthorizationPrincipal{
			Kind: "governance_participant", ID: "trainer",
			Caller: "governance.security_e2e", RequestID: negativeRequestID,
		},
		policy.AuthorizationCommand{
			DecisionTypeID: "governance.action", Operation: "process.read", Scope: "governance",
			SubjectRef: "trainer|" + decoyProcessID,
			ResourceRef: resourceRefForWithAttributes(decoyProcessID, map[string]any{
				// These caller-supplied values must not become trusted authorization facts.
				"resource.process.access":    true,
				"resource.created_by":        "trainer",
				"subject.role.owner":         true,
				"resource.target.role.owner": true,
			}),
		},
	)
	if err != nil {
		t.Fatalf("authorize Trainer against unassigned real PostgreSQL process: %v", err)
	}
	if negativeResult.Decision.Outcome != policy.AuthorizationNotAllowed {
		t.Fatalf("unassigned Trainer outcome=%q, want %q", negativeResult.Decision.Outcome, policy.AuthorizationNotAllowed)
	}
	var outcome string
	var factsRaw, provenanceRaw []byte
	if err := db.QueryRowContext(ctx, `
		SELECT outcome, facts_snapshot, fact_provenance
		FROM public.policy_authorization_decisions
		WHERE id=$1
	`, negativeResult.AuditID).Scan(&outcome, &factsRaw, &provenanceRaw); err != nil {
		t.Fatalf("read PostgreSQL audit for unassigned Trainer: %v", err)
	}
	if outcome != policy.AuthorizationNotAllowed {
		t.Fatalf("persisted unassigned Trainer outcome=%q, want %q", outcome, policy.AuthorizationNotAllowed)
	}
	var facts map[string]any
	if err := json.Unmarshal(factsRaw, &facts); err != nil {
		t.Fatalf("decode unassigned Trainer facts snapshot: %v", err)
	}
	if allowed, ok := facts["resource.process.access"].(bool); !ok || allowed {
		t.Fatalf("PostgreSQL-backed resource.process.access=%v, want false", facts["resource.process.access"])
	}
	var provenance map[string]struct {
		Provider  string `json:"provider"`
		SourceRef string `json:"source_ref"`
	}
	if err := json.Unmarshal(provenanceRaw, &provenance); err != nil {
		t.Fatalf("decode unassigned Trainer fact provenance: %v", err)
	}
	source, ok := provenance["resource.process.access"]
	if !ok || source.Provider != "governance-process-access-fact-provider" ||
		source.SourceRef != "governance-process:"+decoyProcessID {
		t.Fatalf("unexpected PostgreSQL fact provenance: %#v", source)
	}

	// A syntactically valid but nonexistent process must be rejected before
	// either process data or process events can be returned.
	missingProcessCtx := WithGovernanceParticipant(ctx, "trainer")
	if _, err := runtime.Execute(missingProcessCtx, RoleTrainer,
		`{"operation":"read_process","process_id":"00000000-0000-4000-8000-000000000001"}`); err == nil {
		t.Fatal("reading a nonexistent process must fail")
	}

	// The Registry must have independently evaluated and audited all four
	// requests against the exact process-pinned Policy Graph and its immutable
	// Registry Rule Set pin discovered above.
	rows, err := db.QueryContext(ctx, `
		SELECT operation, subject_id, outcome, policy_id, policy_version,
		       rule_set_id, rule_set_version, facts_snapshot, fact_provenance
		FROM public.policy_authorization_decisions
		WHERE caller='governance.runtime'
		  AND resource_type='workflow' AND resource_id=$1
		ORDER BY id
	`, process.ID)
	if err != nil {
		t.Fatalf("query Governance authorization audit: %v", err)
	}
	defer rows.Close()

	seen := map[string]bool{}
	for rows.Next() {
		var operation, subjectID, outcome, auditedPolicyID, ruleSetID string
		var auditedPolicyVersion, ruleSetVersion int
		var factsRaw, provenanceRaw []byte
		if err := rows.Scan(&operation, &subjectID, &outcome, &auditedPolicyID,
			&auditedPolicyVersion, &ruleSetID, &ruleSetVersion, &factsRaw, &provenanceRaw); err != nil {
			t.Fatalf("scan Governance authorization audit: %v", err)
		}
		key := operation + "|" + subjectID
		if seen[key] {
			t.Errorf("duplicate audit decision for %s", key)
		}
		seen[key] = true
		wantOutcome := "not_allowed"
		if subjectID == "trainer" {
			wantOutcome = "allowed"
		}
		if outcome != wantOutcome {
			t.Errorf("%s outcome=%q, want %q", key, outcome, wantOutcome)
		}
		if auditedPolicyID != registryPolicyID || auditedPolicyVersion != registryPolicyVersion ||
			ruleSetID != expectedRuleSetID || ruleSetVersion != pinnedRuleSetVersion {
			t.Errorf("%s used unexpected policy pin %s@%d / %s@%d",
				key, auditedPolicyID, auditedPolicyVersion, ruleSetID, ruleSetVersion)
		}
		var facts map[string]any
		if err := json.Unmarshal(factsRaw, &facts); err != nil {
			t.Errorf("%s has invalid facts snapshot: %v", key, err)
		} else if got, ok := facts["resource.process.access"].(bool); !ok || got != (subjectID == "trainer") {
			t.Errorf("%s resource.process.access=%v, want %v", key, facts["resource.process.access"], subjectID == "trainer")
		}
		var provenance map[string]struct {
			Provider  string `json:"provider"`
			SourceRef string `json:"source_ref"`
		}
		if err := json.Unmarshal(provenanceRaw, &provenance); err != nil {
			t.Errorf("%s has invalid fact provenance: %v", key, err)
		} else if source, ok := provenance["resource.process.access"]; !ok ||
			source.Provider != "governance-process-access-fact-provider" || source.SourceRef == "" {
			t.Errorf("%s has unexpected process-access fact provenance: %#v", key, source)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate Governance authorization audit: %v", err)
	}
	if len(seen) != 4 {
		t.Fatalf("Registry audit contains %d decisions, want 4; decisions=%v", len(seen), seen)
	}
}
