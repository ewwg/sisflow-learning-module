package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

// TestPostgresKnowledgeBasePolicyAuthorizationE2E exercises the real KB search,
// generic AuthorizationService, published Policy Registry Rule Set and
// content-loading path. Run only against a disposable SisFlow test database:
// authorization audit is intentionally append-only and is not cleaned up.
func TestPostgresKnowledgeBasePolicyAuthorizationE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL KB authorization E2E")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(8)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	var nonce string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&nonce); err != nil {
		t.Fatalf("generate fixture suffix: %v", err)
	}
	domainCode := "kb-auth-e2e-domain-" + nonce
	topicCode := "kb-auth-e2e-topic-" + nonce
	queryToken := "kbauthe2e" + nonce

	var domainID, topicID int64
	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.kb_domains(code,title) VALUES ($1,$2) RETURNING id`,
		domainCode, "KB authorization E2E "+nonce).Scan(&domainID); err != nil {
		t.Fatalf("insert isolated KB domain: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO public.kb_topics(code,domain_id,title,status) VALUES ($1,$2,$3,'reviewed') RETURNING id`,
		topicCode, domainID, "KB authorization E2E "+nonce).Scan(&topicID); err != nil {
		t.Fatalf("insert isolated KB topic: %v", err)
	}

	type fixture struct {
		name       string
		status     string
		visibility string
		allowed    bool
		code       string
	}
	fixtures := []fixture{
		{name: "internal-reviewed", status: "reviewed", visibility: "internal", allowed: true},
		{name: "internal-canonical", status: "canonical", visibility: "internal", allowed: true},
		{name: "public-reviewed", status: "reviewed", visibility: "public", allowed: true},
		{name: "public-canonical", status: "canonical", visibility: "public", allowed: true},
		{name: "private-draft", status: "draft", visibility: "private", allowed: false},
		{name: "private-reviewed", status: "reviewed", visibility: "private", allowed: false},
		{name: "internal-draft", status: "draft", visibility: "internal", allowed: false},
		{name: "public-deprecated", status: "deprecated", visibility: "public", allowed: false},
	}
	createdCodes := make([]string, 0, len(fixtures))
	cleanup := func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if len(createdCodes) > 0 {
			// kb_links DELETE triggers append kb_revision_events for both endpoint
			// notes. Remove links first, then events, before deleting the notes.
			if _, err := db.ExecContext(cleanupCtx, `
				DELETE FROM public.kb_links
				WHERE from_note_id IN (SELECT id FROM public.kb_notes WHERE code = ANY($1))
				   OR to_note_id   IN (SELECT id FROM public.kb_notes WHERE code = ANY($1))`, pq.Array(createdCodes)); err != nil {
				t.Errorf("delete isolated KB links: %v", err)
			}
			if _, err := db.ExecContext(cleanupCtx, `
				DELETE FROM public.kb_revision_events
				WHERE note_id IN (SELECT id FROM public.kb_notes WHERE code = ANY($1))`, pq.Array(createdCodes)); err != nil {
				t.Errorf("delete isolated KB revision events: %v", err)
			}
		}
		for _, code := range createdCodes {
			if _, err := db.ExecContext(cleanupCtx, `DELETE FROM public.kb_notes WHERE code=$1`, code); err != nil {
				t.Errorf("delete isolated KB note %s: %v", code, err)
			}
		}
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM public.kb_topics WHERE id=$1`, topicID); err != nil {
			t.Errorf("delete isolated KB topic: %v", err)
		}
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM public.kb_domains WHERE id=$1`, domainID); err != nil {
			t.Errorf("delete isolated KB domain: %v", err)
		}
	}
	t.Cleanup(cleanup)

	for i := range fixtures {
		fixtures[i].code = fmt.Sprintf("kb-auth-e2e-%s-%s", fixtures[i].name, nonce)
		body := "unique searchable token " + queryToken + " fixture " + fixtures[i].name
		_, err := db.ExecContext(ctx, `
			INSERT INTO public.kb_notes
				(code,topic_id,type,title,summary,body_md,status,visibility,importance)
			VALUES ($1,$2,'concept',$3,$4,$5,$6,$7,1)`,
			fixtures[i].code, topicID, queryToken+" "+fixtures[i].name,
			"Isolated authorization fixture", body, fixtures[i].status, fixtures[i].visibility)
		if err != nil {
			t.Fatalf("insert KB fixture %s: %v", fixtures[i].name, err)
		}
		createdCodes = append(createdCodes, fixtures[i].code)
	}

	// A permitted note points to a private note. The retrieval result must not
	// expose the linked note's code or relation because links are not authorized.
	_, err = db.ExecContext(ctx, `
		INSERT INTO public.kb_links(from_note_id,to_note_id,relation)
		SELECT src.id,dst.id,'related'
		FROM public.kb_notes src, public.kb_notes dst
		WHERE src.code=$1 AND dst.code=$2`, fixtures[0].code, fixtures[4].code)
	if err != nil {
		t.Fatalf("insert isolated KB relation: %v", err)
	}

	// Ensure this test is running against the exact published KB Rule Set.
	var policyVersion, ruleSetVersion int
	if err := db.QueryRowContext(ctx, `
		SELECT d.version, rs.version
		FROM public.policy_registry_documents d
		JOIN public.policy_registry_rule_sets rs
		  ON rs.policy_id=d.policy_id AND rs.policy_version=d.version
		WHERE d.policy_id='sisflow-kb-access' AND d.status='published'
		  AND rs.rule_set_id='sisflow-kb-access.default'
		  AND rs.decision_type_id='kb.read' AND rs.scope='kb.read'
		ORDER BY d.version DESC, rs.version DESC LIMIT 1`).
		Scan(&policyVersion, &ruleSetVersion); err != nil {
		t.Fatalf("published sisflow-kb-access Rule Set is unavailable: %v", err)
	}

	result, err := (&DataAccess{
		DB: db, KnowledgeAuthorizer: NewKnowledgeBaseAuthorizer(db),
	}).Read(ctx, "local-user", DataReadRequest{
		SourceID: "knowledge_base", RoleID: "trainer", Query: queryToken, Limit: 50,
	})
	if err != nil {
		t.Fatalf("read KB through Policy Engine: %v", err)
	}

	got := make(map[string]json.RawMessage, len(result.Records))
	for _, record := range result.Records {
		got[record.RecordID] = record.Value
	}
	allowedCount := 0
	for _, item := range fixtures {
		key := "note:" + item.code
		raw, found := got[key]
		if item.allowed {
			allowedCount++
			if !found {
				t.Errorf("allowed fixture %s was not returned", item.name)
				continue
			}
			var hit struct {
				Body      string          `json:"body_md"`
				Relations json.RawMessage `json:"relations"`
			}
			if err := json.Unmarshal(raw, &hit); err != nil {
				t.Errorf("decode allowed fixture %s: %v", item.name, err)
				continue
			}
			if !strings.Contains(hit.Body, queryToken) {
				t.Errorf("authorized fixture %s has unexpected body", item.name)
			}
			if len(hit.Relations) == 0 || string(hit.Relations) != "[]" {
				t.Errorf("fixture %s exposed relation metadata: %s", item.name, hit.Relations)
			}
			if strings.Contains(string(raw), fixtures[4].code) {
				t.Errorf("fixture %s leaked linked private resource code", item.name)
			}
		} else if found {
			t.Errorf("denied fixture %s escaped Policy Engine", item.name)
		}
	}
	if len(result.Records) != allowedCount {
		t.Errorf("returned %d records, want exactly %d allowed records", len(result.Records), allowedCount)
	}

	// Verify that every candidate decision, including denials, was durably
	// audited against the expected policy and Rule Set versions.
	for _, item := range fixtures {
		var outcome, policyID, ruleSetID string
		var gotPolicyVersion, gotRuleSetVersion int
		err := db.QueryRowContext(ctx, `
			SELECT outcome,policy_id,policy_version,rule_set_id,rule_set_version
			FROM public.policy_authorization_decisions
			WHERE caller='ai.data_access.knowledge_base'
			  AND resource_type='kb_note' AND resource_id=$1
			ORDER BY id DESC LIMIT 1`, item.code).
			Scan(&outcome, &policyID, &gotPolicyVersion, &ruleSetID, &gotRuleSetVersion)
		if err != nil {
			t.Errorf("authorization audit missing for %s: %v", item.name, err)
			continue
		}
		wantOutcome := "not_allowed"
		if item.allowed {
			wantOutcome = "allowed"
		}
		if outcome != wantOutcome || policyID != "sisflow-kb-access" || ruleSetID != "sisflow-kb-access.default" || gotPolicyVersion != policyVersion || gotRuleSetVersion != ruleSetVersion {
			t.Errorf("unexpected audit for %s: outcome=%s policy=%s@%d ruleset=%s@%d", item.name, outcome, policyID, gotPolicyVersion, ruleSetID, gotRuleSetVersion)
		}
	}
}
