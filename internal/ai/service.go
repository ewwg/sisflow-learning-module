package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrNotConfigured = errors.New("AI provider is not configured")

// Message is the provider-neutral conversation message shape.
type Message struct {
	ID               int64           `json:"-"` // database id is internal retrieval provenance, never client-controlled
	Role             string          `json:"role"`
	Content          string          `json:"content"`
	ToolCalls        []ToolCall      `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	Name             string          `json:"name,omitempty"`
	Reasoning        string          `json:"reasoning,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

type Provider interface {
	Chat(context.Context, Config, []Message) (string, error)
}

type Service struct {
	config        Config
	provider      Provider
	modelResolver RoleModelResolver
}

func NewService(config Config, provider Provider) *Service {
	return NewServiceWithModelResolver(config, provider, nil)
}

// NewServiceWithModelResolver enables database-backed role → model → provider
// routing. A nil resolver preserves the legacy configuration path for tests and
// deployments that have not yet enabled the catalog migration.
func NewServiceWithModelResolver(config Config, provider Provider, resolver RoleModelResolver) *Service {
	if provider == nil {
		provider = NewOpenAICompatibleProvider(nil)
	}
	return &Service{config: config, provider: provider, modelResolver: resolver}
}

func (s *Service) Enabled() bool {
	if s == nil {
		return false
	}
	if s.modelResolver != nil {
		return s.config.Enabled
	}
	return s.config.IsEnabled()
}

// Readiness returns a safe operational status and reason for diagnostics.
func (s *Service) Readiness() (string, string) {
	if s == nil {
		return "misconfigured", "service_unavailable"
	}
	if s.modelResolver != nil {
		if !s.config.Enabled {
			return "disabled", "disabled_by_config"
		}
		return "ready", "database_role_model_routing"
	}
	return s.config.Readiness()
}

// EmbeddingModel returns the configured embedding model identifier. It is
// used to keep vector retrieval within a single embedding space.
func (s *Service) EmbeddingModel() string {
	if s == nil {
		return ""
	}
	if modelID := strings.TrimSpace(s.config.Catalog.EmbeddingModelID); modelID != "" {
		return modelID
	}
	return strings.TrimSpace(s.config.EmbeddingModel)
}

// RequestTimeout returns the configured end-to-end AI request timeout.
// A zero value means that the service does not impose its own deadline.
func (s *Service) RequestTimeout() time.Duration {
	if s == nil {
		return 0
	}
	return s.config.EffectiveTimeout()
}

func (s *Service) PublicStatus() map[string]any {
	if s == nil {
		return map[string]any{"enabled": false, "provider": "", "model": ""}
	}
	model := firstModel(s.config)
	provider := s.config.Provider
	enabled := s.config.IsEnabled()
	if s.modelResolver != nil {
		model = "database-assigned"
		provider = "per-role"
		enabled = s.config.Enabled
	}
	if model == "" && len(s.config.RoleModels) > 0 {
		model = "role-specific"
	}
	return map[string]any{
		"enabled":  enabled,
		"provider": provider,
		"model":    model,
	}
}

func (s *Service) Chat(ctx context.Context, messages []Message) (string, error) {
	answer, _, err := s.ChatWithModel(ctx, messages)
	return answer, err
}

func (s *Service) ChatWithModel(ctx context.Context, messages []Message) (string, string, error) {
	return s.chatWithModels(ctx, s.config.ModelList(), messages)
}

// ChatWithModelForRole routes through the database role → model → provider
// assignment when a resolver is configured. The legacy configuration path is
// retained only for deployments that have not enabled the PostgreSQL catalog.
func (s *Service) ChatWithModelForRole(ctx context.Context, role Role, messages []Message) (string, string, error) {
	if s == nil {
		return "", "", ErrNotConfigured
	}
	cfg, err := s.configForRole(ctx, role)
	if err != nil {
		return "", "", err
	}
	return s.chatWithConfig(ctx, cfg, cfg.ModelList(), messages)
}

func (s *Service) configForRole(ctx context.Context, role Role) (Config, error) {
	if s == nil {
		return Config{}, ErrNotConfigured
	}
	if s.modelResolver == nil {
		cfg := s.config
		cfg.Models = s.config.ModelsForRole(role)
		return cfg, nil
	}
	if !s.config.Enabled {
		return Config{}, ErrNotConfigured
	}
	return s.modelResolver.ResolveRoleModel(ctx, string(role), s.config)
}

func (s *Service) chatWithModels(ctx context.Context, models []string, messages []Message) (string, string, error) {
	cfg := s.config
	cfg.Models = models
	return s.chatWithConfig(ctx, cfg, models, messages)
}

func (s *Service) chatWithConfig(ctx context.Context, cfg Config, models []string, messages []Message) (string, string, error) {
	started := time.Now()
	if timeout := cfg.EffectiveTimeout(); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if !cfg.IsEnabled() {
		log.Printf("[AI][error] event=ai.request.rejected reason=not_configured")
		return "", "", ErrNotConfigured
	}
	if s.provider == nil {
		log.Printf("[AI][error] event=ai.request.rejected reason=provider_adapter_unavailable")
		return "", "", errors.New("AI provider adapter is unavailable")
	}
	if len(models) == 0 {
		return "", "", ErrNotConfigured
	}
	log.Printf("[AI][info] event=ai.request.started provider=%q models=%q message_count=%d timeout=%s proxy=%q", cfg.Provider, models, len(messages), cfg.EffectiveTimeout(), safeProxyURL(cfg.Proxy))
	// Log operational metadata only; conversation content and model output are private data.
	log.Printf("[AI][debug] event=ai.conversation.input message_count=%d input_chars=%d", len(messages), messageContentLength(messages))
	var lastErr error
	for index, model := range models {
		attemptStarted := time.Now()
		attempt := cfg
		attempt.Model = model
		log.Printf("[AI][info] event=ai.model.attempt provider=%q model=%q attempt=%d/%d", attempt.Provider, model, index+1, len(models))
		answer, err := s.provider.Chat(ctx, attempt, messages)
		elapsed := time.Since(attemptStarted)
		if err == nil {
			log.Printf("[AI][debug] event=ai.model.response provider=%q model=%q duration=%s answer_chars=%d", attempt.Provider, model, elapsed, len([]rune(answer)))
			log.Printf("[AI][info] event=ai.request.completed provider=%q model=%q duration=%s total_duration=%s", attempt.Provider, model, elapsed, time.Since(started))
			return answer, model, nil
		}
		log.Printf("[AI][error] event=ai.model.failed provider=%q model=%q duration=%s error=%q", attempt.Provider, model, elapsed, err.Error())
		if index+1 < len(models) {
			log.Printf("[AI][warn] event=ai.model.fallback from=%q to=%q", model, models[index+1])
		}
		lastErr = fmt.Errorf("model %q failed: %w", model, err)
	}
	log.Printf("[AI][error] event=ai.request.failed provider=%q duration=%s error=%q", cfg.Provider, time.Since(started), lastErr)
	return "", "", lastErr
}

func messageContentLength(messages []Message) int {
	total := 0
	for _, message := range messages {
		total += len([]rune(message.Content))
	}
	return total
}

func safeProxyURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return "<invalid-proxy-url>"
	}
	if u.User != nil {
		u.User = url.UserPassword("***", "***")
	}
	return u.String()
}

