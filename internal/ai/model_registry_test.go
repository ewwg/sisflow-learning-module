package ai

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestPostgresModelResolverUsesRoleModelProviderChain(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT p.provider_type, p.base_url, p.credential_ref, p.settings,").
		WithArgs("custom_role").
		WillReturnRows(sqlmock.NewRows([]string{"provider_type", "base_url", "credential_ref", "settings", "provider_model_id", "parameters"}).
			AddRow("openrouter", "https://openrouter.ai/api/v1", "ROLE_LLM_SECRET", []byte(`{"timeout_seconds":90,"proxy":"socks5://127.0.0.1:19999","headers":{"HTTP-Referer":"https://sisflow.local"}}`), "vendor/model-x", []byte(`{"temperature":0.2,"max_output_tokens":1200,"reasoning":{"enabled":true},"top_p":0.85}`)))

	resolver := NewPostgresModelResolver(db)
	resolver.LookupEnv = func(key string) (string, bool) {
		if key == "ROLE_LLM_SECRET" {
			return "test-secret", true
		}
		return "", false
	}
	resolved, err := resolver.ResolveRoleModel(context.Background(), "custom_role", Config{Enabled: true, Temperature: 0.7, MaxOutputTokens: 500})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Provider != "openrouter" || resolved.Model != "vendor/model-x" || resolved.APIKey != "test-secret" {
		t.Fatalf("unexpected provider/model/credential resolution: %#v", resolved)
	}
	if resolved.Temperature != 0.2 || resolved.MaxOutputTokens != 1200 || resolved.TimeoutSeconds != 90 {
		t.Fatalf("model/provider parameters not applied: %#v", resolved)
	}
	if resolved.Proxy != "socks5://127.0.0.1:19999" || resolved.ProviderHeaders["HTTP-Referer"] != "https://sisflow.local" {
		t.Fatalf("provider transport settings not applied: %#v", resolved)
	}
	if resolved.RequestParameters["top_p"] != 0.85 || resolved.RequestParameters["reasoning"] == nil {
		t.Fatalf("model-specific request options not preserved: %#v", resolved.RequestParameters)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresModelResolverFailsClosedWithoutAssignment(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT p.provider_type, p.base_url, p.credential_ref, p.settings,").
		WithArgs("unknown_role").WillReturnError(sql.ErrNoRows)
	resolver := NewPostgresModelResolver(db)
	_, err = resolver.ResolveRoleModel(context.Background(), "unknown_role", Config{Enabled: true})
	if err == nil || !errors.Is(err, sql.ErrNoRows) && err.Error() != `role "unknown_role" has no active LLM model assignment` {
		t.Fatalf("error = %v, want missing role assignment", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresModelResolverRejectsMissingCredential(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT p.provider_type, p.base_url, p.credential_ref, p.settings,").
		WithArgs("custom_role").
		WillReturnRows(sqlmock.NewRows([]string{"provider_type", "base_url", "credential_ref", "settings", "provider_model_id", "parameters"}).
			AddRow("openai-compatible", "https://api.example.test/v1", "MISSING_PROVIDER_SECRET", []byte(`{}`), "model-x", []byte(`{}`)))
	resolver := NewPostgresModelResolver(db)
	resolver.LookupEnv = func(string) (string, bool) { return "", false }
	_, err = resolver.ResolveRoleModel(context.Background(), "custom_role", Config{Enabled: true})
	if err == nil {
		t.Fatal("expected missing credential error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type fixedRoleModelResolver struct{ config Config }

func (r fixedRoleModelResolver) ResolveRoleModel(_ context.Context, _ string, _ Config) (Config, error) {
	return r.config, nil
}

type roleRoutingProvider struct{ got Config }

func (p *roleRoutingProvider) Chat(_ context.Context, cfg Config, _ []Message) (string, error) {
	p.got = cfg
	return "ok", nil
}

func TestServiceUsesResolvedRoleModelAndProvider(t *testing.T) {
	provider := &roleRoutingProvider{}
	resolver := fixedRoleModelResolver{config: Config{
		Enabled: true, Provider: "openai-compatible", BaseURL: "https://provider.example/v1",
		APIKey: "provider-secret", Models: []string{"assigned-model"}, Model: "assigned-model",
	}}
	service := NewServiceWithModelResolver(Config{Enabled: true}, provider, resolver)
	answer, model, err := service.ChatWithModelForRole(context.Background(), Role("new_role"), []Message{{Role: "user", Content: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	if answer != "ok" || model != "assigned-model" {
		t.Fatalf("answer=%q model=%q", answer, model)
	}
	if provider.got.Provider != "openai-compatible" || provider.got.BaseURL != "https://provider.example/v1" || provider.got.APIKey != "provider-secret" {
		t.Fatalf("provider config was not resolved from role assignment: %#v", provider.got)
	}
}
