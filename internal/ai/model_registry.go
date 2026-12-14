package ai

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
)

// RoleModelResolver resolves the active model assignment for a role. Provider
// identity and credentials are resolved only through the assigned model.
type RoleModelResolver interface {
	ResolveRoleModel(context.Context, string, Config) (Config, error)
}

// EmbeddingModelResolver resolves the independently configured embedding model.
// The embedding model has its own provider and credentials and is not inferred
// from any conversational role assignment.
type EmbeddingModelResolver interface {
	ResolveEmbeddingModel(context.Context, Config) (Config, string, error)
}

// PostgresModelResolver reads role → model → provider from the catalog created
// by migration 20261213_01_ai_dynamic_role_catalog.sql. API keys are never read
// from PostgreSQL: credential_ref names an environment variable, except for
// the temporary legacy_config bridge used during migration from config.json.
type PostgresModelResolver struct {
	DB        *sql.DB
	LookupEnv func(string) (string, bool)
}

func NewPostgresModelResolver(db *sql.DB) *PostgresModelResolver {
	return &PostgresModelResolver{DB: db, LookupEnv: os.LookupEnv}
}

type modelParameters struct {
	Temperature     *float64 `json:"temperature"`
	MaxOutputTokens *int     `json:"max_output_tokens"`
	MaxTokens       *int     `json:"max_tokens"`
	TimeoutSeconds  *int     `json:"timeout_seconds"`
}

type providerSettings struct {
	Proxy          string            `json:"proxy"`
	TimeoutSeconds *int              `json:"timeout_seconds"`
	Headers        map[string]string `json:"headers"`
}