type OpenAICompatibleProvider struct {
	client *http.Client
}

func NewOpenAICompatibleProvider(client *http.Client) *OpenAICompatibleProvider {
	if client == nil {
		client = &http.Client{}
	}
	return &OpenAICompatibleProvider{client: client}
}

type chatCompletionsRequest struct {
	Model       string         `json:"model"`
	Messages    []Message      `json:"messages"`
	MaxTokens   int            `json:"max_tokens,omitempty"`
	Temperature *float64       `json:"temperature,omitempty"`
	Extra       map[string]any `json:"-"`
}

// MarshalJSON forwards explicitly configured OpenAI-compatible model options
// while keeping transport/internal fields out of the provider request body.
func (r chatCompletionsRequest) MarshalJSON() ([]byte, error) {
	payload := make(map[string]any, len(r.Extra)+4)
	for key, value := range r.Extra {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "model", "messages", "max_tokens", "temperature", "timeout_seconds", "max_output_tokens":
			continue
		default:
			payload[key] = value
		}
	}
	payload["model"] = r.Model
	payload["messages"] = r.Messages
	if r.MaxTokens > 0 {
		payload["max_tokens"] = r.MaxTokens
	}
	if r.Temperature != nil {
		payload["temperature"] = *r.Temperature
	}
	return json.Marshal(payload)
}

