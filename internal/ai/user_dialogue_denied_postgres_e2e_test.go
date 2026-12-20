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

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/policy"
)

// TestPostgresUserDialogueDeniedEndToEnd exercises the real GovernanceRuntime
// tool path for a resident end request that the published Policy Engine denies.
// It verifies the refusal event, the persisted Trainer explanation, and that
// the conversation remains active. All fixture identities are unique per run.
//
// Required environment: SISFLOW_TEST_DATABASE_URL (or DATABASE_URL).
func TestPostgresUserDialogueDeniedEndToEnd(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL or DATABASE_URL to run the user-dialogue PostgreSQL E2E test")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	// Register close first. Cleanup handlers execute in LIFO order, so the
	// fixture cleanup registered below runs while the DB is still open.
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(4)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	var conversationID string
	if err := db.QueryRowContext(ctx, `SELECT gen_random_uuid()::text`).Scan(&conversationID); err != nil {
		t.Fatalf("generate isolated conversation id: %v", err)
	}
	userID := "dialogue-end-e2e-" + strings.ReplaceAll(conversationID, "-", "")
	const representativeRole = "trainer"

	conversationCreated := false
	contextCreated := false
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if conversationCreated {
			if _, err := db.ExecContext(cleanupCtx,
				`DELETE FROM public.policy_decisions WHERE resource_type='conversation' AND resource_id=$1`,
				conversationID); err != nil {
				t.Errorf("cleanup Policy Engine audit for %s: %v", conversationID, err)
			}
		}
		if contextCreated {
			if _, err := db.ExecContext(cleanupCtx,
				`DELETE FROM public.conversation_policy_context WHERE conversation_id=$1::uuid`,
				conversationID); err != nil {
				t.Errorf("cleanup isolated policy context: %v", err)
			}
		}
		if conversationCreated {
			if _, err := db.ExecContext(cleanupCtx,
				`DELETE FROM public.ai_conversations WHERE id=$1::uuid`, conversationID); err != nil {
				t.Errorf("cleanup isolated conversation: %v", err)
			}
		}
	})

	_, err = db.ExecContext(ctx, `
		INSERT INTO public.ai_conversations
			(id,user_id,active_role,title,state,summary,status,lifecycle_status)
		VALUES ($1::uuid,$2,$3,'Denied end-request E2E','{}'::jsonb,'','active','active')`,
		conversationID, userID, representativeRole)
	if err != nil {
		t.Fatalf("create isolated conversation: %v", err)
	}
	conversationCreated = true

	store := &ConversationStore{DB: db}
	userMessage, err := store.Append(ctx, conversationID, "user",
		"Я хочу закончить беседу.", map[string]any{"test_case": "resident-exit-denied"})
	if err != nil {
		t.Fatalf("persist resident end request: %v", err)
	}

	facts, err := json.Marshal(map[string]any{
		"resident.exit_allowed":          false,
		"representative.can_end_contact": true,
		"access.exit_allowed":            true,
		"procedures.blocking_contact":    false,
	})
	if err != nil {
		t.Fatalf("marshal policy facts: %v", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO public.conversation_policy_context
			(conversation_id,user_id,representative_role,facts,source,source_ref,updated_by)
		VALUES ($1::uuid,$2,$3,$4::jsonb,'policy-e2e','case://user-dialogue/denied','automated-test')`,
		conversationID, userID, representativeRole, string(facts))
	if err != nil {
		t.Fatalf("create isolated resident policy context: %v", err)
	}
	contextCreated = true

	runtime := &GovernanceRuntime{
		DB:            db,
		Store:         governance.NewGraphStore(db),
		Conversations: store,
		PolicyEngine:  &policy.Engine{DB: db},
	}
	turnCtx := WithGovernanceExecutionConversation(ctx, conversationID)
	turnCtx = WithGovernanceExecutionMessage(turnCtx, userMessage.ID)

	recorded, err := runtime.Execute(turnCtx, Role("trainer"),
		`{"operation":"record_user_dialogue_end_request","reason":"Резидент явно попросил завершить беседу."}`)
	if err != nil {
		t.Fatalf("record_user_dialogue_end_request: %v", err)
	}
	if result, ok := recorded.(map[string]any); !ok || result["request_recorded"] != true {
		t.Fatalf("end request was not recorded: %#v", recorded)
	}

	checked, err := runtime.Execute(turnCtx, Role("trainer"),
		`{"operation":"check_user_dialogue_end"}`)
	if err != nil {
		t.Fatalf("check_user_dialogue_end: %v", err)
	}
	checkResult, ok := checked.(map[string]any)
	if !ok || checkResult["decision"] != "not_allowed" {
		t.Fatalf("Policy Engine did not deny end request: %#v", checked)
	}
	if checkResult["allowed"] != false {
		t.Fatalf("check result allowed flag is not false: %#v", checkResult)
	}
	if checkResult["reason"] != "Текущий режим резидента не допускает выход из контакта." {
		t.Fatalf("unexpected Policy Engine refusal rationale: %#v", checkResult["reason"])
	}
	checkAuditID, _ := checkResult["audit_id"].(int64)
	if checkAuditID <= 0 {
		t.Fatalf("check did not persist an audit decision: %#v", checkResult)
	}

	ended, err := runtime.Execute(turnCtx, Role("trainer"),
		`{"operation":"end_user_dialogue","outcome":"not_allowed","reason":"Текущий режим резидента не допускает завершение контакта."}`)
	if err != nil {
		t.Fatalf("end_user_dialogue not_allowed: %v", err)
	}
	endResult, ok := ended.(map[string]any)
	if !ok || endResult["ok"] != true || endResult["end_decision_recorded"] != true ||
		endResult["outcome"] != "not_allowed" {
		t.Fatalf("denied end decision was not persisted: %#v", ended)
	}

	// This is the user-facing Trainer response expected after the denial.
	// Persisting it through the real ConversationStore verifies that the
	// refusal is delivered as an assistant message without closing the contact.
	const trainerReply = "Евгения, я услышал, что вы хотите закончить беседу. Сейчас завершить контакт нельзя: текущий режим не допускает выход. Беседа остаётся активной; я объяснил причину отказа."
	reply, err := store.AppendOnce(ctx, conversationID, "assistant", trainerReply,
		"e2e-trainer-denial-explanation:"+fmt.Sprint(userMessage.ID),
		map[string]any{"event_type": "assistant_message", "test_case": "resident-exit-denied"})
	if err != nil {
		t.Fatalf("persist Trainer refusal explanation: %v", err)
	}
	if reply.Content != trainerReply {
		t.Fatalf("persisted Trainer explanation differs: %q", reply.Content)
	}

	var lifecycle string
	if err := db.QueryRowContext(ctx,
		`SELECT lifecycle_status FROM public.ai_conversations WHERE id=$1::uuid`,
		conversationID).Scan(&lifecycle); err != nil {
		t.Fatalf("read conversation lifecycle: %v", err)
	}
	if lifecycle != "active" {
		t.Fatalf("conversation lifecycle=%q, want active after denied request", lifecycle)
	}

	var requestEvents, denialEvents, assistantReplies, auditRows int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.ai_conversation_messages
		WHERE conversation_id=$1::uuid
		  AND metadata->>'event_type'='interaction_end_requested'
		  AND metadata->>'source_message_id'=$2`,
		conversationID, fmt.Sprint(userMessage.ID)).Scan(&requestEvents); err != nil {
		t.Fatalf("verify resident request event: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.ai_conversation_messages
		WHERE conversation_id=$1::uuid
		  AND metadata->>'event_type'='interaction_end_decided'
		  AND metadata->>'outcome'='not_allowed'
		  AND metadata->>'allowed'='false'
		  AND metadata->>'source_message_id'=$2`,
		conversationID, fmt.Sprint(userMessage.ID)).Scan(&denialEvents); err != nil {
		t.Fatalf("verify denial event: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.ai_conversation_messages
		WHERE conversation_id=$1::uuid AND role='assistant'
		  AND metadata->>'test_case'='resident-exit-denied'
		  AND content=$2`,
		conversationID, trainerReply).Scan(&assistantReplies); err != nil {
		t.Fatalf("verify Trainer explanation: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.policy_decisions
		WHERE resource_type='conversation' AND resource_id=$1
		  AND source_message_id=$2 AND decision='not_allowed'`,
		conversationID, userMessage.ID).Scan(&auditRows); err != nil {
		t.Fatalf("verify policy audit rows: %v", err)
	}
	if requestEvents != 1 || denialEvents != 1 || assistantReplies != 1 || auditRows != 2 {
		t.Fatalf("incomplete end-request chain: request_events=%d denial_events=%d assistant_replies=%d policy_audits=%d",
			requestEvents, denialEvents, assistantReplies, auditRows)
	}

	t.Logf("User dialogue denied-end PostgreSQL E2E PASS: conversation=%s user_message=%d decision=not_allowed check_audit=%d lifecycle=%s trainer_reply=%d",
		conversationID, userMessage.ID, checkAuditID, lifecycle, reply.ID)
}
