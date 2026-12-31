package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
)

type staffingE2EProvider struct {
	config   Config
	messages []Message
}

func (p *staffingE2EProvider) Chat(_ context.Context, cfg Config, messages []Message) (string, error) {
	p.config = cfg
	p.messages = append([]Message(nil), messages...)
	return "Выполнено обычное интеллектуальное поручение.", nil
}

// TestStaffingDynamicRoleRuntimePostgresE2E verifies the Stage 8 staffing path
// against PostgreSQL: config sync -> role catalog -> model resolver -> ordinary
// chat context. It also builds the corresponding Organization Graph projection
// and proves that registration did not create Policy/connector permissions.
// Use only an isolated SISFLOW_TEST_DATABASE_URL database.
func TestStaffingDynamicRoleRuntimePostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run dynamic staffing role PostgreSQL E2E")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	var suffix string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&suffix); err != nil {
		t.Fatalf("generate isolated role suffix: %v", err)
	}
	providerID := "stage84p_" + suffix[:12]
	modelID := "stage84m_" + suffix[:12]
	headRoleID := "stage84_head_" + suffix[:12]
	roleID := "stage84_specialist_" + suffix[:12]
	departmentID := "stage84_dept_" + suffix[:12]
	roleName := "Stage 8.4 Specialist " + suffix[:8]
	headName := "Stage 8.4 Test Head " + suffix[:8]

	// Remove only rows carrying this test's unique IDs. Events and assignments
	// are removed before their referenced catalog rows.
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM public.ai_role_events WHERE role_id IN ($1,$2)`, headRoleID, roleID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM public.ai_role_connector_assignments WHERE role_id IN ($1,$2)`, headRoleID, roleID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM public.ai_role_model_assignments WHERE role_id IN ($1,$2)`, headRoleID, roleID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM public.ai_roles WHERE role_id IN ($1,$2)`, headRoleID, roleID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM public.ai_models WHERE model_id=$1`, modelID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM public.ai_providers WHERE provider_id=$1`, providerID)
	})

	enabled := true
	prompt := "Ты — специалист Stage 8.4. Выполняй обычные интеллектуальные поручения в рамках переданного контекста. Не заявляй о системных действиях, которые не выполнял."
	cfg := CatalogConfig{
		Providers: []CatalogProvider{{
			ID: providerID, Name: "Stage 8.4 test provider", Type: "openrouter",
			BaseURL: "https://example.invalid/v1", CredentialRef: "STAGE84_TEST_KEY", Enabled: &enabled,
		}},
		Models: []CatalogModel{{
			ID: modelID, ProviderID: providerID, Name: "Stage 8.4 test model",
			ProviderModelID: "vendor/stage84-test-model", Enabled: &enabled,
		}},
		RoleAssignments: map[string]string{headRoleID: modelID, roleID: modelID},
		Staffing: CatalogStaffing{Departments: []CatalogDepartment{{
			ID: departmentID, Name: "Stage 8.4 test department", HeadRoleID: headRoleID,
			Roles: []CatalogStaffRole{
				{ID: headRoleID, Name: headName, Enabled: true, ModelID: modelID, Prompt: "Руководитель тестового отдела."},
				{ID: roleID, Name: roleName, Enabled: true, ModelID: modelID, Prompt: prompt},
			},
		}}},
	}
	lookup := func(key string) (string, bool) { return "stage84-test-secret", key == "STAGE84_TEST_KEY" }
	if err := SyncCatalogConfig(ctx, db, cfg, lookup); err != nil {
		t.Fatalf("sync staffing catalog: %v", err)
	}

	role, err := NewPostgresRoleCatalog(db).ResolveRole(ctx, roleID, "")
	if err != nil {
		t.Fatalf("resolve newly registered role: %v", err)
	}
	if role.ID != Role(roleID) || role.Title != roleName || role.ChatInstructions != prompt || role.Authority != "role" {
		t.Fatalf("unexpected dynamically resolved role context: %#v", role)
	}

	resolvedModel, err := (&PostgresModelResolver{DB: db, LookupEnv: lookup}).ResolveRoleModel(ctx, roleID, DefaultConfig())
	if err != nil {
		t.Fatalf("resolve dynamically assigned model: %v", err)
	}
	if resolvedModel.Model != "vendor/stage84-test-model" || resolvedModel.Provider != "openrouter" || resolvedModel.APIKey != "stage84-test-secret" {
		t.Fatalf("unexpected resolved model configuration: provider=%q model=%q", resolvedModel.Provider, resolvedModel.Model)
	}

	chatPrompt, err := NewPromptStore("").ChatRoleContext(role)
	if err != nil {
		t.Fatalf("build ordinary chat prompt for dynamic role: %v", err)
	}
	if !strings.Contains(chatPrompt, prompt) {
		t.Fatalf("dynamic role instructions are missing from ordinary chat prompt: %q", chatPrompt)
	}

	// Exercise the real Service role-routing path with a deterministic provider.
	// This verifies that an arbitrary newly configured role can execute an
	// ordinary model-backed task without requiring an external API credential.
	provider := &staffingE2EProvider{}
	service := NewServiceWithModelResolver(Config{Enabled: true}, provider, &PostgresModelResolver{DB: db, LookupEnv: lookup})
	answer, usedModel, err := service.ChatWithModelForRole(ctx, Role(roleID), []Message{
		{Role: "system", Content: chatPrompt},
		{Role: "user", Content: "Составь краткий план выполнения поручения."},
	})
	if err != nil {
		t.Fatalf("execute ordinary task through dynamic role runtime: %v", err)
	}
	if answer != "Выполнено обычное интеллектуальное поручение." || usedModel != "vendor/stage84-test-model" {
		t.Fatalf("unexpected dynamic role task result: answer=%q model=%q", answer, usedModel)
	}
	if provider.config.Model != "vendor/stage84-test-model" || len(provider.messages) != 2 {
		t.Fatalf("dynamic role runtime did not route the configured model and task: config=%#v messages=%#v", provider.config, provider.messages)
	}

	var permissions []byte
	if err := db.QueryRowContext(ctx, `SELECT permissions FROM public.ai_roles WHERE role_id=$1`, roleID).Scan(&permissions); err != nil {
		t.Fatalf("read dynamic role legacy permissions: %v", err)
	}
	var permissionItems []any
	if err := json.Unmarshal(permissions, &permissionItems); err != nil {
		t.Fatalf("decode dynamic role permissions: %v", err)
	}
	if len(permissionItems) != 0 {
		t.Fatalf("new role unexpectedly received legacy permissions: %s", permissions)
	}
	var connectorGrants int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.ai_role_connector_assignments WHERE role_id=$1`, roleID).Scan(&connectorGrants); err != nil {
		t.Fatalf("count dynamic role connector assignments: %v", err)
	}
	if connectorGrants != 0 {
		t.Fatalf("new role unexpectedly received %d connector assignments", connectorGrants)
	}
	if fallback := NewRoleEngine().Resolve(roleID, ""); fallback.Authority != "role" {
		t.Fatalf("dynamic fallback role acquired unexpected authority %q", fallback.Authority)
	}

	// Organization Graph is a separate projection. Give the synthetic test
	// department an existing head identity, then let staffing add the specialist.
	graphBytes, err := os.ReadFile("../../governance/examples/v1/organization-v8.example.json")
	if err != nil {
		t.Fatalf("read Organization Graph v8 fixture: %v", err)
	}
	var base governance.OrganizationGraph
	if err := json.Unmarshal(graphBytes, &base); err != nil {
		t.Fatalf("decode Organization Graph v8 fixture: %v", err)
	}
	headParticipantID := strings.ReplaceAll(headRoleID, "_", "-")
	base.Participants = append(base.Participants, governance.Participant{ID: headParticipantID, Kind: "agent", DisplayName: headName, Status: "active"})
	base.Roles = append(base.Roles, governance.Role{ID: headRoleID, Name: headName, AuthorityLevel: 60})
	base.RoleAssignments = append(base.RoleAssignments, governance.RoleAssignment{
		ID: headParticipantID + "-role-assignment", ParticipantID: headParticipantID, RoleID: headRoleID, Status: "active",
	})
	generated, err := BuildStaffingOrganizationGraph(base, cfg.Staffing, base.Version+1)
	if err != nil {
		t.Fatalf("build Organization Graph from staffing: %v", err)
	}
	newParticipantID := strings.ReplaceAll(roleID, "_", "-")
	foundMember := false
	for _, department := range generated.Departments {
		if department.ID != departmentID {
			continue
		}
		for _, memberID := range department.MemberParticipantIDs {
			if memberID == newParticipantID {
				foundMember = true
			}
		}
	}
	if !foundMember {
		t.Fatalf("new role participant %q was not added to generated department %q", newParticipantID, departmentID)
	}
	for _, assignment := range generated.RoleAssignments {
		if assignment.RoleID == roleID && assignment.ParticipantID == newParticipantID && assignment.Status == "active" {
			return
		}
	}
	t.Fatalf("generated Organization Graph has no active role assignment for %q", roleID)
}
