package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// CatalogConfig is the declarative, config-file source for the provider/model
// catalog. Secrets are referenced by environment-variable name only.
type CatalogConfig struct {
	Providers        []CatalogProvider `json:"providers"`
	Models           []CatalogModel    `json:"models"`
	RoleAssignments  map[string]string `json:"role_assignments"`
	EmbeddingModelID string            `json:"embedding_model_id,omitempty"`
	Staffing         CatalogStaffing   `json:"staffing,omitempty"`
}

type CatalogProvider struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Type          string         `json:"type"`
	BaseURL       string         `json:"base_url"`
	CredentialRef string         `json:"credential_ref"`
	Settings      map[string]any `json:"settings,omitempty"`
	Enabled       *bool          `json:"enabled,omitempty"`
}

type CatalogModel struct {
	ID              string         `json:"id"`
	ProviderID      string         `json:"provider_id"`
	Name            string         `json:"name"`
	ProviderModelID string         `json:"provider_model_id"`
	Parameters      map[string]any `json:"parameters,omitempty"`
	Enabled         *bool          `json:"enabled,omitempty"`
}

// CatalogStaffing is the declarative department roster. It describes the
// department hierarchy and AI role runtime configuration; it does not grant
// Governance permissions. Those remain exclusively in Policy Registry.
type CatalogStaffing struct {
	Departments []CatalogDepartment `json:"departments"`
}

type CatalogDepartment struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	HeadRoleID string             `json:"head_role_id"`
	Roles      []CatalogStaffRole `json:"roles"`
}