type chatCompletionsResponse struct {
	Choices []struct {
		Message struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			Reasoning string `json:"reasoning"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		CompletionTokens int `json:"completion_tokens"`
		PromptTokens     int `json:"prompt_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (p *OpenAICompatibleProvider) Chat(ctx context.Context, cfg Config, messages []Message) (string, error) {
	providerMessages := make([]Message, 0, len(messages)+1)
	if instruction := strings.TrimSpace(cfg.SystemInstruction); instruction != "" {
		providerMessages = append(providerMessages, Message{Role: "system", Content: instruction})
	}
	providerMessages = append(providerMessages, messages...)

	initialMaxTokens := cfg.MaxOutputTokens
	if initialMaxTokens <= 0 {
		initialMaxTokens = 1024
	}
	maxAttempts := 1
	retryMaxTokens := nextOutputTokenLimit(initialMaxTokens)
	if retryMaxTokens > initialMaxTokens {
		maxAttempts = 2
	}

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		maxTokens := initialMaxTokens
		if attempt == 2 {
			maxTokens = retryMaxTokens
			log.Printf("[AI][warn] event=ai.model.output_limit_retry model=%q previous_max_tokens=%d retry_max_tokens=%d reason=%q", cfg.Model, initialMaxTokens, retryMaxTokens, "finish_reason=length")
		}

		answer, finishReason, reasoningPresent, err := p.chatCompletion(ctx, cfg, providerMessages, maxTokens)
		if err != nil {
			return "", err
		}
		if finishReason == "length" {
			if attempt < maxAttempts {
				log.Printf("[AI][warn] event=ai.model.output_truncated model=%q attempt=%d max_tokens=%d reasoning_present=%t retrying=true", cfg.Model, attempt, maxTokens, reasoningPresent)
				continue
			}
			return "", fmt.Errorf("provider response was truncated: finish_reason=length, max_tokens=%d, reasoning_present=%t; increase llm.max_tokens or select a model with a larger output budget", maxTokens, reasoningPresent)
		}
		if strings.TrimSpace(answer) == "" {
			if reasoningPresent {
				return "", fmt.Errorf("provider returned reasoning without a user-facing answer: finish_reason=%q", finishReason)
			}
			return "", fmt.Errorf("provider returned an empty answer: finish_reason=%q", finishReason)
		}
		return strings.TrimSpace(answer), nil
	}
	return "", errors.New("provider returned no usable answer after output-limit retry")
}

func nextOutputTokenLimit(current int) int {
	const maxOutputTokens = 8192
	if current >= maxOutputTokens {
		return current
	}
	next := current * 3
	if next < current+512 {
		next = current + 512
	}
	if next > maxOutputTokens {
		next = maxOutputTokens
	}
	return next
}

