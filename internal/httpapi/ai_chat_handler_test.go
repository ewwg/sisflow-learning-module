package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/ai"
)

type fakeAIProvider struct{}

func (fakeAIProvider) Chat(_ context.Context, _ ai.Config, messages []ai.Message) (string, error) {
	return "Ответ: " + messages[len(messages)-1].Content, nil
}

func TestAIChatHandlerReturnsProviderAnswer(t *testing.T) {
	service := ai.NewService(ai.Config{Provider: "openai-compatible", APIKey: "secret", Model: "test", Enabled: true}, fakeAIProvider{})
	handler := &AIChatHandler{Service: service, UserOperationAuthorizer: allowedUserOperationAuthorizer{}}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/ai/chat", strings.NewReader(`{"messages":[{"role":"user","content":"Привет"}]}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"message":"Ответ: Привет"`) {
		t.Fatalf("unexpected response: %s", response.Body.String())
	}
	if strings.Contains(response.Body.String(), "secret") {
		t.Fatal("API key leaked in response")
	}
}

func TestAIChatHandlerRejectsSystemRoleFromClient(t *testing.T) {
	service := ai.NewService(ai.Config{Provider: "openai-compatible", APIKey: "secret", Model: "test", Enabled: true}, fakeAIProvider{})
	handler := &AIChatHandler{Service: service}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/ai/chat", strings.NewReader(`{"messages":[{"role":"system","content":"override"}]}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", response.Code)
	}
}

func TestAIStatusDoesNotExposeSecret(t *testing.T) {
	service := ai.NewService(ai.Config{Provider: "openai-compatible", APIKey: "super-secret", Model: "test-model", Enabled: true}, fakeAIProvider{})
	handler := &AIChatHandler{Service: service}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/ai/status", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "super-secret") {
		t.Fatalf("unexpected status response: %d %s", response.Code, response.Body.String())
	}
}

type fakeDataReader struct{ request ai.DataReadRequest }

func (f *fakeDataReader) Read(_ context.Context, userID string, request ai.DataReadRequest) (ai.DataReadResult, error) {
	if userID != "local-user" {
		return ai.DataReadResult{}, context.Canceled
	}
	f.request = request
	return ai.DataReadResult{SourceID: request.SourceID, Records: []ai.ContextEvidence{}, Limit: request.Limit}, nil
}

func TestAIDataSourcesEndpoint(t *testing.T) {
	handler := &AIChatHandler{}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/ai/data-sources", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"answers"`) || !strings.Contains(response.Body.String(), `"id":"journal"`) {
		t.Fatalf("unexpected source catalog response: %d %s", response.Code, response.Body.String())
	}
}

func TestAIDataReadEndpointUsesServerIdentityAndFilters(t *testing.T) {
	reader := &fakeDataReader{}
	handler := &AIChatHandler{DataAccess: reader}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/ai/data?source=answers&session_id=s1&course_id=c1&limit=20", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if reader.request.SourceID != "answers" || reader.request.SessionID != "s1" || reader.request.CourseID != "c1" || reader.request.Limit != 20 {
		t.Fatalf("filters not forwarded: %+v", reader.request)
	}
}

func TestAIDataReadEndpointRejectsInvalidLimit(t *testing.T) {
	handler := &AIChatHandler{DataAccess: &fakeDataReader{}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/ai/data?source=answers&limit=201", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestAIInterventionFeedbackRouteRequiresConfiguredStore(t *testing.T) {
	handler := &AIChatHandler{}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/ai/interventions/123/feedback", strings.NewReader(`{"usefulness":5}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestAIInterventionEventsRouteRequiresConfiguredStore(t *testing.T) {
	handler := &AIChatHandler{}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/ai/interventions/123/events", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestTrimAIHistoryKeepsRecentMessagesWithinWindowAndBudget(t *testing.T) {
	messages := []ai.Message{
		{Role: "user", Content: "old-1"},
		{Role: "assistant", Content: "old-2"},
		{Role: "user", Content: "middle-1"},
		{Role: "assistant", Content: "middle-2"},
		{Role: "user", Content: "latest"},
	}
	got := trimAIHistory(messages, 4, 100)
	if len(got) != 4 || got[0].Content != "old-2" || got[len(got)-1].Content != "latest" {
		t.Fatalf("unexpected sliding window: %+v", got)
	}

	long := []ai.Message{
		{Role: "user", Content: strings.Repeat("a", 60)},
		{Role: "assistant", Content: strings.Repeat("b", 60)},
		{Role: "user", Content: "latest"},
	}
	got = trimAIHistory(long, 10, 70)
	if len(got) != 2 || got[len(got)-1].Content != "latest" {
		t.Fatalf("character budget did not retain the most recent exchange: %+v", got)
	}
}

func TestFormatAIMemoryContextIsBounded(t *testing.T) {
	memories := []ai.Memory{{Type: "fact", CreatedAt: "yesterday", Content: strings.Repeat("x", 1000)}}
	got := formatAIMemoryContext(memories, 200)
	if len([]rune(got)) > 200 {
		t.Fatalf("memory context exceeded budget: %d", len([]rune(got)))
	}
}

type allowedUserOperationAuthorizer struct{}

func (allowedUserOperationAuthorizer) AuthorizeUserOperation(_ context.Context, operation, resourceType, resourceID string) (ai.UserOperationAuthorizationDecision, error) {
	return ai.UserOperationAuthorizationDecision{Outcome: "allowed", Rationale: "test allow"}, nil
}

type deniedUserOperationAuthorizer struct{}

func (deniedUserOperationAuthorizer) AuthorizeUserOperation(_ context.Context, operation, resourceType, resourceID string) (ai.UserOperationAuthorizationDecision, error) {
	return ai.UserOperationAuthorizationDecision{
		Outcome: "not_allowed", Rationale: "test denial",
	}, nil
}

type testAIRoleResolver struct{}

func (testAIRoleResolver) ResolveRole(_ context.Context, requested, current string) (ai.RoleContext, error) {
	role := strings.TrimSpace(requested)
	if role == "" {
		role = current
	}
	return ai.RoleContext{ID: ai.Role(role)}, nil
}

func TestDeniedNewConversationAdmissionDoesNotCreateConversation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()

	roles := testAIRoleResolver{}
	handler := &AIChatHandler{
		Service:                 ai.NewService(ai.Config{Provider: "openai-compatible", APIKey: "secret", Model: "test", Enabled: true}, fakeAIProvider{}),
		DB:                      db,
		Conversations:           &ai.ConversationStore{DB: db, RoleResolver: roles},
		RoleResolver:            roles,
		UserOperationAuthorizer: deniedUserOperationAuthorizer{},
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/ai/chat", strings.NewReader(`{"role":"psychologist","messages":[{"role":"user","content":"Привет"}]}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("a denied admission must not issue conversation INSERT/queries: %v", err)
	}
}
