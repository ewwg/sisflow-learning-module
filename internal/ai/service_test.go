package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOpenAICompatibleProviderSendsSystemInstructionAndConversation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-secret" {
			t.Fatalf("authorization = %q", got)
		}
		var request chatCompletionsRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Model != "test-model" || len(request.Messages) != 2 {
			t.Fatalf("unexpected request payload: %#v", request)
		}
		if request.Messages[0].Role != "system" || request.Messages[0].Content != "test instruction" {
			t.Fatalf("system instruction not prepended: %#v", request.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Hello from test"}}]}`))
	}))
	defer server.Close()

	service := NewService(Config{
		Provider: "openai-compatible", BaseURL: server.URL + "/v1", APIKey: "test-secret", Enabled: true,
		Models: []string{"test-model"}, Timeout: time.Second, SystemInstruction: "test instruction",
	}, nil)
	answer, err := service.Chat(context.Background(), []Message{{Role: "user", Content: "Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Hello from test" {
		t.Fatalf("answer = %q", answer)
	}
}

func TestServiceRequiresCredentials(t *testing.T) {
	service := NewService(Config{Enabled: true, Models: []string{"test-model"}}, nil)
	if service.Enabled() {
		t.Fatal("service must be disabled without an API key")
	}
	if _, err := service.Chat(context.Background(), []Message{{Role: "user", Content: "hello"}}); err != ErrNotConfigured {
		t.Fatalf("error = %v, want ErrNotConfigured", err)
	}
}

func TestOpenAICompatibleProviderReturnsProviderHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid key"}}`))
	}))
	defer server.Close()
	provider := NewOpenAICompatibleProvider(server.Client())
	_, err := provider.Chat(context.Background(), Config{
		BaseURL: server.URL, APIKey: "bad", Model: "test", Timeout: time.Second,
	}, []Message{{Role: "user", Content: "hello"}})
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("error = %v, want HTTP 401", err)
	}
}

type recordingProvider struct{ seen []string }

func (p *recordingProvider) Chat(_ context.Context, cfg Config, _ []Message) (string, error) {
	p.seen = append(p.seen, cfg.Model)
	if cfg.Model == "first" {
		return "", errors.New("model unavailable")
	}
	return "answer from " + cfg.Model, nil
}