type CatalogStaffRole struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	ModelID string `json:"model_id,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
}

var catalogIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

func validCatalogID(value string, max int) bool {
	return len(value) <= max && catalogIDPattern.MatchString(value)
}

// ai_roles.role_id has a stricter PostgreSQL contract than provider/model IDs.
func validAIRoleCatalogID(value string) bool {
	if len(value) == 0 || len(value) > 64 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

func aiRoleDisplayName(roleID string) string {
	parts := strings.Split(roleID, "_")
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

func catalogEnabled(v *bool) bool { return v == nil || *v }

// Validate checks the entire declarative catalog before any database changes.
func (c CatalogConfig) Validate(lookupEnv func(string) (string, bool)) error {
	if len(c.Providers) == 0 {
		return errors.New("llm.catalog.providers must contain at least one provider")
	}
	if len(c.Models) == 0 {
		return errors.New("llm.catalog.models must contain at least one model")
	}
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	providers := make(map[string]CatalogProvider, len(c.Providers))
	for _, p := range c.Providers {
		p.ID = strings.TrimSpace(p.ID)
		if !validCatalogID(p.ID, 64) {
			return fmt.Errorf("invalid LLM provider id %q", p.ID)
		}
		if _, exists := providers[p.ID]; exists {
			return fmt.Errorf("duplicate LLM provider id %q", p.ID)
		}
		if strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("provider %q has an empty name", p.ID)
		}
		providerType := strings.ToLower(strings.TrimSpace(p.Type))
		if providerType != "openrouter" && providerType != "openai-compatible" {
			return fmt.Errorf("provider %q has unsupported type %q", p.ID, p.Type)
		}
		parsed, err := url.Parse(strings.TrimSpace(p.BaseURL))
		if err != nil || parsed == nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
			return fmt.Errorf("provider %q has invalid base_url", p.ID)
		}
		if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
			return fmt.Errorf("provider %q must use HTTPS outside localhost", p.ID)
		}
		ref := strings.TrimSpace(p.CredentialRef)
		if !validCredentialRef(ref) {
			return fmt.Errorf("provider %q has invalid credential_ref", p.ID)
		}
		if catalogEnabled(p.Enabled) {
			if secret, ok := lookupEnv(ref); !ok || strings.TrimSpace(secret) == "" {
				return fmt.Errorf("provider %q credential environment variable %s is not set", p.ID, ref)
			}
		}
		providers[p.ID] = p
	}
	models := make(map[string]CatalogModel, len(c.Models))
	for _, m := range c.Models {
		m.ID = strings.TrimSpace(m.ID)
		if !validCatalogID(m.ID, 96) {
			return fmt.Errorf("invalid LLM model id %q", m.ID)
		}
		if _, exists := models[m.ID]; exists {
			return fmt.Errorf("duplicate LLM model id %q", m.ID)
		}
		provider, ok := providers[strings.TrimSpace(m.ProviderID)]
		if !ok {
			return fmt.Errorf("model %q references unknown provider %q", m.ID, m.ProviderID)
		}
		if catalogEnabled(m.Enabled) && !catalogEnabled(provider.Enabled) {
			return fmt.Errorf("enabled model %q references disabled provider %q", m.ID, provider.ID)
		}
		if strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.ProviderModelID) == "" {
			return fmt.Errorf("model %q requires name and provider_model_id", m.ID)
		}
		models[m.ID] = m
	}
	if embeddingID := strings.TrimSpace(c.EmbeddingModelID); embeddingID != "" {
		model, ok := models[embeddingID]
		if !ok {
			return fmt.Errorf("llm.catalog.embedding_model_id references unknown model %q", embeddingID)
		}
		if !catalogEnabled(model.Enabled) {
			return fmt.Errorf("embedding assignment references disabled model %q", embeddingID)
		}
	}
	for roleID, modelID := range c.RoleAssignments {
		roleID, modelID = strings.TrimSpace(roleID), strings.TrimSpace(modelID)
		if !validAIRoleCatalogID(roleID) {
			return fmt.Errorf("invalid AI role id %q in llm.catalog.role_assignments; expected lowercase letters, digits and underscores", roleID)
		}
		model, ok := models[modelID]
		if !ok {
			return fmt.Errorf("role %q references unknown model %q", roleID, modelID)
		}
		if !catalogEnabled(model.Enabled) {
			return fmt.Errorf("role %q is assigned to disabled model %q", roleID, modelID)
		}
	}
	if err := c.Staffing.Validate(models, c.RoleAssignments); err != nil {
		return fmt.Errorf("validate LLM staffing config: %w", err)
	}
	return nil
}

// Validate enforces a unique, internally consistent department roster. An
// empty roster is accepted for backward compatibility with existing configs.
func (s CatalogStaffing) Validate(models map[string]CatalogModel, roleAssignments map[string]string) error {
	if len(s.Departments) == 0 {
		return nil
	}
	departments := make(map[string]struct{}, len(s.Departments))
	roleDepartments := make(map[string]string)
	roleNames := make(map[string]string)
	for _, department := range s.Departments {
		departmentID := strings.TrimSpace(department.ID)
		if !validCatalogID(departmentID, 64) {
			return fmt.Errorf("invalid department id %q", department.ID)
		}
		if _, exists := departments[departmentID]; exists {
			return fmt.Errorf("duplicate department id %q", departmentID)
		}
		departments[departmentID] = struct{}{}
		if strings.TrimSpace(department.Name) == "" {
			return fmt.Errorf("department %q has an empty name", departmentID)
		}
		headRoleID := strings.TrimSpace(department.HeadRoleID)
		if !validAIRoleCatalogID(headRoleID) {
			return fmt.Errorf("department %q has invalid head role id %q", departmentID, department.HeadRoleID)
		}
		if len(department.Roles) == 0 {
			return fmt.Errorf("department %q must declare its head role in roles", departmentID)
		}
		foundHead := false
		for _, role := range department.Roles {
			roleID := strings.TrimSpace(role.ID)
			if !validAIRoleCatalogID(roleID) {
				return fmt.Errorf("department %q has invalid AI role id %q", departmentID, role.ID)
			}
			if previousDepartment, exists := roleDepartments[roleID]; exists {
				return fmt.Errorf("AI role %q is declared in multiple departments %q and %q", roleID, previousDepartment, departmentID)
			}
			name := strings.TrimSpace(role.Name)
			if name == "" {
				return fmt.Errorf("AI role %q in department %q has an empty name", roleID, departmentID)
			}
			if previousRole, exists := roleNames[strings.ToLower(name)]; exists && previousRole != roleID {
				return fmt.Errorf("AI roles %q and %q have duplicate display name %q", previousRole, roleID, name)
			}
			roleDepartments[roleID] = departmentID
			roleNames[strings.ToLower(name)] = roleID
			foundHead = foundHead || roleID == headRoleID

			modelID := strings.TrimSpace(role.ModelID)
			assignedModelID := strings.TrimSpace(roleAssignments[roleID])
			if modelID != "" && assignedModelID != "" && modelID != assignedModelID {
				return fmt.Errorf("staff role %q model_id %q conflicts with role_assignments model %q", roleID, modelID, assignedModelID)
			}
			if modelID == "" {
				modelID = assignedModelID
			}
			if role.Enabled {
				if modelID == "" {
					return fmt.Errorf("enabled staff role %q in department %q has no model_id or role_assignments mapping", roleID, departmentID)
				}
				model, exists := models[modelID]
				if !exists {
					return fmt.Errorf("staff role %q references unknown model %q", roleID, modelID)
				}
				if !catalogEnabled(model.Enabled) {
					return fmt.Errorf("staff role %q references disabled model %q", roleID, modelID)
				}
			}
			if len(role.Prompt) > 65536 {
				return fmt.Errorf("staff role %q prompt exceeds 65536 bytes", roleID)
			}
		}
		if !foundHead {
			return fmt.Errorf("department %q head role %q is not included in its roles", departmentID, headRoleID)
		}
	}
	return nil
}

// syncStaffingRole synchronizes one role declared by the staffing roster.
// Existing Governance instructions and permissions are deliberately untouched.
func syncStaffingRole(ctx context.Context, tx *sql.Tx, roleID, name string, enabled bool, prompt string) error {
	var currentName, currentPrompt string
	var currentEnabled bool
	err := tx.QueryRowContext(ctx, `
