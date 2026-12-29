package ai

import "testing"

func TestCatalogConfigValidate(t *testing.T) {
	lookup := func(key string) (string, bool) { return "test-secret", key == "OPENROUTER_API_KEY" }
	cfg := CatalogConfig{
		Providers:        []CatalogProvider{{ID: "openrouter-main", Name: "OpenRouter", Type: "openrouter", BaseURL: "https://openrouter.ai/api/v1", CredentialRef: "OPENROUTER_API_KEY"}},
		Models:           []CatalogModel{{ID: "general", ProviderID: "openrouter-main", Name: "General", ProviderModelID: "vendor/model"}},
		RoleAssignments:  map[string]string{"owner": "general", "curator": "general", "future_ai_role": "general"},
		EmbeddingModelID: "general",
	}
	if err := cfg.Validate(lookup); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestCatalogConfigRejectsMissingCredential(t *testing.T) {
	cfg := CatalogConfig{Providers: []CatalogProvider{{ID: "p", Name: "P", Type: "openrouter", BaseURL: "https://example.com/v1", CredentialRef: "MISSING_KEY"}}, Models: []CatalogModel{{ID: "m", ProviderID: "p", Name: "M", ProviderModelID: "vendor/model"}}}
	if err := cfg.Validate(func(string) (string, bool) { return "", false }); err == nil {
		t.Fatal("expected missing credential error")
	}
}

func TestCatalogConfigRejectsUnknownModelAssignment(t *testing.T) {
	cfg := CatalogConfig{Providers: []CatalogProvider{{ID: "p", Name: "P", Type: "openrouter", BaseURL: "https://example.com/v1", CredentialRef: "API_KEY"}}, Models: []CatalogModel{{ID: "m", ProviderID: "p", Name: "M", ProviderModelID: "vendor/model"}}, RoleAssignments: map[string]string{"owner": "missing"}}
	if err := cfg.Validate(func(string) (string, bool) { return "secret", true }); err == nil {
		t.Fatal("expected unknown model error")
	}
}

func TestCatalogConfigRoleIDsFollowDatabaseRoleContract(t *testing.T) {
	for _, roleID := range []string{"future_ai_role", "methodology_head", "regime_control_head"} {
		if !validAIRoleCatalogID(roleID) {
			t.Fatalf("valid dynamic AI role id %q was rejected", roleID)
		}
	}
	for _, roleID := range []string{"FutureRole", "future-role", "_future", ""} {
		if validAIRoleCatalogID(roleID) {
			t.Fatalf("invalid AI role id %q was accepted", roleID)
		}
	}
	if got := aiRoleDisplayName("future_ai_role"); got != "Future Ai Role" {
		t.Fatalf("display name=%q", got)
	}
}
