package ai

import (
	"strings"
	"testing"
)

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

func staffingTestCatalog() CatalogConfig {
	enabled := true
	return CatalogConfig{
		Providers:       []CatalogProvider{{ID: "openrouter", Name: "OpenRouter", Type: "openrouter", BaseURL: "https://openrouter.ai/api/v1", CredentialRef: "OPENROUTER_API_KEY", Enabled: &enabled}},
		Models:          []CatalogModel{{ID: "general", ProviderID: "openrouter", Name: "General", ProviderModelID: "vendor/general", Enabled: &enabled}},
		RoleAssignments: map[string]string{"methodology_head": "general", "profile_block_head": "general", "trainer": "general", "fitness_trainer": "general"},
		Staffing: CatalogStaffing{Departments: []CatalogDepartment{
			{ID: "methodology", Name: "Методологический отдел", HeadRoleID: "methodology_head", Roles: []CatalogStaffRole{{ID: "methodology_head", Name: "Руководитель Методологического отдела", Enabled: true}}},
			{ID: "profile_block", Name: "Профильный блок", HeadRoleID: "profile_block_head", Roles: []CatalogStaffRole{
				{ID: "profile_block_head", Name: "Руководитель Профильного блока", Enabled: true},
				{ID: "trainer", Name: "Тренер", Enabled: true, Prompt: "Ты — Тренер SisFlow."},
				{ID: "fitness_trainer", Name: "Фитнес-тренер", Enabled: true, ModelID: "general", Prompt: "Ты — Фитнес-тренер SisFlow."},
			}},
		}},
	}
}

func validateStaffingTestCatalog(cfg CatalogConfig) error {
	return cfg.Validate(func(key string) (string, bool) { return "test-secret", key == "OPENROUTER_API_KEY" })
}

func TestCatalogStaffingValidate(t *testing.T) {
	if err := validateStaffingTestCatalog(staffingTestCatalog()); err != nil {
		t.Fatalf("valid staffing config rejected: %v", err)
	}
}

func TestCatalogStaffingRejectsDuplicateDepartment(t *testing.T) {
	cfg := staffingTestCatalog()
	cfg.Staffing.Departments = append(cfg.Staffing.Departments, cfg.Staffing.Departments[0])
	if err := validateStaffingTestCatalog(cfg); err == nil || !strings.Contains(err.Error(), "duplicate department") {
		t.Fatalf("expected duplicate department error, got %v", err)
	}
}

func TestCatalogStaffingRejectsDuplicateRoleAcrossDepartments(t *testing.T) {
	cfg := staffingTestCatalog()
	cfg.Staffing.Departments[0].Roles = append(cfg.Staffing.Departments[0].Roles, CatalogStaffRole{ID: "trainer", Name: "Второй тренер", Enabled: true, ModelID: "general"})
	if err := validateStaffingTestCatalog(cfg); err == nil || !strings.Contains(err.Error(), "multiple departments") {
		t.Fatalf("expected duplicate role error, got %v", err)
	}
}

func TestCatalogStaffingRequiresDepartmentHead(t *testing.T) {
	cfg := staffingTestCatalog()
	cfg.Staffing.Departments[1].HeadRoleID = "missing_head"
	if err := validateStaffingTestCatalog(cfg); err == nil || !strings.Contains(err.Error(), "head role") {
		t.Fatalf("expected department head error, got %v", err)
	}
}

func TestCatalogStaffingRequiresModelForEnabledRole(t *testing.T) {
	cfg := staffingTestCatalog()
	delete(cfg.RoleAssignments, "fitness_trainer")
	cfg.Staffing.Departments[1].Roles[2].ModelID = ""
	if err := validateStaffingTestCatalog(cfg); err == nil || !strings.Contains(err.Error(), "no model_id") {
		t.Fatalf("expected role model error, got %v", err)
	}
}

func TestCatalogStaffingRejectsConflictingModelAssignment(t *testing.T) {
	cfg := staffingTestCatalog()
	cfg.Models = append(cfg.Models, CatalogModel{ID: "other", ProviderID: "openrouter", Name: "Other", ProviderModelID: "vendor/other"})
	cfg.Staffing.Departments[1].Roles[2].ModelID = "other"
	if err := validateStaffingTestCatalog(cfg); err == nil || !strings.Contains(err.Error(), "conflicts with role_assignments") {
		t.Fatalf("expected conflicting model error, got %v", err)
	}
}

func TestCatalogStaffingRejectsDuplicateDisplayName(t *testing.T) {
	cfg := staffingTestCatalog()
	cfg.Staffing.Departments[1].Roles = append(cfg.Staffing.Departments[1].Roles, CatalogStaffRole{ID: "another_trainer", Name: "Тренер", Enabled: false})
	if err := validateStaffingTestCatalog(cfg); err == nil || !strings.Contains(err.Error(), "duplicate display name") {
		t.Fatalf("expected duplicate display name error, got %v", err)
	}
}

func TestCatalogStaffingRejectsOversizedPrompt(t *testing.T) {
	cfg := staffingTestCatalog()
	cfg.Staffing.Departments[1].Roles[2].Prompt = strings.Repeat("x", 65537)
	if err := validateStaffingTestCatalog(cfg); err == nil || !strings.Contains(err.Error(), "exceeds 65536") {
		t.Fatalf("expected oversized prompt error, got %v", err)
	}
}

func TestCatalogStaffingOptionalForLegacyConfigs(t *testing.T) {
	cfg := staffingTestCatalog()
	cfg.Staffing = CatalogStaffing{}
	if err := validateStaffingTestCatalog(cfg); err != nil {
		t.Fatalf("legacy catalog config rejected: %v", err)
	}
}