SELECT name, enabled, chat_instructions
FROM public.ai_roles WHERE role_id=$1 FOR UPDATE`, roleID).Scan(&currentName, &currentEnabled, &currentPrompt)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_roles(role_id,name,description,permissions,is_system,enabled,chat_instructions)
VALUES($1,$2,$3,'[]'::jsonb,FALSE,$4,$5)`, roleID, name, "Роль «"+name+"» в SisFlow.", enabled, prompt)
		if err != nil {
			return fmt.Errorf("create role: %w", err)
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_role_events(role_id,event_type,actor_id,details)
VALUES($1,'created','config',jsonb_build_object('source','llm.catalog.staffing','enabled',$2::boolean))`, roleID, enabled)
		if err != nil {
			return fmt.Errorf("record role creation: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read role: %w", err)
	}
	newPrompt := currentPrompt
	if prompt != "" {
		newPrompt = prompt
	}
	if currentName == name && currentEnabled == enabled && currentPrompt == newPrompt {
		return nil
	}
	_, err = tx.ExecContext(ctx, `
UPDATE public.ai_roles
SET name=$2, enabled=$3, chat_instructions=$4,
    description=CASE WHEN btrim(description)='' THEN $5 ELSE description END, updated_at=now()
WHERE role_id=$1`, roleID, name, enabled, newPrompt, "Роль «"+name+"» в SisFlow.")
	if err != nil {
		return fmt.Errorf("update role: %w", err)
	}
	eventType := "updated"
	if currentEnabled != enabled {
		if enabled {
			eventType = "enabled"
		} else {
			eventType = "disabled"
		}
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_role_events(role_id,event_type,actor_id,details)
VALUES($1,$2,'config',jsonb_build_object('source','llm.catalog.staffing','name',$3::text,'enabled',$4::boolean,'prompt_changed',$5::boolean))`, roleID, eventType, name, enabled, currentPrompt != newPrompt)
	if err != nil {
		return fmt.Errorf("record role update: %w", err)
	}
	return nil
}

