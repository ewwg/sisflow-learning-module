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

// TestPostgresUserDialogueAllowedEndToEnd exercises the real GovernanceRuntime
// tool path for a resident end request that the published Policy Engine allows.
// It verifies the final assistant response is persisted before the conversation
// lifecycle is finalized. All fixture identities are unique per run.
//
// Required environment: SISFLOW_TEST_DATABASE_URL (or DATABASE_URL).
func TestPostgresUserDialogueAllowedEndToEnd(t *testing.T) {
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
	userID := "dialogue-end-allowed-e2e-" + strings.ReplaceAll(conversationID, "-", "")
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
		VALUES ($1::uuid,$2,$3,'Allowed end-request E2E','{}'::jsonb,'','active','active')`,
		conversationID, userID, representativeRole)
	if err != nil {
		t.Fatalf("create isolated conversation: %v", err)
	}
	conversationCreated = true

	store := &ConversationStore{DB: db}
	userMessage, err := store.Append(ctx, conversationID, "user",
		"Я хочу закончить беседу.", map[string]any{"test_case": "resident-exit-allowed"})
	if err != nil {
		t.Fatalf("persist resident end request: %v", err)
	}

	facts, err := json.Marshal(map[string]any{
		"resident.exit_allowed":          true,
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
		VALUES ($1::uuid,$2,$3,$4::jsonb,'policy-e2e','case://user-dialogue/allowed','automated-test')`,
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
	if !ok || checkResult["decision"] != "allowed" || checkResult["allowed"] != true {
		t.Fatalf("Policy Engine did not allow end request: %#v", checked)
	}
	matched, _ := checkResult["matched_rule_ids"].([]string)
	if len(matched) != 1 || matched[0] != "end-allowed" {
		t.Fatalf("unexpected matched allow rule: %#v", checkResult["matched_rule_ids"])
	}
	checkAuditID, _ := checkResult["audit_id"].(int64)
	if checkAuditID <= 0 {
		t.Fatalf("check did not persist an audit decision: %#v", checkResult)
	}

	ended, err := runtime.Execute(turnCtx, Role("trainer"),
		`{"operation":"end_user_dialogue","outcome":"completed","reason":"Запрос резидента разрешён политикой; завершаю беседу."}`)
	if err != nil {
		t.Fatalf("end_user_dialogue completed: %v", err)
	}
	endResult, ok := ended.(map[string]any)
	if !ok || endResult["ok"] != true || endResult["end_decision_recorded"] != true ||
		endResult["outcome"] != "completed" {
		t.Fatalf("allowed end decision was not persisted: %#v", ended)
	}

	// Match the HTTP handler lifecycle: persist the final assistant response,
	// then finalize the pending end decision and verify the terminal status.
	const trainerReply = "Евгения, ваш запрос принят. Мы завершаем беседу. Спасибо за разговор."
	reply, err := store.Append(ctx, conversationID, "assistant", trainerReply,
		map[string]any{"event_type": "assistant_message", "test_case": "resident-exit-allowed-final"})
	if err != nil {
		t.Fatalf("persist final Trainer response: %v", err)
	}
	if reply.Content != trainerReply {
		t.Fatalf("persisted final Trainer response differs: %q", reply.Content)
	}

	finalized, err := store.FinalizePendingUserDialogueEnd(ctx, conversationID)
	if err != nil {
		t.Fatalf("finalize pending user dialogue end: %v", err)
	}
	if finalized != "completed" {
		t.Fatalf("finalized lifecycle=%q, want completed", finalized)
	}

	var lifecycle string
	var stateRaw []byte
	if err := db.QueryRowContext(ctx,
		`SELECT lifecycle_status,state FROM public.ai_conversations WHERE id=$1::uuid`,
		conversationID).Scan(&lifecycle, &stateRaw); err != nil {
		t.Fatalf("read conversation lifecycle and state: %v", err)
	}
	if lifecycle != "completed" {
		t.Fatalf("conversation lifecycle=%q, want completed", lifecycle)
	}
	var state map[string]any
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		t.Fatalf("decode finalized conversation state: %v", err)
	}
	lifecycleState, _ := state["user_dialogue_lifecycle"].(map[string]any)
	decision, _ := lifecycleState["end_decision"].(map[string]any)
	if decision["outcome"] != "completed" || decision["finalized"] != true {
		t.Fatalf("conversation end decision is not finalized: %#v", decision)
	}
	if _, ok := decision["closed_at"].(string); !ok {
		t.Fatalf("finalized decision has no closed_at timestamp: %#v", decision)
	}

	var requestEvents, decisionEvents, completedEvents, assistantReplies, auditRows int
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
		  AND metadata->>'outcome'='completed'
		  AND metadata->>'allowed'='true'
		  AND metadata->>'source_message_id'=$2`,
		conversationID, fmt.Sprint(userMessage.ID)).Scan(&decisionEvents); err != nil {
		t.Fatalf("verify allowed decision event: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.ai_conversation_messages
		WHERE conversation_id=$1::uuid
		  AND metadata->>'event_type'='interaction_completed'
		  AND metadata->>'outcome'='completed'
		  AND metadata->>'source_message_id'=$2`,
		conversationID, fmt.Sprint(userMessage.ID)).Scan(&completedEvents); err != nil {
		t.Fatalf("verify terminal completion event: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.ai_conversation_messages
		WHERE conversation_id=$1::uuid AND role='assistant'
		  AND metadata->>'test_case'='resident-exit-allowed-final'
		  AND content=$2`,
		conversationID, trainerReply).Scan(&assistantReplies); err != nil {
		t.Fatalf("verify final Trainer response: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.policy_decisions
		WHERE resource_type='conversation' AND resource_id=$1
		  AND source_message_id=$2 AND decision='allowed'`,
		conversationID, userMessage.ID).Scan(&auditRows); err != nil {
		t.Fatalf("verify policy audit rows: %v", err)
	}
	if requestEvents != 1 || decisionEvents != 1 || completedEvents != 1 || assistantReplies != 1 || auditRows != 2 {
		t.Fatalf("incomplete allowed end-request chain: request_events=%d decision_events=%d completed_events=%d assistant_replies=%d policy_audits=%d",
			requestEvents, decisionEvents, completedEvents, assistantReplies, auditRows)
	}

	t.Logf("User dialogue allowed-end PostgreSQL E2E PASS: conversation=%s user_message=%d decision=allowed rule=end-allowed policy_audits=%d lifecycle=%s trainer_reply=%d completed_events=%d",
		conversationID, userMessage.ID, auditRows, lifecycle, reply.ID, completedEvents)
}
