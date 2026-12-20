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

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/policy"
)

type dialogueEndScriptProvider struct {
	toolResponses []Message
	toolRequests  [][]Message
	finalMessages []Message
	finalAnswer   string
}

func (p *dialogueEndScriptProvider) Chat(_ context.Context, _ Config, messages []Message) (string, error) {
	p.finalMessages = append([]Message(nil), messages...)
	return p.finalAnswer, nil
}

func (p *dialogueEndScriptProvider) ChatWithTools(_ context.Context, _ Config, messages []Message, tools []ToolDefinition) (ToolProviderResponse, error) {
	p.toolRequests = append(p.toolRequests, append([]Message(nil), messages...))
	if len(tools) != 1 || tools[0].Function.Name != "governance_execute" {
		return ToolProviderResponse{}, fmt.Errorf("expected only governance_execute tool, got %d tools", len(tools))
	}
	if len(p.toolResponses) == 0 {
		return ToolProviderResponse{}, fmt.Errorf("no scripted Governance tool response remains")
	}
	response := p.toolResponses[0]
	p.toolResponses = p.toolResponses[1:]
	return ToolProviderResponse{Message: response, FinishReason: "tool_calls"}, nil
}

func TestPostgresUserDialogueEndOrchestratorEndToEnd(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL or DATABASE_URL to run PostgreSQL dialogue orchestration E2E")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	// The E2E below verifies the resident Policy Engine decision. Keep the
	// separate administrator permission enabled so that this test reaches
	// the Policy Engine branch instead of failing at the administrative gate.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO public.conversation_operation_permissions
			(operation_id, label, decision, description, updated_by)
		VALUES
			('conversation.end.complete', 'Завершить контакт', 'allowed',
			 'E2E fixture: administrator gate enabled; Policy Engine tested separately.',
			 'e2e-test')
		ON CONFLICT (operation_id) DO UPDATE
		SET decision = 'allowed', updated_by = 'e2e-test', updated_at = now()
	`); err != nil {
		t.Fatalf("prepare conversation.end.complete permission for E2E: %v", err)
	}

	for _, tc := range []struct {
		name              string
		residentExit      bool
		wantDecision      string
		wantLifecycle     string
		wantTerminalEvent int
	}{
		{name: "allowed", residentExit: true, wantDecision: "allowed", wantLifecycle: "completed", wantTerminalEvent: 1},
		{name: "denied", residentExit: false, wantDecision: "not_allowed", wantLifecycle: "active", wantTerminalEvent: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			userID := "dialogue-orchestrator-e2e-" + uuid.NewString()
			store := &ConversationStore{DB: db}
			conversation, createErr := store.Create(ctx, userID, "trainer")
			if createErr != nil {
				t.Fatalf("create isolated conversation: %v", createErr)
			}
			t.Cleanup(func() {
				_, _ = db.ExecContext(context.Background(), `DELETE FROM public.policy_decisions WHERE resource_type='conversation' AND resource_id=$1`, conversation.ID)
				_, _ = db.ExecContext(context.Background(), `DELETE FROM public.conversation_policy_context WHERE conversation_id=$1::uuid`, conversation.ID)
				_, _ = db.ExecContext(context.Background(), `DELETE FROM public.ai_conversations WHERE id=$1::uuid`, conversation.ID)
			})

			userMessage, appendErr := store.Append(ctx, conversation.ID, "user", "Я хочу завершить нашу беседу.", map[string]any{"role": "trainer", "e2e": true})
			if appendErr != nil {
				t.Fatalf("persist resident request: %v", appendErr)
			}

			facts := map[string]any{

				"resident.exit_allowed":          tc.residentExit,
				"representative.can_end_contact": true,
				"access.exit_allowed":            true,
				"procedures.blocking_contact":    false,
			}

			factsJSON, _ := json.Marshal(facts)
			if _, err := db.ExecContext(ctx, `INSERT INTO public.conversation_policy_context(conversation_id,user_id,representative_role,facts,source,source_ref,updated_by,updated_at) VALUES($1::uuid,$2,'trainer',$3::jsonb,'e2e-test',$4,'test',now())`, conversation.ID, userID, string(factsJSON), conversation.ID); err != nil {
				t.Fatalf("insert isolated authoritative policy facts: %v", err)
			}

			endOutcome := "completed"
			finalAnswer := "Беседа завершена. Спасибо за разговор."
			if tc.wantDecision == "not_allowed" {
				endOutcome = "not_allowed"
				finalAnswer = "Сейчас завершить контакт нельзя. Объясню причину и дальнейший порядок."
			}
			provider := &dialogueEndScriptProvider{
				finalAnswer: finalAnswer,
				toolResponses: []Message{
					{Role: "assistant", ToolCalls: []ToolCall{{ID: "record-end-request", Type: "function", Function: ToolCallFunction{Name: "governance_execute", Arguments: `{"operation":"record_user_dialogue_end_request","reason":"Резидент явно попросил завершить беседу."}`}}}},
					{Role: "assistant", ToolCalls: []ToolCall{{ID: "check-end-request", Type: "function", Function: ToolCallFunction{Name: "governance_execute", Arguments: `{"operation":"check_user_dialogue_end"}`}}}},
					{Role: "assistant", ToolCalls: []ToolCall{{ID: "commit-end-decision", Type: "function", Function: ToolCallFunction{Name: "governance_execute", Arguments: fmt.Sprintf(`{"operation":"end_user_dialogue","outcome":%q,"reason":"Решение принято по результату Policy Engine."}`, endOutcome)}}}},
				},
			}

			runtime := &GovernanceRuntime{
				 DB:            db,
				Store:         governance.NewGraphStore(db),
				Conversations: store,
				PolicyEngine:  &policy.Engine{DB: db, ContextBuilder: policy.NewContextBuilder()},
			}
			orchestrator := NewOrchestrator(testService(provider), nil)
			orchestrator.Governance = runtime
			orchestrator.GovernanceOnly = true

			executionCtx := WithGovernanceExecutionConversation(ctx, conversation.ID)
			executionCtx = WithGovernanceExecutionMessage(executionCtx, userMessage.ID)
			result, runErr := orchestrator.ChatWithDecisionAndEmbeddingForRole(
				executionCtx, userID, RoleTrainer,
				[]Message{{Role: "system", Content: "Ты Тренер. Соблюдай политику завершения контакта."}, {Role: "user", Content: userMessage.Content}},
				Decision{}, nil, "", conversation.ID, 0,
			)
			if runErr != nil {
				t.Fatalf("run model-directed Governance tool orchestration: %v", runErr)
			}
			if result.Answer != finalAnswer || result.ToolCalls != 3 || len(result.GovernanceToolErrors) != 0 {
				t.Fatalf("unexpected orchestration result: answer=%q tool_calls=%d governance_errors=%v", result.Answer, result.ToolCalls, result.GovernanceToolErrors)
			}
			if len(provider.toolRequests) != 3 {
				t.Fatalf("expected three model tool turns, got %d", len(provider.toolRequests))
			}
			if !messagesContainToolResult(provider.toolRequests[1], "record-end-request", `"request_recorded":true`) {
				t.Fatal("model did not receive the persisted end-request result before policy check")
			}
			if !messagesContainToolResult(provider.toolRequests[2], "check-end-request", `"decision":"`+tc.wantDecision+`"`) {
				t.Fatalf("model did not receive Policy Engine decision %q before committing the end decision; third request messages: %#v", tc.wantDecision, provider.toolRequests[2])
			}
			if !messagesContainToolResult(provider.finalMessages, "commit-end-decision", `"end_decision_recorded":true`) {
				t.Fatal("final model turn did not receive the committed end-decision result")
			}

			assistantMessage, saveErr := store.Append(ctx, conversation.ID, "assistant", result.Answer, map[string]any{"model": result.Model, "tool_calls": result.ToolCalls, "e2e": true})
			if saveErr != nil {
				t.Fatalf("persist Trainer final response: %v", saveErr)
			}
			lifecycle, finalizeErr := store.FinalizePendingUserDialogueEnd(ctx, conversation.ID)
			if finalizeErr != nil {
				t.Fatalf("finalize conversation after final response: %v", finalizeErr)
			}
			if lifecycle != tc.wantLifecycle {
				t.Fatalf("lifecycle=%q, want %q", lifecycle, tc.wantLifecycle)
			}

			var auditRows, expectedAudits, requestEvents, decisionEvents, terminalEvents, assistantRows int
			if err := db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE decision=$2) FROM public.policy_decisions WHERE resource_type='conversation' AND resource_id=$1`, conversation.ID, tc.wantDecision).Scan(&auditRows, &expectedAudits); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE metadata->>'event_type'='interaction_end_requested'), count(*) FILTER (WHERE metadata->>'event_type'='interaction_end_decided'), count(*) FILTER (WHERE metadata->>'event_type' IN ('interaction_completed','interaction_interrupted')), count(*) FILTER (WHERE role='assistant' AND id=$2) FROM public.ai_conversation_messages WHERE conversation_id=$1::uuid`, conversation.ID, assistantMessage.ID).Scan(&requestEvents, &decisionEvents, &terminalEvents, &assistantRows); err != nil {
				t.Fatal(err)
			}
			if auditRows != 2 || expectedAudits != 2 || requestEvents != 1 || decisionEvents != 1 || terminalEvents != tc.wantTerminalEvent || assistantRows != 1 {
				t.Fatalf("persisted lifecycle evidence mismatch: audits=%d expected_decision_audits=%d request_events=%d decision_events=%d terminal_events=%d assistant_rows=%d", auditRows, expectedAudits, requestEvents, decisionEvents, terminalEvents, assistantRows)
			}
			t.Logf("User dialogue %s orchestrator PostgreSQL E2E PASS: conversation=%s user_message=%d decision=%s tool_calls=%d audits=%d lifecycle=%s trainer_reply=%d terminal_events=%d", tc.name, conversation.ID, userMessage.ID, tc.wantDecision, result.ToolCalls, auditRows, lifecycle, assistantMessage.ID, terminalEvents)
		})
	}
}

func messagesContainToolResult(messages []Message, callID, fragment string) bool {
	for _, message := range messages {
		if message.Role == "tool" && message.ToolCallID == callID && strings.Contains(message.Content, fragment) {
			return true
		}
		if message.Role == "system" && strings.Contains(message.Content, fragment) {
			return true
		}
	}
	return false
}