// SyncCatalogConfig idempotently applies config-declared providers, models and
// role assignments. Config owns IDs present in this section; rows omitted from
// config are not deleted. UI-created rows should use IDs not declared here.
func SyncCatalogConfig(ctx context.Context, db *sql.DB, cfg CatalogConfig, lookupEnv func(string) (string, bool)) error {
	if db == nil {
		return errors.New("LLM catalog database is unavailable")
	}
	if err := cfg.Validate(lookupEnv); err != nil {
		return fmt.Errorf("validate LLM catalog config: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin LLM catalog config sync: %w", err)
	}
	defer tx.Rollback()
	for _, p := range cfg.Providers {
		settingsMap := p.Settings
		if settingsMap == nil {
			settingsMap = map[string]any{}
		}
		settings, err := json.Marshal(settingsMap)
		if err != nil {
			return fmt.Errorf("encode provider %q settings: %w", p.ID, err)
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_providers(provider_id,name,provider_type,base_url,credential_ref,settings,enabled,managed_by_config)
VALUES($1,$2,$3,$4,$5,$6::jsonb,$7,TRUE)
ON CONFLICT(provider_id) DO UPDATE SET name=EXCLUDED.name, provider_type=EXCLUDED.provider_type,
 base_url=EXCLUDED.base_url, credential_ref=EXCLUDED.credential_ref, settings=EXCLUDED.settings,
 enabled=EXCLUDED.enabled, managed_by_config=TRUE, updated_at=now()`,
			strings.TrimSpace(p.ID), strings.TrimSpace(p.Name), strings.ToLower(strings.TrimSpace(p.Type)), strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"), strings.TrimSpace(p.CredentialRef), string(settings), catalogEnabled(p.Enabled))
		if err != nil {
			return fmt.Errorf("sync provider %q: %w", p.ID, err)
		}
	}
	for _, m := range cfg.Models {
		parametersMap := m.Parameters
		if parametersMap == nil {
			parametersMap = map[string]any{}
		}
		parameters, err := json.Marshal(parametersMap)
		if err != nil {
			return fmt.Errorf("encode model %q parameters: %w", m.ID, err)
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_models(model_id,provider_id,name,provider_model_id,parameters,enabled,managed_by_config)
VALUES($1,$2,$3,$4,$5::jsonb,$6,TRUE)
ON CONFLICT(model_id) DO UPDATE SET provider_id=EXCLUDED.provider_id, name=EXCLUDED.name,
 provider_model_id=EXCLUDED.provider_model_id, parameters=EXCLUDED.parameters,
 enabled=EXCLUDED.enabled, managed_by_config=TRUE, updated_at=now()`,
			strings.TrimSpace(m.ID), strings.TrimSpace(m.ProviderID), strings.TrimSpace(m.Name), strings.TrimSpace(m.ProviderModelID), string(parameters), catalogEnabled(m.Enabled))
		if err != nil {
			return fmt.Errorf("sync model %q: %w", m.ID, err)
		}
	}
	if embeddingID := strings.TrimSpace(cfg.EmbeddingModelID); embeddingID != "" {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO public.ai_embedding_model_assignment(singleton,model_id,assigned_by)
VALUES(TRUE,$1,'config')
ON CONFLICT(singleton) DO UPDATE SET model_id=EXCLUDED.model_id,
 assigned_by='config', updated_at=now()
WHERE public.ai_embedding_model_assignment.model_id IS DISTINCT FROM EXCLUDED.model_id`, embeddingID); err != nil {
			return fmt.Errorf("sync embedding model assignment %q: %w", embeddingID, err)
		}
	}
	for roleID, modelID := range cfg.RoleAssignments {
		roleID = strings.TrimSpace(roleID)
		// The config declares the runtime role/model mapping. Ensure the AI
		// runtime catalog has a row for every configured role, but never
		// overwrite an existing role prompt, description or lifecycle state.
		_, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_roles(role_id,name,description,permissions,is_system,enabled)
VALUES($1,$2,'','[]'::jsonb,FALSE,TRUE)
ON CONFLICT(role_id) DO NOTHING`, roleID, aiRoleDisplayName(roleID))
		if err != nil {
			return fmt.Errorf("ensure configured AI role %q exists in runtime catalog: %w", roleID, err)
		}
		_, err = tx.ExecContext(ctx, `
WITH changed AS (
 INSERT INTO public.ai_role_model_assignments AS current(role_id,model_id,assigned_by,managed_by_config)
 VALUES($1,$2,'config',TRUE)
 ON CONFLICT(role_id) DO UPDATE SET model_id=EXCLUDED.model_id, assigned_by='config',
  managed_by_config=TRUE, updated_at=now()
 WHERE current.model_id IS DISTINCT FROM EXCLUDED.model_id
    OR current.managed_by_config IS DISTINCT FROM TRUE
 RETURNING role_id, model_id
)
INSERT INTO public.ai_role_events(role_id,event_type,actor_id,details)
SELECT role_id,'model_assigned','config',jsonb_build_object('model_id',model_id,'source','llm.catalog')
FROM changed`, strings.TrimSpace(roleID), strings.TrimSpace(modelID))
		if err != nil {
			return fmt.Errorf("sync model assignment for role %q: %w", roleID, err)
		}
	}
	// Staffing is the declarative source for department role identities.
	// Register roles in the existing runtime catalog; this does not create
	// Governance permissions or connector assignments.
	for _, department := range cfg.Staffing.Departments {
		for _, staffRole := range department.Roles {
			roleID := strings.TrimSpace(staffRole.ID)
			modelID := strings.TrimSpace(staffRole.ModelID)
			if modelID == "" {
				modelID = strings.TrimSpace(cfg.RoleAssignments[roleID])
			}
			if err := syncStaffingRole(ctx, tx, roleID, strings.TrimSpace(staffRole.Name), staffRole.Enabled, strings.TrimSpace(staffRole.Prompt)); err != nil {
				return fmt.Errorf("sync staffing role %q in department %q: %w", roleID, department.ID, err)
			}
			if modelID != "" {
				if _, err := tx.ExecContext(ctx, `
WITH changed AS (
 INSERT INTO public.ai_role_model_assignments AS current(role_id,model_id,assigned_by,managed_by_config)
 VALUES($1,$2,'config',TRUE)
 ON CONFLICT(role_id) DO UPDATE SET model_id=EXCLUDED.model_id, assigned_by='config',
  managed_by_config=TRUE, updated_at=now()
 WHERE current.model_id IS DISTINCT FROM EXCLUDED.model_id
    OR current.managed_by_config IS DISTINCT FROM TRUE
 RETURNING role_id, model_id
)
INSERT INTO public.ai_role_events(role_id,event_type,actor_id,details)
SELECT role_id,'model_assigned','config',jsonb_build_object('model_id',model_id,'source','llm.catalog.staffing')
FROM changed`, roleID, modelID); err != nil {
					return fmt.Errorf("sync staffing model assignment for role %q: %w", roleID, err)
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit LLM catalog config sync: %w", err)
	}
	return nil
}