func (r *PostgresModelResolver) ResolveRoleModel(ctx context.Context, roleID string, fallback Config) (Config, error) {
	if r == nil || r.DB == nil {
		return Config{}, errors.New("LLM model catalog database is unavailable")
	}
	roleID = strings.TrimSpace(roleID)
	if roleID == "" {
		return Config{}, errors.New("role id is required for LLM model resolution")
	}
	const query = `
SELECT p.provider_type, p.base_url, p.credential_ref, p.settings,
       m.provider_model_id, m.parameters
FROM public.ai_role_model_assignments a
JOIN public.ai_roles r ON r.role_id = a.role_id AND r.enabled = TRUE
JOIN public.ai_models m ON m.model_id = a.model_id AND m.enabled = TRUE
JOIN public.ai_providers p ON p.provider_id = m.provider_id AND p.enabled = TRUE
WHERE a.role_id = $1`
	var providerType, baseURL, credentialRef, providerModelID string
	var settingsJSON, parametersJSON []byte
	if err := r.DB.QueryRowContext(ctx, query, roleID).Scan(
		&providerType, &baseURL, &credentialRef, &settingsJSON, &providerModelID, &parametersJSON,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Config{}, fmt.Errorf("role %q has no active LLM model assignment", roleID)
		}
		return Config{}, fmt.Errorf("resolve LLM assignment for role %q: %w", roleID, err)
	}

	providerType = strings.ToLower(strings.TrimSpace(providerType))
	if providerType != "openrouter" && providerType != "openai-compatible" {
		return Config{}, fmt.Errorf("role %q uses unsupported provider type %q", roleID, providerType)
	}
	parsedURL, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsedURL == nil || parsedURL.Host == "" || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") || parsedURL.User != nil {
		return Config{}, fmt.Errorf("role %q has an invalid provider base_url", roleID)
	}
	if parsedURL.Scheme == "http" && !isLoopbackHost(parsedURL.Hostname()) {
		return Config{}, fmt.Errorf("role %q provider base_url must use HTTPS outside localhost", roleID)
	}

	credentialRef = strings.TrimSpace(credentialRef)
	var apiKey string
	if credentialRef == "legacy_config" {
		apiKey = strings.TrimSpace(fallback.APIKey)
	} else {
		if !validCredentialRef(credentialRef) {
			return Config{}, fmt.Errorf("role %q has an invalid credential_ref", roleID)
		}
		lookup := r.LookupEnv
		if lookup == nil {
			lookup = os.LookupEnv
		}
		apiKey, _ = lookup(credentialRef)
		apiKey = strings.TrimSpace(apiKey)
	}
	if apiKey == "" {
		return Config{}, fmt.Errorf("provider credential %q is unavailable for role %q", credentialRef, roleID)
	}

	resolved := fallback
	defaults := DefaultConfig()
	// Catalog-owned provider/model settings must not inherit legacy globals.
	resolved.Temperature = defaults.Temperature
	resolved.MaxOutputTokens = defaults.MaxOutputTokens
	resolved.Timeout = 0
	resolved.TimeoutSeconds = defaults.TimeoutSeconds
	resolved.Proxy = ""
	resolved.ProviderHeaders = nil
	resolved.RequestParameters = nil
	resolved.Provider = providerType
	resolved.BaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	resolved.APIKey = apiKey
	resolved.Model = strings.TrimSpace(providerModelID)
	resolved.Models = []string{resolved.Model}
	resolved.RoleModels = nil
	resolved.Enabled = true

	var settings providerSettings
	if len(settingsJSON) > 0 {
		if err := json.Unmarshal(settingsJSON, &settings); err != nil {
			return Config{}, fmt.Errorf("decode provider settings for role %q: %w", roleID, err)
		}
	}
	if settings.Proxy != "" {
		resolved.Proxy = settings.Proxy
	}
	if settings.TimeoutSeconds != nil && *settings.TimeoutSeconds > 0 {
		resolved.TimeoutSeconds = *settings.TimeoutSeconds
	}
	if len(settings.Headers) > 0 {
		resolved.ProviderHeaders = settings.Headers
	}
	var parameters modelParameters
	if len(parametersJSON) > 0 {
		if err := json.Unmarshal(parametersJSON, &parameters); err != nil {
			return Config{}, fmt.Errorf("decode model parameters for role %q: %w", roleID, err)
		}
	}
	if parameters.Temperature != nil {
		if *parameters.Temperature < 0 || *parameters.Temperature > 2 {
			return Config{}, fmt.Errorf("model temperature for role %q must be between 0 and 2", roleID)
		}
		resolved.Temperature = *parameters.Temperature
	}
	maxOutputTokens := parameters.MaxOutputTokens
	if maxOutputTokens == nil {
		maxOutputTokens = parameters.MaxTokens
	}
	if maxOutputTokens != nil {
		if *maxOutputTokens < 1 || *maxOutputTokens > 8192 {
			return Config{}, fmt.Errorf("model max_output_tokens for role %q must be between 1 and 8192", roleID)
		}
		resolved.MaxOutputTokens = *maxOutputTokens
	}
	if parameters.TimeoutSeconds != nil && *parameters.TimeoutSeconds > 0 {
		resolved.TimeoutSeconds = *parameters.TimeoutSeconds
	}
	// Preserve provider-specific generation options (reasoning, top_p,
	// penalties, response_format, stop, seed, etc.) for the OpenAI-compatible
	// request encoder. Transport-only and normalized keys are excluded.
	var requestParameters map[string]any
	if len(parametersJSON) > 0 {
		if err := json.Unmarshal(parametersJSON, &requestParameters); err != nil {
			return Config{}, fmt.Errorf("decode model request parameters for role %q: %w", roleID, err)
		}
	}
	for _, key := range []string{"temperature", "max_tokens", "max_output_tokens", "timeout_seconds", "model", "messages"} {
		delete(requestParameters, key)
	}
	resolved.RequestParameters = requestParameters
	if resolved.Model == "" {
		return Config{}, fmt.Errorf("role %q resolved an empty provider model id", roleID)
	}
	return resolved, nil
}