func TestServiceFallsBackThroughConfiguredModels(t *testing.T) {
	provider := &recordingProvider{}
	service := NewService(Config{Enabled: true, Provider: "openrouter", APIKey: "secret", Models: []string{"first", "second"}}, provider)
	answer, usedModel, err := service.ChatWithModel(context.Background(), []Message{{Role: "user", Content: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	if answer != "answer from second" || usedModel != "second" {
		t.Fatalf("answer=%q model=%q", answer, usedModel)
	}
	if strings.Join(provider.seen, ",") != "first,second" {
		t.Fatalf("models tried: %v", provider.seen)
	}
}

func TestOpenAICompatibleProviderSendsTemperature(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request chatCompletionsRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Temperature == nil || *request.Temperature != 0.7 {
			t.Fatalf("temperature = %#v", request.Temperature)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer server.Close()
	provider := NewOpenAICompatibleProvider(server.Client())
	_, err := provider.Chat(context.Background(), Config{BaseURL: server.URL, APIKey: "secret", Model: "m", Temperature: 0.7}, []Message{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestChatCompletionRequestPreservesModelSpecificOptions(t *testing.T) {
	temperature := 0.35
	raw, err := json.Marshal(chatCompletionsRequest{
		Model: "model-x", Messages: []Message{{Role: "user", Content: "hello"}},
		MaxTokens: 2048, Temperature: &temperature,
		Extra: map[string]any{
			"reasoning":         map[string]any{"enabled": true},
			"top_p":             0.85,
			"frequency_penalty": 0.2,
			"max_tokens":        99999,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["max_tokens"] != float64(2048) || payload["temperature"] != 0.35 || payload["top_p"] != 0.85 {
		t.Fatalf("standard or extra model parameters were not applied: %s", raw)
	}
	if _, ok := payload["reasoning"].(map[string]any); !ok {
		t.Fatalf("reasoning options were not forwarded: %s", raw)
	}
	if payload["frequency_penalty"] != 0.2 {
		t.Fatalf("frequency_penalty was not forwarded: %s", raw)
	}
}

func TestOpenAICompatibleProviderRetriesWhenReasoningConsumesOutputLimit(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var request chatCompletionsRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			if request.MaxTokens != 500 {
				t.Fatalf("first max_tokens = %d, want 500", request.MaxTokens)
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":null,"reasoning":"internal analysis"}}],"usage":{"completion_tokens":500}}`))
			return
		}
		if request.MaxTokens != 1500 {
			t.Fatalf("retry max_tokens = %d, want 1500", request.MaxTokens)
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Готовый ответ"}}],"usage":{"completion_tokens":720}}`))
	}))
	defer server.Close()

	provider := NewOpenAICompatibleProvider(server.Client())
	answer, err := provider.Chat(context.Background(), Config{
		BaseURL: server.URL, APIKey: "test", Model: "reasoning-model", MaxOutputTokens: 500, Timeout: time.Second,
	}, []Message{{Role: "user", Content: "Проанализируй данные"}})
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Готовый ответ" {
		t.Fatalf("answer = %q", answer)
	}
	if calls != 2 {
		t.Fatalf("request count = %d, want 2", calls)
	}
}

func TestOpenAICompatibleProviderReturnsUsefulErrorAfterTruncationRetry(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":null,"reasoning":"internal analysis"}}]}`))
	}))
	defer server.Close()

	provider := NewOpenAICompatibleProvider(server.Client())
	_, err := provider.Chat(context.Background(), Config{
		BaseURL: server.URL, APIKey: "test", Model: "reasoning-model", MaxOutputTokens: 500, Timeout: time.Second,
	}, []Message{{Role: "user", Content: "Проанализируй данные"}})
	if err == nil {
		t.Fatal("expected truncation error")
	}
	if !strings.Contains(err.Error(), "finish_reason=length") || !strings.Contains(err.Error(), "max_tokens=1500") || !strings.Contains(err.Error(), "reasoning_present=true") {
		t.Fatalf("error lacks diagnostics: %v", err)
	}
	if calls != 2 {
		t.Fatalf("request count = %d, want 2", calls)
	}
}

func TestNextOutputTokenLimit(t *testing.T) {
	cases := []struct{ input, want int }{{500, 1500}, {1024, 3072}, {7000, 8192}, {8192, 8192}}
	for _, tc := range cases {
		if got := nextOutputTokenLimit(tc.input); got != tc.want {
			t.Errorf("nextOutputTokenLimit(%d) = %d, want %d", tc.input, got, tc.want)
		}
	}
}

func TestServiceRoutesByRoleAndFallsBackToSharedModels(t *testing.T) {
	provider := &recordingProvider{seen: []string{}}
	service := NewService(Config{
		Enabled: true, Provider: "openrouter", APIKey: "secret",
		Models: []string{"shared-model"},
		RoleModels: map[string][]string{
			string(RoleTrainer): {"trainer-model"},
		},
	}, provider)
	if _, model, err := service.ChatWithModelForRole(context.Background(), RoleTrainer, []Message{{Role: "user", Content: "test"}}); err != nil || model != "trainer-model" {
		t.Fatalf("trainer route model=%q err=%v", model, err)
	}
	if _, model, err := service.ChatWithModelForRole(context.Background(), RoleOwner, []Message{{Role: "user", Content: "test"}}); err != nil || model != "shared-model" {
		t.Fatalf("owner fallback model=%q err=%v", model, err)
	}
	if strings.Join(provider.seen, ",") != "trainer-model,shared-model" {
		t.Fatalf("models tried: %v", provider.seen)
	}
}

func TestServiceCanBeEnabledWithRoleModelsOnly(t *testing.T) {
	service := NewService(Config{
		Enabled: true, Provider: "openrouter", APIKey: "secret",
		RoleModels: map[string][]string{string(RoleCurator): {"curator-model"}},
	}, &recordingProvider{})
	if !service.Enabled() {
		t.Fatal("service should be enabled when at least one role model is configured")
	}
	if got := service.PublicStatus()["model"]; got != "role-specific" {
		t.Fatalf("public model status = %v", got)
	}
}
