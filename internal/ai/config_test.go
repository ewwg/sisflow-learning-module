package ai

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEffectiveTimeoutUsesExplicitConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
		want time.Duration
	}{
		{name: "duration override", cfg: Config{Timeout: 2 * time.Minute, TimeoutSeconds: 30}, want: 2 * time.Minute},
		{name: "seconds from config", cfg: Config{TimeoutSeconds: 180}, want: 3 * time.Minute},
		{name: "no implicit fallback", cfg: Config{}, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.EffectiveTimeout(); got != tc.want {
				t.Fatalf("EffectiveTimeout() = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestDefaultConfigHasExplicitRequestTimeout(t *testing.T) {
	if got := DefaultConfig().EffectiveTimeout(); got != 180*time.Second {
		t.Fatalf("DefaultConfig timeout = %s, want 3m", got)
	}
}

func TestConfigReadinessDistinguishesDisabledAndMisconfigured(t *testing.T) {
	tests := []struct {
		name   string
		cfg    Config
		status string
		reason string
	}{
		{name: "intentionally disabled", cfg: Config{}, status: "disabled", reason: "disabled_by_config"},
		{name: "missing key", cfg: Config{Enabled: true, Provider: "openrouter", Models: []string{"model"}}, status: "misconfigured", reason: "missing_api_key"},
		{name: "missing model", cfg: Config{Enabled: true, Provider: "openrouter", APIKey: "secret"}, status: "misconfigured", reason: "missing_model"},
		{name: "unsupported provider", cfg: Config{Enabled: true, Provider: "other", APIKey: "secret", Models: []string{"model"}}, status: "misconfigured", reason: "unsupported_provider"},
		{name: "ready", cfg: Config{Enabled: true, Provider: "openrouter", APIKey: "secret", Models: []string{"model"}}, status: "ready", reason: "configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, reason := tt.cfg.Readiness()
			if status != tt.status || reason != tt.reason {
				t.Fatalf("Readiness() = (%q, %q), want (%q, %q)", status, reason, tt.status, tt.reason)
			}
		})
	}
}

func TestConfigLoadsSeparateEmbeddingModel(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"provider":"openrouter","base_url":"https://openrouter.ai/api/v1","models":["nvidia/nemotron-3.5-super-vl:free"],"embedding_model":"openai/text-embedding-3-small"}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.EmbeddingModel != "openai/text-embedding-3-small" {
		t.Fatalf("embedding model = %q", cfg.EmbeddingModel)
	}
}