// ResolveEmbeddingModel resolves the singleton embedding assignment through
// the same model -> provider chain used by conversational roles.
func (r *PostgresModelResolver) ResolveEmbeddingModel(ctx context.Context, fallback Config) (Config, string, error) {
	if r == nil || r.DB == nil {
		return Config{}, "", errors.New("LLM model catalog database is unavailable")
	}
	const query = `
SELECT p.provider_type, p.base_url, p.credential_ref, p.settings,
       m.provider_model_id
FROM public.ai_embedding_model_assignment e
JOIN public.ai_models m ON m.model_id=e.model_id AND m.enabled=TRUE
JOIN public.ai_providers p ON p.provider_id=m.provider_id AND p.enabled=TRUE
WHERE e.singleton=TRUE`
	var providerType, baseURL, credentialRef, model string
	var settingsJSON []byte
	if err := r.DB.QueryRowContext(ctx, query).Scan(&providerType, &baseURL, &credentialRef, &settingsJSON, &model); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if legacyModel := strings.TrimSpace(fallback.EmbeddingModel); legacyModel != "" {
				return fallback, legacyModel, nil
			}
			return Config{}, "", errors.New("embedding model has no active provider assignment")
		}
		return Config{}, "", fmt.Errorf("resolve embedding model: %w", err)
	}
	providerType = strings.ToLower(strings.TrimSpace(providerType))
	if providerType != "openrouter" && providerType != "openai-compatible" {
		return Config{}, "", fmt.Errorf("embedding model uses unsupported provider type %q", providerType)
	}
	parsedURL, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsedURL == nil || parsedURL.Host == "" || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") || parsedURL.User != nil {
		return Config{}, "", errors.New("embedding provider has an invalid base_url")
	}
	if parsedURL.Scheme == "http" && !isLoopbackHost(parsedURL.Hostname()) {
		return Config{}, "", errors.New("embedding provider base_url must use HTTPS outside localhost")
	}
	credentialRef = strings.TrimSpace(credentialRef)
	var apiKey string
	if credentialRef == "legacy_config" {
		apiKey = strings.TrimSpace(fallback.APIKey)
	} else {
		if !validCredentialRef(credentialRef) {
			return Config{}, "", errors.New("embedding provider has an invalid credential_ref")
		}
		lookup := r.LookupEnv
		if lookup == nil {
			lookup = os.LookupEnv
		}
		apiKey, _ = lookup(credentialRef)
		apiKey = strings.TrimSpace(apiKey)
	}
	if apiKey == "" {
		return Config{}, "", fmt.Errorf("embedding provider credential %q is unavailable", credentialRef)
	}
	resolved := fallback
	defaults := DefaultConfig()
	resolved.Timeout = 0
	resolved.TimeoutSeconds = defaults.TimeoutSeconds
	resolved.Proxy = ""
	resolved.ProviderHeaders = nil
	resolved.RequestParameters = nil
	resolved.Provider = providerType
	resolved.BaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	resolved.APIKey = apiKey
	resolved.Model = strings.TrimSpace(model)
	resolved.Models = []string{resolved.Model}
	resolved.Enabled = true
	var settings providerSettings
	if len(settingsJSON) > 0 {
		if err := json.Unmarshal(settingsJSON, &settings); err != nil {
			return Config{}, "", fmt.Errorf("decode embedding provider settings: %w", err)
		}
	}
	if settings.Proxy != "" {
		resolved.Proxy = settings.Proxy
	}
	if settings.TimeoutSeconds != nil && *settings.TimeoutSeconds > 0 {
		resolved.TimeoutSeconds = *settings.TimeoutSeconds
	}
	resolved.ProviderHeaders = settings.Headers
	if resolved.Model == "" {
		return Config{}, "", errors.New("embedding model resolved an empty provider model id")
	}
	return resolved, resolved.Model, nil
}

var credentialRefPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,127}$`)

func validCredentialRef(value string) bool { return credentialRefPattern.MatchString(value) }

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// SyncLegacyLLMConfig imports the currently configured single-provider setup
// into the catalog once. It deliberately never overwrites an explicit role
// assignment. The secret remains in process memory; PostgreSQL stores only the
// sentinel credential_ref "legacy_config" until an operator replaces it with
// a named environment-variable reference.
func SyncLegacyLLMConfig(ctx context.Context, db *sql.DB, cfg Config) error {
	if db == nil || !cfg.Enabled || strings.TrimSpace(cfg.APIKey) == "" {
		return nil
	}
	providerType := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if providerType != "openrouter" && providerType != "openai-compatible" {
		return fmt.Errorf("cannot bootstrap unsupported legacy provider %q", providerType)
	}
	models := cfg.ModelList()
	seenModels := make(map[string]bool, len(models))
	for _, model := range models {
		seenModels[strings.TrimSpace(model)] = true
	}
	roleIDs := make([]string, 0, len(cfg.RoleModels))
	for roleID := range cfg.RoleModels {
		roleIDs = append(roleIDs, roleID)
	}
	sort.Strings(roleIDs)
	for _, roleID := range roleIDs {
		for _, model := range cfg.RoleModels[roleID] {
			model = strings.TrimSpace(model)
			if model != "" && !seenModels[model] {
				models = append(models, model)
				seenModels[model] = true
			}
		}
	}
	if len(models) == 0 {
		return nil
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		if providerType == "openrouter" {
			baseURL = "https://openrouter.ai/api/v1"
		} else {
			baseURL = "https://api.openai.com/v1"
		}
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
		return errors.New("legacy LLM base_url is invalid")
	}
	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return errors.New("legacy LLM base_url must use HTTPS outside localhost")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin legacy LLM catalog bootstrap: %w", err)
	}
	defer tx.Rollback()
	providerID := "legacy_" + providerType
	if _, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_providers(provider_id,name,provider_type,base_url,credential_ref,enabled)
VALUES($1,$2,$3,$4,'legacy_config',TRUE)
ON CONFLICT(provider_id) DO NOTHING`, providerID, "Legacy "+providerType, providerType, strings.TrimRight(baseURL, "/")); err != nil {
		return fmt.Errorf("register legacy LLM provider: %w", err)
	}

	modelIDs := make(map[string]string, len(models))
	for _, model := range models {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		digest := sha256.Sum256([]byte(providerID + "\x00" + model))
		modelID := "legacy_" + hex.EncodeToString(digest[:10])
		if _, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_models(model_id,provider_id,name,provider_model_id,enabled)
VALUES($1,$2,$3,$4,TRUE)
ON CONFLICT(model_id) DO NOTHING`, modelID, providerID, model, model); err != nil {
			return fmt.Errorf("register legacy LLM model %q: %w", model, err)
		}
		modelIDs[model] = modelID
	}
	// Bootstrap every enabled role in the database catalog. Do not maintain a
	// second hard-coded role list here: roles are data and may be added at runtime.
	roleRows, err := tx.QueryContext(ctx, `SELECT role_id FROM public.ai_roles WHERE enabled=TRUE ORDER BY role_id`)
	if err != nil {
		return fmt.Errorf("load enabled roles for legacy LLM bootstrap: %w", err)
	}
	var roles []string
	for roleRows.Next() {
		var roleID string
		if err := roleRows.Scan(&roleID); err != nil {
			roleRows.Close()
			return fmt.Errorf("read enabled role for legacy LLM bootstrap: %w", err)
		}
		roles = append(roles, roleID)
	}
	if err := roleRows.Err(); err != nil {
		roleRows.Close()
		return fmt.Errorf("iterate enabled roles for legacy LLM bootstrap: %w", err)
	}
	roleRows.Close()
	for _, roleID := range roles {
		selected := strings.TrimSpace(models[0])
		if configured := cfg.RoleModels[roleID]; len(configured) > 0 && strings.TrimSpace(configured[0]) != "" {
			selected = strings.TrimSpace(configured[0])
		}
		modelID, ok := modelIDs[selected]
		if !ok {
			digest := sha256.Sum256([]byte(providerID + "\x00" + selected))
			modelID = "legacy_" + hex.EncodeToString(digest[:10])
			if _, err = tx.ExecContext(ctx, `
INSERT INTO public.ai_models(model_id,provider_id,name,provider_model_id,enabled)
VALUES($1,$2,$3,$4,TRUE)
ON CONFLICT(model_id) DO NOTHING`, modelID, providerID, selected, selected); err != nil {
				return fmt.Errorf("register legacy role model %q: %w", selected, err)
			}
			modelIDs[selected] = modelID
		}
		if _, err = tx.ExecContext(ctx, `
WITH inserted AS (
    INSERT INTO public.ai_role_model_assignments(role_id,model_id,assigned_by)
    SELECT $1,$2,'legacy-config-bootstrap'
    WHERE EXISTS (SELECT 1 FROM public.ai_roles WHERE role_id=$1 AND enabled=TRUE)
    ON CONFLICT(role_id) DO NOTHING
    RETURNING role_id, model_id
)
INSERT INTO public.ai_role_events(role_id,event_type,actor_id,details)
SELECT role_id,'model_assigned','system',jsonb_build_object('model_id',model_id,'source','legacy-config-bootstrap')
FROM inserted`, roleID, modelID); err != nil {
			return fmt.Errorf("assign legacy model to role %q: %w", roleID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit legacy LLM catalog bootstrap: %w", err)
	}
	return nil
}
