package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/governance"
)

type scriptedToolProvider struct {
	responses []Message
	toolCalls [][]ToolDefinition
	messages  [][]Message
}

func (p *scriptedToolProvider) Chat(context.Context, Config, []Message) (string, error) {
	return "legacy chat should not be used by the context-tool flow", nil
}

func (p *scriptedToolProvider) ChatWithTools(_ context.Context, _ Config, messages []Message, tools []ToolDefinition) (ToolProviderResponse, error) {
	p.messages = append(p.messages, append([]Message(nil), messages...))
	p.toolCalls = append(p.toolCalls, append([]ToolDefinition(nil), tools...))
	if len(p.responses) == 0 {
		return ToolProviderResponse{}, errors.New("no scripted tool response")
	}
	response := p.responses[0]
	p.responses = p.responses[1:]
	return ToolProviderResponse{Message: response, FinishReason: "tool_calls"}, nil
}

type scriptedTextProvider struct {
	responses []string
	messages  [][]Message
}

func (p *scriptedTextProvider) Chat(_ context.Context, _ Config, messages []Message) (string, error) {
	p.messages = append(p.messages, append([]Message(nil), messages...))
	if len(p.responses) == 0 {
		return "", errors.New("no scripted text response")
	}
	response := p.responses[0]
	p.responses = p.responses[1:]
	return response, nil
}

type recordingDataReader struct {
	userIDs  []string
	requests []DataReadRequest
	result   DataReadResult
	err      error
}

func (r *recordingDataReader) Read(_ context.Context, userID string, request DataReadRequest) (DataReadResult, error) {
	r.userIDs = append(r.userIDs, userID)
	r.requests = append(r.requests, request)
	if r.err != nil {
		return DataReadResult{}, r.err
	}
	result := r.result
	if result.SourceID == "" {
		result.SourceID = request.SourceID
	}
	return result, nil
}

func toolCallMessage(id, query, source string) Message {
	arguments, _ := json.Marshal(searchUserContextArgs{Query: query, Sources: []string{source}, Limit: 5})
	return Message{
		Role: "assistant",
		ToolCalls: []ToolCall{{
			ID: id, Type: "function",
			Function: ToolCallFunction{Name: "search_user_context", Arguments: string(arguments)},
		}},
	}
}

func testService(provider Provider) *Service {
	return NewService(Config{
		Enabled: true, Provider: "openrouter", APIKey: "test-key",
		Models: []string{"test-model"}, Model: "test-model",
		MaxOutputTokens: 1024, Timeout: 5 * time.Second,
	}, provider)
}

