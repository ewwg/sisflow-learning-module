package policy

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// TestPostgresConversationEndDeniedE2E provisions an isolated conversation,
// its source message and policy context, runs the real PostgreSQL-backed
// Policy Engine, verifies the decision/audit, and removes all test rows.
//
// Required environment:
//
//	SISFLOW_TEST_DATABASE_URL
//
// The test never mutates the shared local-user/trainer policy context and
// never uses an existing resident conversation.
func TestPostgresConversationEndDeniedE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL or DATABASE_URL to run the PostgreSQL Policy Engine E2E test")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(4)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	suffix, err := policyTestUUID()
	if err != nil {
		t.Fatalf("generate isolated test identity: %v", err)
	}
	conversationID := suffix
	userID := "policy-e2e-" + strings.ReplaceAll(suffix, "-", "")
	const role = "trainer"

	var messageID, auditID int64
	conversationCreated := false
	contextCreated := false
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()

		if auditID > 0 {
			if _, err := db.ExecContext(cleanupCtx,
				`DELETE FROM public.policy_decisions WHERE id=$1`, auditID); err != nil {
				t.Errorf("cleanup policy decision %d: %v", auditID, err)
			}
		}
		if contextCreated {
			if _, err := db.ExecContext(cleanupCtx, `
				DELETE FROM public.conversation_policy_context
				WHERE conversation_id=$1::uuid AND source='policy-engine-e2e'`, conversationID); err != nil {
				t.Errorf("cleanup isolated conversation policy context: %v", err)
			}
		}
		if messageID > 0 {
			if _, err := db.ExecContext(cleanupCtx,
				`DELETE FROM public.ai_conversation_messages WHERE id=$1`, messageID); err != nil {
				t.Errorf("cleanup test message %d: %v", messageID, err)
			}
		}
		if conversationCreated {
			if _, err := db.ExecContext(cleanupCtx,
				`DELETE FROM public.ai_conversations WHERE id=$1::uuid`, conversationID); err != nil {
				t.Errorf("cleanup test conversation %s: %v", conversationID, err)
			}
		}
	})

	// The user identity is unique per run, so this fixture cannot overwrite
	// or be read by any real local-user conversation.
	_, err = db.ExecContext(ctx, `
		INSERT INTO public.ai_conversations
			(id, user_id, active_role, title, state, summary, status, lifecycle_status)
		VALUES
			($1::uuid, $2, $3, 'Policy Engine isolated E2E', '{}'::jsonb, '', 'active', 'active')`,
		conversationID, userID, role)
	if err != nil {
		t.Fatalf("create isolated test conversation: %v", err)
	}
	conversationCreated = true

	err = db.QueryRowContext(ctx, `
		INSERT INTO public.ai_conversation_messages
			(conversation_id, role, content, metadata)
		VALUES ($1::uuid, 'user', 'E2E: request to end conversation', '{"test_case":"resident-exit-denied"}'::jsonb)
		RETURNING id`, conversationID).Scan(&messageID)
	if err != nil {
		t.Fatalf("create source test message: %v", err)
	}

	facts, err := json.Marshal(map[string]any{
		"resident.exit_allowed":          false,
		"representative.can_end_contact": true,
		"access.exit_allowed":            true,
		"procedures.blocking_contact":    false,
	})
	if err != nil {
		t.Fatalf("marshal test policy facts: %v", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO public.conversation_policy_context
			(conversation_id, user_id, representative_role, facts, fact_sources, source, source_ref, updated_by)
		VALUES ($1::uuid, $2, $3, $4::jsonb, '{}'::jsonb, 'policy-engine-e2e',
		        'case://resident-conversation-end/denied-e2e', 'automated-test')`,
		conversationID, userID, role, string(facts))
	if err != nil {
		t.Fatalf("insert isolated policy context: %v", err)
	}
	contextCreated = true

	engine := &Engine{DB: db}
	decision, err := engine.CheckConversationEnd(ctx, conversationID, messageID)
	if err != nil {
		t.Fatalf("CheckConversationEnd: %v", err)
	}
	auditID = decision.AuditID

	if decision.Decision != "not_allowed" {
		t.Fatalf("decision=%q, want not_allowed; rationale=%q missing=%v",
			decision.Decision, decision.Rationale, decision.MissingContext)
	}
	if len(decision.MatchedRuleIDs) != 1 ||
		decision.MatchedRuleIDs[0] != "end-denied-resident-mode" {
		t.Fatalf("matched rules=%v, want [end-denied-resident-mode]", decision.MatchedRuleIDs)
	}
	if decision.Context.ConversationID != conversationID ||
		decision.Context.ResidentID != userID ||
		decision.Context.RepresentativeRole != role {
		t.Fatalf("decision context is not bound to isolated test conversation: %+v", decision.Context)
	}
	if decision.AuditID <= 0 {
		t.Fatalf("Policy Engine did not persist decision audit: %+v", decision)
	}

	var (
		gotDecision, gotPolicyID, gotRuleSetID, gotDecisionType string
		gotPolicyVersion, gotRuleSetVersion                     int
		gotResourceID, gotSourceMessageID                       string
		matchedRaw                                              []byte
	)
	err = db.QueryRowContext(ctx, `
		SELECT decision, policy_id, policy_version, rule_set_id,
		       rule_set_version, decision_type_id, resource_id,
		       source_message_id::text, matched_rule_ids
		FROM public.policy_decisions WHERE id=$1`, decision.AuditID).Scan(
		&gotDecision, &gotPolicyID, &gotPolicyVersion, &gotRuleSetID,
		&gotRuleSetVersion, &gotDecisionType, &gotResourceID,
		&gotSourceMessageID, &matchedRaw,
	)
	if err != nil {
		t.Fatalf("read persisted policy decision %d: %v", decision.AuditID, err)
	}
	var persistedRules []string
	if err := json.Unmarshal(matchedRaw, &persistedRules); err != nil {
		t.Fatalf("decode persisted matched rules: %v", err)
	}
	if gotDecision != "not_allowed" ||
		gotPolicyID != ConversationEndPolicyID ||
		gotPolicyVersion < 1 ||
		gotRuleSetID != ConversationEndPolicyID+".default" ||
		gotRuleSetVersion != gotPolicyVersion ||
		gotDecisionType != "conversation.end" ||
		gotResourceID != conversationID ||
		gotSourceMessageID != fmt.Sprint(messageID) ||
		len(persistedRules) != 1 || persistedRules[0] != "end-denied-resident-mode" {
		t.Fatalf("persisted audit does not match expected E2E decision: decision=%s policy=%s@%d ruleset=%s@%d type=%s resource=%s message=%s rules=%v",
			gotDecision, gotPolicyID, gotPolicyVersion, gotRuleSetID,
			gotRuleSetVersion, gotDecisionType, gotResourceID, gotSourceMessageID, persistedRules)
	}

	t.Logf("Policy Engine PostgreSQL E2E PASS: conversation=%s message_id=%d decision=%s matched=%v audit_id=%d",
		conversationID, messageID, decision.Decision, decision.MatchedRuleIDs, decision.AuditID)
}

func policyTestUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	raw := hex.EncodeToString(b[:])
	return raw[:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:], nil
}

// TestPostgresConversationPolicyContextIsolation proves that two contacts for
// the same resident and representative cannot observe one another's facts.
func TestPostgresConversationPolicyContextIsolation(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL or DATABASE_URL to run the PostgreSQL context isolation test")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close PostgreSQL: %v", err)
		}
	})
	db.SetMaxOpenConns(4)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	firstID, err := policyTestUUID()
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := policyTestUUID()
	if err != nil {
		t.Fatal(err)
	}
	userID := "policy-isolation-" + strings.ReplaceAll(firstID, "-", "")
	const role = "trainer"
	created := []string{}
	t.Cleanup(func() {
		for _, id := range created {
			if _, err := db.ExecContext(context.Background(), `DELETE FROM public.ai_conversations WHERE id=$1::uuid`, id); err != nil {
				t.Errorf("cleanup isolation conversation %s: %v", id, err)
			}
		}
	})
	for _, id := range []string{firstID, secondID} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO public.ai_conversations
				(id,user_id,active_role,title,state,summary,status,lifecycle_status)
			VALUES ($1::uuid,$2,$3,'Policy context isolation','{}'::jsonb,'','active','active')`, id, userID, role)
		if err != nil {
			t.Fatalf("create conversation %s: %v", id, err)
		}
		created = append(created, id)
	}
	for _, item := range []struct {
		id      string
		allowed bool
	}{{firstID, true}, {secondID, false}} {
		facts, err := json.Marshal(map[string]any{"resident.exit_allowed": item.allowed})
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.ExecContext(ctx, `
			INSERT INTO public.conversation_policy_context
				(conversation_id,user_id,representative_role,facts,fact_sources,source,source_ref,updated_by)
			VALUES ($1::uuid,$2,$3,$4::jsonb,'{}'::jsonb,'isolation-test',$1,'test')`,
			item.id, userID, role, string(facts))
		if err != nil {
			t.Fatalf("insert context for %s: %v", item.id, err)
		}
	}
	engine := &Engine{DB: db}
	first, err := engine.LoadContext(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := engine.LoadContext(ctx, secondID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Facts["resident.exit_allowed"] != true {
		t.Fatalf("first conversation received wrong facts: %#v", first.Facts)
	}
	if second.Facts["resident.exit_allowed"] != false {
		t.Fatalf("second conversation received wrong facts: %#v", second.Facts)
	}
	if first.ConversationID == second.ConversationID {
		t.Fatal("conversation identities unexpectedly equal")
	}
}