func (p *OpenAICompatibleProvider) chatCompletion(ctx context.Context, cfg Config, providerMessages []Message, maxTokens int) (string, string, bool, error) {
	temperature := cfg.Temperature
	payload, err := json.Marshal(chatCompletionsRequest{
		Model: cfg.Model, Messages: providerMessages, MaxTokens: maxTokens, Temperature: &temperature, Extra: cfg.RequestParameters,
	})
	if err != nil {
		return "", "", false, fmt.Errorf("encode provider request: %w", err)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", "", false, fmt.Errorf("create provider request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for name, value := range cfg.ProviderHeaders {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "authorization", "content-type", "host":
			continue
		}
		req.Header.Set(name, value)
	}
	requestStarted := time.Now()
	log.Printf("[AI][debug] event=ai.http.request method=%s url=%q model=%q max_tokens=%d timeout=%s proxy=%q payload_bytes=%d", req.Method, req.URL.String(), cfg.Model, maxTokens, cfg.EffectiveTimeout(), safeProxyURL(cfg.Proxy), len(payload))

	client, clientErr := configuredHTTPClient(cfg, p.client)
	if clientErr != nil {
		return "", "", false, clientErr
	}
	log.Printf("[AI][info] event=ai.connection.started provider=%q model=%q endpoint=%q proxy=%q", cfg.Provider, cfg.Model, req.URL.Host, safeProxyURL(cfg.Proxy))
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[AI][error] event=ai.connection.failed provider=%q model=%q endpoint=%q duration=%s error=%q", cfg.Provider, cfg.Model, req.URL.Host, time.Since(requestStarted), err.Error())
		log.Printf("[AI][error] event=ai.http.transport_failed url=%q duration=%s error=%q", req.URL.String(), time.Since(requestStarted), err.Error())
		return "", "", false, fmt.Errorf("provider request failed: %w", err)
	}
	log.Printf("[AI][info] event=ai.connection.success provider=%q model=%q endpoint=%q http_status=%d duration=%s", cfg.Provider, cfg.Model, req.URL.Host, resp.StatusCode, time.Since(requestStarted))
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		log.Printf("[AI][error] event=ai.http.response_read_failed status=%d error=%q", resp.StatusCode, err.Error())
		return "", "", false, fmt.Errorf("read provider response: %w", err)
	}
	log.Printf("[AI][debug] event=ai.http.response status=%d duration=%s response_bytes=%d", resp.StatusCode, time.Since(requestStarted), len(body))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var providerErr chatCompletionsResponse
		if json.Unmarshal(body, &providerErr) == nil && providerErr.Error != nil && strings.TrimSpace(providerErr.Error.Message) != "" {
			return "", "", false, fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, providerErr.Error.Message)
		}
		return "", "", false, fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}
	var result chatCompletionsResponse
	if err := json.Unmarshal(body, &result); err != nil {
		log.Printf("[AI][error] event=ai.http.decode_failed error=%q response_bytes=%d", err.Error(), len(body))
		return "", "", false, fmt.Errorf("decode provider response: %w", err)
	}
	if len(result.Choices) == 0 {
		return "", "", false, errors.New("provider returned no choices")
	}
	choice := result.Choices[0]
	answer := strings.TrimSpace(choice.Message.Content)
	reasoningPresent := strings.TrimSpace(choice.Message.Reasoning) != ""
	completionTokens := 0
	if result.Usage != nil {
		completionTokens = result.Usage.CompletionTokens
	}
	log.Printf("[AI][info] event=ai.model.completion_metadata model=%q finish_reason=%q content_bytes=%d reasoning_present=%t completion_tokens=%d max_tokens=%d", cfg.Model, choice.FinishReason, len(answer), reasoningPresent, completionTokens, maxTokens)
	return answer, strings.TrimSpace(choice.FinishReason), reasoningPresent, nil
}