func TestOrchestratorReturnsUnresolvedGovernanceToolFailures(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider := &scriptedToolProvider{responses: []Message{
		{Role: "assistant", ToolCalls: []ToolCall{{
			ID: "call-governance-1", Type: "function",
			Function: ToolCallFunction{Name: "governance_execute", Arguments: `{"operation":"send_request","recipient_id":"owner","title":"Request","body":"Need help"}`},
		}}},
		{Role: "assistant", Content: `{"content":"Request sent"}`},
	}}
	service := testService(provider)
	orchestrator := NewOrchestrator(service, nil)
	orchestrator.Governance = &GovernanceRuntime{Store: governance.NewGraphStore(db)}
	orchestrator.GovernanceOnly = true
	mock.ExpectQuery(`(?s)SELECT permissions\s+FROM public\.ai_roles\s+WHERE role_id=\$1 AND enabled=true`).
		WithArgs("trainer").WillReturnRows(sqlmock.NewRows([]string{"permissions"}).AddRow([]byte(`[]`)))

	result, err := orchestrator.ChatWithDecisionAndEmbeddingForRole(context.Background(), "local-user", RoleTrainer, []Message{{Role: "user", Content: "Send request"}}, Decision{}, nil, "", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer == "" || len(result.GovernanceToolErrors) != 1 {
		t.Fatalf("expected answer plus one unresolved Governance tool failure, got %+v", result)
	}
	if !strings.Contains(result.GovernanceToolErrors[0], `does not allow command "governance.request.send"`) {
		t.Fatalf("unexpected captured Governance failure: %q", result.GovernanceToolErrors[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestModelCanRequestSharedContextRegardlessOfDecisionOrPhrase(t *testing.T) {
	const query = "Какие учебные затруднения мы уже обсуждали раньше?"
	evidence, _ := json.Marshal(map[string]any{
		"conversation_id": "previous-conversation",
		"active_role":     "trainer",
		"message_role":    "user",
		"content":         "Я постоянно путаю A-line и прямой силуэт юбки.",
	})

	for _, role := range []Role{RoleCurator, RoleTrainer, RolePsychologist, RoleOwner} {
		t.Run(string(role), func(t *testing.T) {
			provider := &scriptedToolProvider{responses: []Message{
				toolCallMessage("call-context-1", query, "conversation_history"),
				{Role: "assistant", Content: "Ранее вы говорили, что путаете A-line и прямой силуэт юбки."},
			}}
			service := testService(provider)
			reader := &recordingDataReader{result: DataReadResult{Records: []ContextEvidence{{
				SourceID: "conversation_history", RecordID: "51", ObservedAt: ptrTime(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)),
				Value: evidence, ConfidenceKind: DataConfidenceRecorded,
			}}}}
			orchestrator := NewOrchestrator(service, reader)
			vector := make([]float64, 1536)
			vector[0] = 1
			result, err := orchestrator.ChatWithDecisionAndEmbeddingForRole(
				context.Background(), "local-user", role,
				[]Message{{Role: "user", Content: query}},
				Decision{Intent: "dialogue", ContextNeeded: false}, vector,
				"openai/text-embedding-3-small", "current-conversation", 100,
			)
			if err != nil {
				t.Fatal(err)
			}
			if result.Answer == "" || result.ToolCalls != 1 || result.RecordsRead != 1 {
				t.Fatalf("expected model-directed retrieval despite ContextNeeded=false, got %+v", result)
			}
			if !reflect.DeepEqual(reader.userIDs, []string{"local-user"}) {
				t.Fatalf("user identity must be server supplied, got %v", reader.userIDs)
			}
			if len(reader.requests) != 1 || reader.requests[0].SourceID != "conversation_history" {
				t.Fatalf("unexpected data reads: %+v", reader.requests)
			}
			if reader.requests[0].CurrentConversationID != "current-conversation" || reader.requests[0].CurrentHistoryFloorID != 100 {
				t.Fatalf("conversation exclusion/floor not propagated: %+v", reader.requests[0])
			}
			if len(provider.messages) != 2 {
				t.Fatalf("expected tool request then final answer, got %d calls", len(provider.messages))
			}
			toolResultFound := false
			for _, message := range provider.messages[1] {
				if message.Role == "tool" && message.ToolCallID == "call-context-1" && strings.Contains(message.Content, `"record_id":"51"`) {
					toolResultFound = true
				}
			}
			if !toolResultFound {
				t.Fatal("retrieved evidence was not returned to the model as a tool result")
			}
		})
	}
}

func TestAllRolesReceiveTheSameContextToolContract(t *testing.T) {
	var contract []byte
	for _, role := range []Role{RoleCurator, RoleTrainer, RolePsychologist, RoleOwner} {
		provider := &scriptedToolProvider{responses: []Message{{Role: "assistant", Content: "Готово."}}}
		service := testService(provider)
		_, err := NewOrchestrator(service, &recordingDataReader{}).ChatWithDecisionAndEmbeddingForRole(
			context.Background(), "local-user", role, []Message{{Role: "user", Content: "Привет"}}, Decision{}, nil, "", "", 0,
		)
		if err != nil {
			t.Fatalf("role %s: %v", role, err)
		}
		if len(provider.toolCalls) != 1 || len(provider.toolCalls[0]) != 1 {
			t.Fatalf("role %s did not receive exactly one shared tool", role)
		}
		encoded, err := json.Marshal(provider.toolCalls[0][0])
		if err != nil {
			t.Fatal(err)
		}
		if contract == nil {
			contract = encoded
		} else if !reflect.DeepEqual(contract, encoded) {
			t.Fatalf("role %s received a different context tool contract", role)
		}
	}
}

func TestEveryRoleReceivesTheSameSharedContextInstruction(t *testing.T) {
	for _, role := range []Role{RoleCurator, RoleTrainer, RolePsychologist, RoleOwner} {
		provider := &scriptedToolProvider{responses: []Message{{Role: "assistant", Content: "Готово."}}}
		_, err := NewOrchestrator(testService(provider), &recordingDataReader{}).ChatWithDecisionAndEmbeddingForRole(
			context.Background(), "local-user", role,
			[]Message{{Role: "system", Content: "Ролевая инструкция."}, {Role: "user", Content: "Обычный запрос."}},
			Decision{}, nil, "", "", 0,
		)
		if err != nil {
			t.Fatalf("role %s: %v", role, err)
		}
		if len(provider.messages) != 1 {
			t.Fatalf("role %s: expected one model request, got %d", role, len(provider.messages))
		}
		got := provider.messages[0]
		if len(got) < 3 || got[0].Role != "system" || got[0].Content != "Ролевая инструкция." || got[1].Role != "system" || !strings.Contains(got[1].Content, "search_user_context") {
			t.Fatalf("role %s did not receive the common context contract after its own role prompt: %+v", role, got)
		}
	}
}

func TestSearchUserContextRejectsModelSuppliedIdentityAndUnknownSources(t *testing.T) {
	if _, err := parseSearchUserContextArgs(`{"query":"найти прошлый разговор","sources":["conversation_history"],"user_id":"someone-else"}`); err == nil {
		t.Fatal("model must not be allowed to supply a user identity")
	}
	if _, err := parseSearchUserContextArgs(`{"query":"найти прошлый разговор","sources":["not-a-source"]}`); err != nil {
		t.Fatalf("shape validation should pass before source allowlist check: %v", err)
	}
	if _, err := parseSearchUserContextArgs(`{"query":"valid query","sources":["conversation_history"]} {}`); err == nil {
		t.Fatal("trailing JSON values must be rejected")
	}
}

func TestSharedContextUsesStructuredFallbackWhenNativeToolsAreUnavailable(t *testing.T) {
	const query = "Что я раньше обещала сделать по домашнему заданию?"
	provider := &scriptedTextProvider{responses: []string{
		`{"action":"tool_call","tool":"search_user_context","arguments":{"query":"предыдущее обещание пользователя и домашнее задание","sources":["conversation_history"]}}`,
		`{"action":"final","response":"Ранее вы обещали разобрать три примера и потренироваться."}`,
	}}
	reader := &recordingDataReader{result: DataReadResult{Records: []ContextEvidence{{
		SourceID: "conversation_history", RecordID: "55", Value: json.RawMessage(`{"content":"Обещаю разобрать три примера"}`), ConfidenceKind: DataConfidenceRecorded,
	}}}}
	result, err := NewOrchestrator(testService(provider), reader).ChatWithDecisionAndEmbeddingForRole(
		context.Background(), "local-user", RoleTrainer,
		[]Message{{Role: "system", Content: "Ты Тренер."}, {Role: "user", Content: query}},
		Decision{ContextNeeded: false}, nil, "", "current-conversation", 100,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer != "Ранее вы обещали разобрать три примера и потренироваться." || result.ToolCalls != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(reader.requests) != 1 || reader.requests[0].SourceID != "conversation_history" {
		t.Fatalf("expected context read from conversation_history, got %+v", reader.requests)
	}
	if len(provider.messages) != 2 {
		t.Fatalf("expected two structured protocol turns, got %d", len(provider.messages))
	}
	if !strings.Contains(provider.messages[0][0].Content, `"name":"search_user_context"`) {
		t.Fatal("fallback protocol did not include the shared tool contract")
	}
	foundEvidence := false
	for _, message := range provider.messages[1] {
		if message.Role == "system" && strings.Contains(message.Content, `"record_id":"55"`) {
			foundEvidence = true
		}
	}
	if !foundEvidence {
		t.Fatal("structured fallback did not feed tool results back to the model")
	}
}

func TestNativeToolCallingUnsupportedFallsBackWithoutPhraseTriggers(t *testing.T) {
	provider := &unsupportedNativeToolProvider{scriptedTextProvider: &scriptedTextProvider{responses: []string{
		`{"action":"final","response":"Обычный ответ."}`,
	}}}
	result, err := NewOrchestrator(testService(provider), &recordingDataReader{}).ChatWithDecisionAndEmbeddingForRole(
		context.Background(), "local-user", RoleCurator, []Message{{Role: "user", Content: "Привет"}},
		Decision{Intent: "dialogue", ContextNeeded: false}, nil, "", "", 0,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer != "Обычный ответ." || result.ToolCalls != 0 {
		t.Fatalf("unexpected fallback response: %+v", result)
	}
}

type unsupportedNativeToolProvider struct {
	*scriptedTextProvider
}

func (p *unsupportedNativeToolProvider) ChatWithTools(context.Context, Config, []Message, []ToolDefinition) (ToolProviderResponse, error) {
	return ToolProviderResponse{}, ErrNativeToolCallingUnsupported
}

func TestOpenAICompatibleProviderSendsNativeToolsAndParsesToolCalls(t *testing.T) {
	var request toolChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("missing API authorization header")
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"call-1","type":"function","function":{"name":"search_user_context","arguments":"{\"query\":\"прошлая беседа\",\"sources\":[\"conversation_history\"]}"}}],"reasoning_details":[{"type":"reasoning.text","text":"Need context"}]}}]}`))
	}))
	defer server.Close()

	provider := NewOpenAICompatibleProvider(server.Client())
	tool := ToolDefinition{Type: "function", Function: ToolFunctionSchema{Name: "search_user_context", Parameters: json.RawMessage(`{"type":"object"}`)}}
	cfg := Config{Provider: "openrouter", BaseURL: server.URL + "/v1", APIKey: "test-key", Model: "test-model", MaxOutputTokens: 1024}
	got, err := provider.ChatWithTools(context.Background(), cfg, []Message{{Role: "user", Content: "Что мы обсуждали?"}}, []ToolDefinition{tool})
	if err != nil {
		t.Fatal(err)
	}
	if request.ToolChoice != "auto" || len(request.Tools) != 1 {
		t.Fatalf("native tools were not sent correctly: choice=%q tools=%d", request.ToolChoice, len(request.Tools))
	}
	if len(got.Message.ToolCalls) != 1 || got.Message.ToolCalls[0].Function.Name != "search_user_context" {
		t.Fatalf("tool call not parsed: %+v", got.Message)
	}
	if len(got.Message.ReasoningDetails) == 0 {
		t.Fatal("reasoning_details were not preserved for the following tool turn")
	}
}

func ptrTime(value time.Time) *time.Time { return &value }

func TestSharedContextToolCatalogOnlyListsConfiguredSources(t *testing.T) {
	provider := &scriptedToolProvider{responses: []Message{{Role: "assistant", Content: "Готово."}}}
	orchestrator := NewOrchestrator(testService(provider), &recordingDataReader{})
	tool := orchestrator.searchUserContextTool()
	var schema struct {
		Properties map[string]struct {
			Items struct {
				Enum []string `json:"enum"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.Function.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	var hasConversationHistory, hasAIMemory bool
	for _, source := range schema.Properties["sources"].Items.Enum {
		switch source {
		case "conversation_history":
			hasConversationHistory = true
		case "ai_memory":
			hasAIMemory = true
		}
	}
	if !hasConversationHistory {
		t.Fatal("conversation_history must be available through the shared context tool")
	}
	if hasAIMemory {
		t.Fatal("ai_memory must not be advertised when MemoryStore is not configured")
	}
}

func TestNativeToolCallingUnsupportedDetection(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    bool
	}{
		{message: "This model does not support tool calling", want: true},
		{message: "No endpoints found that support tool_choice", want: true},
		{message: "invalid API key", want: false},
		{message: "rate limit exceeded", want: false},
	} {
		t.Run(tc.message, func(t *testing.T) {
			if got := isNativeToolCallingUnsupported(tc.message); got != tc.want {
				t.Fatalf("isNativeToolCallingUnsupported(%q)=%t, want %t", tc.message, got, tc.want)
			}
		})
	}
}
