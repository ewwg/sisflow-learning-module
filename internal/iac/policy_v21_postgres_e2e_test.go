package iac

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// TestOrganizationV7PolicyV21RestrictionAuthorizationPostgresE2E exercises
// the published PostgreSQL graph snapshot, trusted identity resolution,
// authoritative subject lookup, IAC evaluation, and append-only IAC audit.
//
// It deliberately creates three new audit records and leaves them in place.
// No published graph, historical decision, process, or existing audit row is
// modified.
//
// Required environment:
//
//	SISFLOW_TEST_DATABASE_URL
func TestOrganizationV7PolicyV21RestrictionAuthorizationPostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Organization v7 / latest published Policy PostgreSQL IAC E2E")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	var orgVersion, policyVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT version FROM public.governance_graph_definitions
		WHERE graph_type='organization' AND graph_id='sisflow-organization' AND status='published'
		ORDER BY version DESC LIMIT 1
	`).Scan(&orgVersion); err != nil {
		t.Fatalf("load latest published Organization Graph version: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT version FROM public.governance_graph_definitions
		WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy' AND status='published'
		ORDER BY version DESC LIMIT 1
	`).Scan(&policyVersion); err != nil {
		t.Fatalf("load latest published Policy Graph version: %v", err)
	}
	if orgVersion < 7 {
		t.Fatalf("published graph versions are Organization=%d Policy=%d; this E2E requires Organization v7 or later", orgVersion, policyVersion)
	}

	var auditReady bool
	if err := db.QueryRowContext(ctx, `
		SELECT to_regclass('public.iac_access_decisions') IS NOT NULL
		   AND EXISTS (
		       SELECT 1 FROM pg_trigger
		       WHERE tgrelid=to_regclass('public.iac_access_decisions')
		         AND tgname='trg_iac_access_decisions_append_only'
		         AND NOT tgisinternal
		   )
	`).Scan(&auditReady); err != nil {
		t.Fatalf("verify IAC audit schema: %v", err)
	}
	if !auditReady {
		t.Fatal("IAC append-only audit schema is missing; apply db/migrations/20261220_01_iac_access_decisions.sql")
	}

	authorizer, err := NewPostgresGovernanceAuthorizer(db, "sisflow-organization", "sisflow-ai-governance-policy")
	if err != nil {
		t.Fatalf("create PostgreSQL IAC authorizer: %v", err)
	}
	var auditHighWatermark int64
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(max(id), 0) FROM public.iac_access_decisions`).Scan(&auditHighWatermark); err != nil {
		t.Fatalf("read IAC audit high-water mark: %v", err)
	}

	tests := []struct {
		name       string
		subjectID  string
		wantEffect DecisionEffect
		wantRule   string
	}{
		{
			name:       "Regime and Control Head may apply restrictions",
			subjectID:  "regime-control-head",
			wantEffect: EffectAllow,
			wantRule:   "regime-control-head-restriction-apply",
		},
		{
			name:       "Owner may apply restrictions",
			subjectID:  "owner",
			wantEffect: EffectAllow,
			wantRule:   "owner-can-regime_control-restriction-apply",
		},
		{
			name:       "Administrative Apparatus Head may not apply restrictions",
			subjectID:  "administrative-apparatus-head",
			wantEffect: EffectDeny,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			requestCtx := WithTrustedSubjectID(ctx, tc.subjectID)
			decision, authorizeErr := authorizer.Service.Authorize(requestCtx, AccessRequest{
				Operation: Operation{ID: "regime_control.restriction.apply"},
				Object:    ObjectRef{Type: "subject", ID: "sissy"},
				Context:   AccessContext{Resource: "participant.sissy"},
			})
			if authorizeErr != nil {
				t.Fatalf("PostgreSQL IAC authorization: %v", authorizeErr)
			}
			if decision.Effect != tc.wantEffect {
				t.Fatalf("decision=%+v, want effect %q", decision, tc.wantEffect)
			}
			if decision.OrganizationGraph != "sisflow-organization" || decision.OrganizationVersion != orgVersion ||
				decision.PolicyGraph != "sisflow-ai-governance-policy" || decision.PolicyVersion != policyVersion {
				t.Fatalf("decision used unexpected graph pins: %+v", decision)
			}
			if tc.wantRule != "" && decision.PolicyRuleID != tc.wantRule {
				t.Fatalf("matched policy rule %q, want %q: %+v", decision.PolicyRuleID, tc.wantRule, decision)
			}
			if tc.wantEffect == EffectDeny && decision.PolicyRuleID != "" {
				t.Fatalf("Administrative Apparatus Head unexpectedly matched a policy rule: %+v", decision)
			}
		})
	}

	rows, err := db.QueryContext(ctx, `
		SELECT id, subject_id, operation_id, object_type, object_id, effect,
		       policy_rule_id, organization_graph_id, organization_version,
		       policy_graph_id, policy_version, decision
		FROM public.iac_access_decisions
		WHERE id > $1 AND operation_id='regime_control.restriction.apply'
		  AND object_type='subject' AND object_id='sissy'
		  AND subject_id IN ('regime-control-head','owner','administrative-apparatus-head')
		ORDER BY id
	`, auditHighWatermark)
	if err != nil {
		t.Fatalf("read back newly written IAC audit rows: %v", err)
	}
	defer rows.Close()

	type auditRecord struct {
		id        int64
		subject   string
		effect    string
		rule      sql.NullString
		orgID     sql.NullString
		orgVer    sql.NullInt64
		policyID  sql.NullString
		policyVer sql.NullInt64
		decision  []byte
	}
	var records []auditRecord
	for rows.Next() {
		var record auditRecord
		var operation, objectType, objectID string
		if err := rows.Scan(&record.id, &record.subject, &operation, &objectType, &objectID,
			&record.effect, &record.rule, &record.orgID, &record.orgVer,
			&record.policyID, &record.policyVer, &record.decision); err != nil {
			t.Fatalf("scan IAC audit row: %v", err)
		}
		if operation != "regime_control.restriction.apply" || objectType != "subject" || objectID != "sissy" {
			t.Fatalf("unexpected IAC audit resource: operation=%s object=%s:%s", operation, objectType, objectID)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate IAC audit rows: %v", err)
	}
	if len(records) != len(tests) {
		t.Fatalf("persisted %d new IAC audit rows, want %d", len(records), len(tests))
	}

	expected := map[string]struct {
		effect string
		rule   string
	}{
		"regime-control-head":           {effect: "allow", rule: "regime-control-head-restriction-apply"},
		"owner":                         {effect: "allow", rule: "owner-can-regime_control-restriction-apply"},
		"administrative-apparatus-head": {effect: "deny", rule: ""},
	}
	var firstAuditID int64
	for _, record := range records {
		want, ok := expected[record.subject]
		if !ok {
			t.Errorf("unexpected audit subject %q", record.subject)
			continue
		}
		if record.effect != want.effect || record.rule.String != want.rule ||
			!record.orgID.Valid || record.orgID.String != "sisflow-organization" ||
			!record.orgVer.Valid || record.orgVer.Int64 != int64(orgVersion) ||
			!record.policyID.Valid || record.policyID.String != "sisflow-ai-governance-policy" ||
			!record.policyVer.Valid || record.policyVer.Int64 != int64(policyVersion) {
			t.Errorf("audit row %d does not match expected decision/pins: subject=%s effect=%s rule=%q org=%s@%d policy=%s@%d",
				record.id, record.subject, record.effect, record.rule.String,
				record.orgID.String, record.orgVer.Int64, record.policyID.String, record.policyVer.Int64)
		}
		var stored AccessDecision
		if err := json.Unmarshal(record.decision, &stored); err != nil {
			t.Errorf("decode decision JSON in audit row %d: %v", record.id, err)
		} else if stored.SubjectID != record.subject || stored.Effect != DecisionEffect(record.effect) {
			t.Errorf("audit row %d JSON decision does not match columns: %+v", record.id, stored)
		}
		if firstAuditID == 0 {
			firstAuditID = record.id
		}
	}
	if firstAuditID == 0 {
		t.Fatal("no newly written IAC audit row available for append-only verification")
	}

	for _, mutation := range []struct {
		name string
		sql  string
	}{
		{name: "UPDATE", sql: `UPDATE public.iac_access_decisions SET reason=reason WHERE id=$1`},
		{name: "DELETE", sql: `DELETE FROM public.iac_access_decisions WHERE id=$1`},
	} {
		tx, beginErr := db.BeginTx(ctx, nil)
		if beginErr != nil {
			t.Fatalf("begin %s append-only probe: %v", mutation.name, beginErr)
		}
		_, mutationErr := tx.ExecContext(ctx, mutation.sql, firstAuditID)
		_ = tx.Rollback()
		if mutationErr == nil {
			t.Fatalf("IAC audit append-only trigger allowed %s for new row %d", mutation.name, firstAuditID)
		}
		if !strings.Contains(strings.ToLower(mutationErr.Error()), "append-only") {
			t.Fatalf("%s failed for an unexpected reason, not the append-only trigger: %v", mutation.name, mutationErr)
		}
	}

	t.Logf("PostgreSQL IAC E2E PASS: Organization v%d / Policy %d; three decisions persisted; audit rows are append-only (first id=%d)", orgVersion, policyVersion, firstAuditID)
}