// newSOCKS5DialContext creates a SOCKS5 CONNECT dialer. Domain names are sent
// to the proxy as domain-name addresses (ATYP=3), so DNS resolution happens
// remotely instead of on the SisFlow host. Both socks5:// and socks5h:// are
// accepted for configuration clarity.
func newSOCKS5DialContext(proxyURL *url.URL) (func(context.Context, string, string) (net.Conn, error), error) {
	if proxyURL == nil || proxyURL.Hostname() == "" {
		return nil, errors.New("SOCKS5 proxy host is required")
	}
	proxyAddress := proxyURL.Host
	if _, _, err := net.SplitHostPort(proxyAddress); err != nil {
		return nil, fmt.Errorf("SOCKS5 proxy must include host and port: %w", err)
	}
	var username, password string
	if proxyURL.User != nil {
		username = proxyURL.User.Username()
		password, _ = proxyURL.User.Password()
		if len(username) == 0 || len(username) > 255 || len(password) > 255 {
			return nil, errors.New("SOCKS5 username and password must each contain 1 to 255 bytes")
		}
	}

	return func(ctx context.Context, network, target string) (net.Conn, error) {
		socksStarted := time.Now()
		log.Printf("[AI][info] event=ai.socks5.connect.started proxy=%q target=%q network=%q remote_dns=true", safeProxyURL(proxyURL.String()), target, network)
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, fmt.Errorf("SOCKS5 does not support network %q", network)
		}
		proxyConn, err := (&net.Dialer{}).DialContext(ctx, "tcp", proxyAddress)
		if err != nil {
			log.Printf("[AI][error] event=ai.socks5.proxy_tcp_failed proxy=%q duration=%s error=%q", safeProxyURL(proxyURL.String()), time.Since(socksStarted), err.Error())
			return nil, fmt.Errorf("connect to SOCKS5 proxy: %w", err)
		}
		log.Printf("[AI][debug] event=ai.socks5.proxy_tcp_connected proxy=%q", safeProxyURL(proxyURL.String()))
		stopCancel := context.AfterFunc(ctx, func() { _ = proxyConn.Close() })
		defer stopCancel()
		if deadline, ok := ctx.Deadline(); ok {
			if err := proxyConn.SetDeadline(deadline); err != nil {
				_ = proxyConn.Close()
				return nil, err
			}
		}
		stage := "greeting"
		fail := func(err error) (net.Conn, error) {
			log.Printf("[AI][error] event=ai.socks5.handshake_failed stage=%q proxy=%q target=%q duration=%s error=%q", stage, safeProxyURL(proxyURL.String()), target, time.Since(socksStarted), err.Error())
			_ = proxyConn.Close()
			return nil, err
		}

		methods := []byte{0}
		if proxyURL.User != nil {
			methods = append(methods, 2)
		}
		greeting := []byte{5, byte(len(methods))}
		greeting = append(greeting, methods...)
		if _, err := proxyConn.Write(greeting); err != nil {
			return fail(fmt.Errorf("SOCKS5 greeting: %w", err))
		}
		stage = "method_selection"
		var selection [2]byte
		if _, err := io.ReadFull(proxyConn, selection[:]); err != nil {
			return fail(fmt.Errorf("SOCKS5 method selection: %w", err))
		}
		log.Printf("[AI][debug] event=ai.socks5.auth_method_selected method=%d", selection[1])
		if selection[0] != 5 || selection[1] == 0xff {
			return fail(errors.New("SOCKS5 proxy rejected available authentication methods"))
		}
		stage = "authentication"
		switch selection[1] {
		case 0:
		case 2:
			if proxyURL.User == nil {
				return fail(errors.New("SOCKS5 proxy requires authentication but no credentials were configured"))
			}
			auth := []byte{1, byte(len(username))}
			auth = append(auth, username...)
			auth = append(auth, byte(len(password)))
			auth = append(auth, password...)
			if _, err := proxyConn.Write(auth); err != nil {
				return fail(fmt.Errorf("SOCKS5 authentication: %w", err))
			}
			var authReply [2]byte
			if _, err := io.ReadFull(proxyConn, authReply[:]); err != nil {
				return fail(fmt.Errorf("SOCKS5 authentication response: %w", err))
			}
			if authReply[0] != 1 || authReply[1] != 0 {
				log.Printf("[AI][error] event=ai.socks5.authentication_failed reply=%v", authReply)
				return fail(errors.New("SOCKS5 authentication failed"))
			}
			log.Printf("[AI][debug] event=ai.socks5.authentication_succeeded")
		default:
			return fail(fmt.Errorf("SOCKS5 proxy selected unsupported authentication method %d", selection[1]))
		}

		stage = "target_address"
		host, portText, err := net.SplitHostPort(target)
		if err != nil {
			return fail(fmt.Errorf("invalid target address %q: %w", target, err))
		}
		port, err := strconv.ParseUint(portText, 10, 16)
		if err != nil {
			return fail(fmt.Errorf("invalid target port %q", portText))
		}
		request := []byte{5, 1, 0}
		if ip := net.ParseIP(host); ip != nil {
			if ip4 := ip.To4(); ip4 != nil {
				request = append(request, 1)
				request = append(request, ip4...)
			} else {
				request = append(request, 4)
				request = append(request, ip.To16()...)
			}
		} else {
			if len(host) == 0 || len(host) > 255 {
				return fail(fmt.Errorf("invalid target hostname length: %d", len(host)))
			}
			request = append(request, 3, byte(len(host)))
			request = append(request, host...)
		}
		request = append(request, byte(port>>8), byte(port))
		stage = "connect_request"
		if _, err := proxyConn.Write(request); err != nil {
			return fail(fmt.Errorf("SOCKS5 CONNECT request: %w", err))
		}
		stage = "connect_response"
		var reply [4]byte
		if _, err := io.ReadFull(proxyConn, reply[:]); err != nil {
			return fail(fmt.Errorf("SOCKS5 CONNECT response: %w", err))
		}
		if reply[0] != 5 || reply[1] != 0 {
			log.Printf("[AI][error] event=ai.socks5.connect_rejected reply_code=%d target=%q", reply[1], target)
			return fail(fmt.Errorf("SOCKS5 CONNECT failed with reply code %d", reply[1]))
		}
		log.Printf("[AI][info] event=ai.socks5.connect.succeeded proxy=%q target=%q duration=%s", safeProxyURL(proxyURL.String()), target, time.Since(socksStarted))
		stage = "bound_address"
		var bindLength int
		switch reply[3] {
		case 1:
			bindLength = 4
		case 4:
			bindLength = 16
		case 3:
			var length [1]byte
			if _, err := io.ReadFull(proxyConn, length[:]); err != nil {
				return fail(fmt.Errorf("SOCKS5 bound address: %w", err))
			}
			bindLength = int(length[0])
		default:
			return fail(fmt.Errorf("SOCKS5 returned unknown address type %d", reply[3]))
		}
		if _, err := io.CopyN(io.Discard, proxyConn, int64(bindLength+2)); err != nil {
			return fail(fmt.Errorf("SOCKS5 bound address: %w", err))
		}
		stage = "clear_deadline"
		if err := proxyConn.SetDeadline(time.Time{}); err != nil {
			return fail(err)
		}
		return proxyConn, nil
	}, nil
}

