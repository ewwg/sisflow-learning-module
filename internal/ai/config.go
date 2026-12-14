package ai

import (
	"strings"
	"time"
)

// Config is the LLM connection and generation configuration. The API key and
// Enabled flag are injected by the server configuration loader and are never
// serialized to clients.
type Config struct {
	Provider string   `json:"provider"`
	BaseURL  string   `json:"base_url"`
	Models   []string `json:"models"`
	// RoleModels is retained only for the one-time legacy catalog bootstrap and
	// database-free compatibility mode. Database-backed runtime routing does
	// not consult this map.
	RoleModels      map[string][]string `json:"role_models,omitempty"`
	Catalog         CatalogConfig       `json:"catalog,omitempty"`
	Model           string              `json:"-"` // selected model; kept for provider adapter compatibility
	APIKey          string              `json:"-"`
	Temperature     float64             `json:"temperature"`
	MaxOutputTokens int                 `json:"max_tokens"`
	Timeout         time.Duration       `json:"-"`
	TimeoutSeconds  int                 `json:"timeout_seconds,omitempty"`
	Proxy           string              `json:"proxy,omitempty"`
	// ProviderHeaders and RequestParameters are resolved from catalog rows.
	// They are never populated from user messages.
	ProviderHeaders   map[string]string `json:"-"`
	RequestParameters map[string]any    `json:"-"`
	SystemInstruction string            `json:"-"`
	EmbeddingModel    string            `json:"embedding_model,omitempty"`
	Enabled           bool              `json:"-"`
}

func (c Config) ModelList() []string {
	models := make([]string, 0, len(c.Models)+1)
	seen := map[string]bool{}
	for _, model := range c.Models {
		model = strings.TrimSpace(model)
		if model != "" && !seen[model] {
			models = append(models, model)
			seen[model] = true
		}
	}
	if len(models) == 0 && strings.TrimSpace(c.Model) != "" {
		models = append(models, strings.TrimSpace(c.Model))
	}
	return models
}

// ModelsForRole returns role-specific models when configured, otherwise the
// shared fallback list. Unknown roles never gain a separate configuration.
func (c Config) ModelsForRole(role Role) []string {
	if models := (Config{Models: c.RoleModels[string(role)]}).ModelList(); len(models) > 0 {
		return models
	}
	return c.ModelList()
}

func (c Config) EffectiveTimeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	if c.TimeoutSeconds > 0 {
		return time.Duration(c.TimeoutSeconds) * time.Second
	}
	// Zero means no AI-specific deadline. The caller's context remains the
	// sole authority for cancellation; defaults belong in DefaultConfig.
	return 0
}

// Readiness reports whether the AI gateway is intentionally disabled, ready, or
// misconfigured. It never exposes secret values.
func (c Config) Readiness() (status, reason string) {
	if !c.Enabled {
		return "disabled", "disabled_by_config"
	}
	provider := strings.ToLower(strings.TrimSpace(c.Provider))
	if provider != "openrouter" && provider != "openai-compatible" {
		return "misconfigured", "unsupported_provider"
	}
	if strings.TrimSpace(c.APIKey) == "" {
		return "misconfigured", "missing_api_key"
	}
	hasModels := len(c.ModelList()) > 0
	if !hasModels {
		for _, models := range c.RoleModels {
			if len((Config{Models: models}).ModelList()) > 0 {
				hasModels = true
				break
			}
		}
	}
	if !hasModels {
		return "misconfigured", "missing_model"
	}
	return "ready", "configured"
}

func (c Config) IsEnabled() bool {
	provider := strings.ToLower(strings.TrimSpace(c.Provider))
	providerSupported := provider == "openrouter" || provider == "openai-compatible"
	hasModels := len(c.ModelList()) > 0
	if !hasModels {
		for _, models := range c.RoleModels {
			if len((Config{Models: models}).ModelList()) > 0 {
				hasModels = true
				break
			}
		}
	}
	return c.Enabled && providerSupported && strings.TrimSpace(c.APIKey) != "" && hasModels
}
