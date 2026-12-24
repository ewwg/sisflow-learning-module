package policy

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

type postgresAuditSubjectResolver struct {
	subject AuthorizationSubject
}

func (r postgresAuditSubjectResolver) ResolveAuthorizationSubject(_ context.Context, _ AuthorizationPrincipal, _ string) (AuthorizationSubject, error) {
	return r.subject, nil
}

type postgresAuditResourceResolver struct {
	resource AuthorizationResource
}

func (r postgresAuditResourceResolver) ResolveAuthorizationResource(_ context.Context, _ AuthorizationPrincipal, _ AuthorizationSubject, _ string) (AuthorizationResource, error) {
	return r.resource, nil
}

type postgresAuditRuleSetResolver struct {
	pin AuthorizationRuleSetPin
}

func (r postgresAuditRuleSetResolver) ResolveAuthorizationRuleSet(_ context.Context, _ AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
	return r.pin, nil
}

// TestPostgresAuthorizationAuditIntegrity exercises the real AuthorizationService,
// normalized Rule Set loader, PostgreSQL audit INSERT/read-back, and append-only
// trigger. It is opt-in and intentionally leaves one immutable audit row behind.
//
// Required environment:
//
//	SISFLOW_TEST_DATABASE_URL
//	SISFLOW_AUTH_AUDIT_TEST_RULE_SET_ID
//	SISFLOW_AUTH_AUDIT_TEST_RULE_SET_VERSION
//	SISFLOW_AUTH_AUDIT_TEST_DECISION_TYPE_ID
//	SISFLOW_AUTH_AUDIT_TEST_SCOPE
//
// Optional identity/operation values have safe test defaults.
func TestPostgresAuthorizationAuditIntegrity(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	ruleSetID := strings.TrimSpace(os.Getenv("SISFLOW_AUTH_AUDIT_TEST_RULE_SET_ID"))
	versionRaw := strings.TrimSpace(os.Getenv("SISFLOW_AUTH_AUDIT_TEST_RULE_SET_VERSION"))
	decisionTypeID := strings.TrimSpace(os.Getenv("SISFLOW_AUTH_AUDIT_TEST_DECISION_TYPE_ID"))
	scope := strings.TrimSpace(os.Getenv("SISFLOW_AUTH_AUDIT_TEST_SCOPE"))
	if dsn == "" || ruleSetID == "" || versionRaw == "" || decisionTypeID == "" || scope == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL and SISFLOW_AUTH_AUDIT_TEST_RULE_SET_ID, _VERSION, _DECISION_TYPE_ID, _SCOPE to run PostgreSQL authorization audit integration test")
	}
	version, err := strconv.Atoi(versionRaw)
	if err != nil || version < 1 {
		t.Fatalf("SISFLOW_AUTH_AUDIT_TEST_RULE_SET_VERSION must be a positive integer; got %q", versionRaw)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	requestID := fmt.Sprintf("authorization-audit-e2e-%d", time.Now().UnixNano())
	principal := AuthorizationPrincipal{
		Kind:      envOrDefault("SISFLOW_AUTH_AUDIT_TEST_ACTOR_KIND", "integration_test"),
		ID:        envOrDefault("SISFLOW_AUTH_AUDIT_TEST_ACTOR_ID", "authorization-audit-test"),
		Caller:    envOrDefault("SISFLOW_AUTH_AUDIT_TEST_CALLER", "policy.postgres_audit_integrity_test"),
		RequestID: requestID,
	}
	command := AuthorizationCommand{
		DecisionTypeID: decisionTypeID,
		Operation:      envOrDefault("SISFLOW_AUTH_AUDIT_TEST_OPERATION", "audit.integrity.test"),
		Scope:          scope,
		SubjectRef:     "authorization-audit-test-subject",
		ResourceRef:    "authorization-audit-test-resource",
	}
	subject := AuthorizationSubject{
		Kind: envOrDefault("SISFLOW_AUTH_AUDIT_TEST_SUBJECT_KIND", "integration_test_subject"),
		ID:   requestID + "-subject",
		Attributes: map[string]any{
			"subject.test_marker": requestID,
		},
	}
	resource := AuthorizationResource{
		Type: envOrDefault("SISFLOW_AUTH_AUDIT_TEST_RESOURCE_TYPE", "integration_test_resource"),
		ID:   requestID + "-resource",
		Attributes: map[string]any{
			"resource.test_marker": requestID,
		},
	}

	service := &AuthorizationService{
		DB:               db,
		SubjectResolver:  postgresAuditSubjectResolver{subject: subject},
		ResourceResolver: postgresAuditResourceResolver{resource: resource},
		RuleSetResolver:  postgresAuditRuleSetResolver{pin: AuthorizationRuleSetPin{RuleSetID: ruleSetID, Version: version}},
	}
	result, err := service.Authorize(ctx, principal, command)
	if err != nil {
		t.Fatalf("AuthorizationService.Authorize: %v", err)
	}
	if result.AuditID <= 0 {
		t.Fatalf("Authorize returned no durable audit id: %+v", result)
	}
	if result.Decision.Outcome != AuthorizationAllowed &&
		result.Decision.Outcome != AuthorizationNotAllowed &&
		result.Decision.Outcome != AuthorizationIndeterminate {
		t.Fatalf("unexpected authorization outcome %q", result.Decision.Outcome)
	}

	var (
		correlationID, actorKind, actorID, caller                   string
		gotDecisionType, operation, gotScope                        string
		subjectKind, subjectID, resourceType, resourceID            string
		policyID, ruleSetIDStored, outcome, rationale               string
		policyVersion, ruleSetVersion                               int
		matchedRaw, missingRaw, requestRaw, factsRaw, provenanceRaw []byte
	)
	err = db.QueryRowContext(ctx, `
		SELECT correlation_id, actor_kind, actor_id, caller,
		       decision_type_id, operation, scope,
		       subject_kind, subject_id, resource_type, resource_id,
		       policy_id, policy_version, rule_set_id, rule_set_version,
		       outcome, matched_rule_ids, missing_context, rationale,
		       request_snapshot, facts_snapshot, fact_provenance
		FROM public.policy_authorization_decisions
		WHERE id = $1
	`, result.AuditID).Scan(
		&correlationID, &actorKind, &actorID, &caller,
		&gotDecisionType, &operation, &gotScope,
		&subjectKind, &subjectID, &resourceType, &resourceID,
		&policyID, &policyVersion, &ruleSetIDStored, &ruleSetVersion,
		&outcome, &matchedRaw, &missingRaw, &rationale,
		&requestRaw, &factsRaw, &provenanceRaw,
	)
	if err != nil {
		t.Fatalf("read back authorization audit row %d: %v", result.AuditID, err)
	}

	if correlationID != requestID || actorKind != principal.Kind || actorID != principal.ID ||
		caller != principal.Caller || gotDecisionType != command.DecisionTypeID ||
		operation != command.Operation || gotScope != command.Scope ||
		subjectKind != subject.Kind || subjectID != subject.ID ||
		resourceType != resource.Type || resourceID != resource.ID ||
		policyID != result.PolicyID || policyVersion != result.PolicyVersion ||
		ruleSetIDStored != ruleSetID || ruleSetVersion != version ||
		outcome != result.Decision.Outcome || rationale != result.Decision.Rationale {
		t.Fatalf("persisted audit columns differ from the authorization result: id=%d outcome=%s policy=%s@%d ruleset=%s@%d",
			result.AuditID, outcome, policyID, policyVersion, ruleSetIDStored, ruleSetVersion)
	}

	var matched []string
	var missing []string
	var requestSnapshot map[string]any
	var factsSnapshot map[string]any
	var provenance map[string]any
	for name, raw := range map[string][]byte{
		"matched_rule_ids": matchedRaw,
		"missing_context":  missingRaw,
		"request_snapshot": requestRaw,
		"facts_snapshot":   factsRaw,
		"fact_provenance":  provenanceRaw,
	} {
		if len(raw) == 0 {
			t.Fatalf("%s is empty in persisted audit row", name)
		}
	}
	if err := json.Unmarshal(matchedRaw, &matched); err != nil {
		t.Fatalf("decode matched_rule_ids: %v", err)
	}
	if err := json.Unmarshal(missingRaw, &missing); err != nil {
		t.Fatalf("decode missing_context: %v", err)
	}
	if err := json.Unmarshal(requestRaw, &requestSnapshot); err != nil {
		t.Fatalf("decode request_snapshot: %v", err)
	}
	if err := json.Unmarshal(factsRaw, &factsSnapshot); err != nil {
		t.Fatalf("decode facts_snapshot: %v", err)
	}
	if err := json.Unmarshal(provenanceRaw, &provenance); err != nil {
		t.Fatalf("decode fact_provenance: %v", err)
	}
	if requestSnapshot["principal"] == nil || requestSnapshot["command"] == nil ||
		requestSnapshot["resolved_subject"] == nil || requestSnapshot["resolved_resource"] == nil ||
		requestSnapshot["selected_policy"] == nil || requestSnapshot["selected_rule_set"] == nil {
		t.Fatalf("request_snapshot is incomplete: %s", requestRaw)
	}
	if fmt.Sprint(requestSnapshot["selected_policy"].(map[string]any)["policy_id"]) != result.PolicyID ||
		fmt.Sprint(requestSnapshot["selected_rule_set"].(map[string]any)["rule_set_id"]) != ruleSetID {
		t.Fatalf("request_snapshot policy pins do not match audit columns: %s", requestRaw)
	}
	if factsSnapshot == nil || provenance == nil {
		t.Fatalf("facts/provenance snapshots must be JSON objects: facts=%s provenance=%s", factsRaw, provenanceRaw)
	}
	if len(matched) != len(result.Decision.MatchedRuleIDs) || len(missing) != len(result.Decision.MissingContext) {
		t.Fatalf("persisted rule/context arrays differ from decision: matched=%v missing=%v decision=%+v", matched, missing, result.Decision)
	}

	// UPDATE and DELETE are attempted in isolated transactions. The trigger must
	// reject both operations; rollback restores the transaction after each error.
	for _, mutation := range []struct {
		name string
		sql  string
	}{
		{name: "UPDATE", sql: `UPDATE public.policy_authorization_decisions SET rationale = rationale WHERE id = $1`},
		{name: "DELETE", sql: `DELETE FROM public.policy_authorization_decisions WHERE id = $1`},
	} {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("begin %s immutability probe: %v", mutation.name, err)
		}
		_, mutationErr := tx.ExecContext(ctx, mutation.sql, result.AuditID)
		_ = tx.Rollback()
		if mutationErr == nil {
			t.Fatalf("append-only trigger allowed %s for audit row %d", mutation.name, result.AuditID)
		}
		if !strings.Contains(strings.ToLower(mutationErr.Error()), "append-only") {
			t.Fatalf("%s failed for an unexpected reason, not the append-only trigger: %v", mutation.name, mutationErr)
		}
	}

	var remaining int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM public.policy_authorization_decisions WHERE id = $1`,
		result.AuditID,
	).Scan(&remaining); err != nil {
		t.Fatalf("verify audit row remains after rejected mutations: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("audit row %d was not preserved after immutability probes; count=%d", result.AuditID, remaining)
	}

	t.Logf("PostgreSQL authorization audit integrity PASS: audit_id=%d outcome=%s policy=%s@%d ruleset=%s@%d; INSERT/read-back and UPDATE/DELETE rejection verified",
		result.AuditID, outcome, policyID, policyVersion, ruleSetIDStored, ruleSetVersion)
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