func firstModel(cfg Config) string {
	models := cfg.ModelList()
	if len(models) == 0 {
		return ""
	}
	return models[0]
}

// DefaultConfig supplies conservative defaults; credentials are always injected
// separately from the environment.
func DefaultConfig() Config {
	return Config{
		Provider:          "openrouter",
		BaseURL:           "https://openrouter.ai/api/v1",
		Temperature:       0.7,
		MaxOutputTokens:   500,
		TimeoutSeconds:    180,
		SystemInstruction: "",
	}
}

func configuredHTTPClient(cfg Config, base *http.Client) (*http.Client, error) {
	if base == nil {
		base = &http.Client{}
	}
	copyClient := *base
	copyClient.Timeout = 0
	if strings.TrimSpace(cfg.Proxy) != "" {
		proxyURL, err := url.Parse(cfg.Proxy)
		if err != nil || proxyURL.Scheme == "" || proxyURL.Host == "" {
			return nil, fmt.Errorf("invalid LLM proxy URL %q", safeProxyURL(cfg.Proxy))
		}
		transport, ok := copyClient.Transport.(*http.Transport)
		if !ok || transport == nil {
			transport = http.DefaultTransport.(*http.Transport)
		}
		transport = transport.Clone()
		switch strings.ToLower(proxyURL.Scheme) {
		case "http", "https":
			transport.Proxy = http.ProxyURL(proxyURL)
		case "socks5", "socks5h":
			if proxyURL.Path != "" && proxyURL.Path != "/" || proxyURL.RawQuery != "" || proxyURL.Fragment != "" {
				return nil, fmt.Errorf("invalid SOCKS5 proxy URL %q", safeProxyURL(cfg.Proxy))
			}
			dial, err := newSOCKS5DialContext(proxyURL)
			if err != nil {
				return nil, fmt.Errorf("configure SOCKS5 proxy: %w", err)
			}
			transport.Proxy = nil
			transport.DialContext = dial
		default:
			return nil, fmt.Errorf("unsupported LLM proxy scheme %q", proxyURL.Scheme)
		}
		copyClient.Transport = transport
	}
	return &copyClient, nil
}

// Embed returns an embedding from the configured OpenAI-compatible endpoint.
// The database migration currently uses 1536-dimensional vectors.
func (s *Service) Embed(ctx context.Context, input string) ([]float64, string, error) {
	if !s.Enabled() {
		return nil, "", ErrNotConfigured
	}
	embedConfig := s.config
	model := strings.TrimSpace(embedConfig.EmbeddingModel)
	if resolver, ok := s.modelResolver.(EmbeddingModelResolver); ok {
		var err error
		embedConfig, model, err = resolver.ResolveEmbeddingModel(ctx, s.config)
		if err != nil {
			return nil, "", err
		}
	}
	if model == "" {
		return nil, "", errors.New("embedding model is not configured; pgvector retrieval is disabled")
	}
	if timeout := embedConfig.EffectiveTimeout(); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(embedConfig.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	body, _ := json.Marshal(map[string]any{"model": model, "input": input})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+embedConfig.APIKey)
	req.Header.Set("Content-Type", "application/json")
	for name, value := range embedConfig.ProviderHeaders {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "authorization", "content-type", "host":
			continue
		}
		req.Header.Set(name, value)
	}
	baseClient := s.providerHTTPClient()
	client, clientErr := configuredHTTPClient(embedConfig, baseClient)
	if clientErr != nil {
		return nil, "", clientErr
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("embedding request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("embedding provider HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var result struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, "", fmt.Errorf("decode embedding response: %w", err)
	}
	if len(result.Data) == 0 || len(result.Data[0].Embedding) != 1536 {
		return nil, "", fmt.Errorf("embedding dimension mismatch: expected 1536")
	}
	return result.Data[0].Embedding, model, nil
}

func (s *Service) providerHTTPClient() *http.Client {
	if p, ok := s.provider.(*OpenAICompatibleProvider); ok && p.client != nil {
		return p.client
	}
	return &http.Client{}
}
