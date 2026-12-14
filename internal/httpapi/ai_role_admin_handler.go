package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

type AIRoleAdminHandler struct{ DB *sql.DB }

type roleAdminPayload struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Permissions  json.RawMessage `json:"permissions"`
	Enabled      *bool           `json:"enabled,omitempty"`
	IsUserFacing *bool           `json:"is_user_facing,omitempty"`
}

var roleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
var catalogIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,95}$`)
var credentialRefPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,127}$`)

func (h *AIRoleAdminHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.DB == nil {
		writeAIError(w, http.StatusServiceUnavailable, "AI catalog database is unavailable")
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/admin/"), "/")
	switch {
	case path == "roles":
		h.roles(w, r)
	case strings.HasPrefix(path, "roles/") && strings.HasSuffix(path, "/model"):
		h.roleModel(w, r)
	case strings.HasPrefix(path, "roles/") && strings.Contains(path, "/connectors"):
		h.roleConnector(w, r)
	case strings.HasPrefix(path, "roles/"):
		h.role(w, r, strings.TrimPrefix(path, "roles/"))
	case path == "providers":
		h.providers(w, r)
	case path == "models":
		h.models(w, r)
	case path == "connectors":
		h.connectors(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *AIRoleAdminHandler) roles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := h.DB.QueryContext(r.Context(), `SELECT role_id,name,description,permissions,is_system,enabled,is_user_facing,created_at,updated_at FROM public.ai_roles ORDER BY is_system DESC,lower(name)`)
		if err != nil {
			writeAIError(w, 500, "failed to list roles")
			return
		}
		defer rows.Close()
		out := make([]map[string]any, 0)
		for rows.Next() {
			var id, name, desc string
			var perms []byte
			var system, enabled, userFacing bool
			var created, updated any
			if err := rows.Scan(&id, &name, &desc, &perms, &system, &enabled, &userFacing, &created, &updated); err != nil {
				writeAIError(w, 500, "failed to read roles")
				return
			}
			out = append(out, map[string]any{"id": id, "name": name, "description": desc, "permissions": json.RawMessage(perms), "is_system": system, "enabled": enabled, "is_user_facing": userFacing, "created_at": created, "updated_at": updated})
		}
		if err := rows.Err(); err != nil {
			writeAIError(w, 500, "failed to read roles")
			return
		}
		writeJSON(w, 200, map[string]any{"roles": out})
	case http.MethodPost:
		var p roleAdminPayload
		if !decodeSingleJSON(r, &p) {
			writeAIError(w, 400, "invalid JSON")
			return
		}
		p.ID = strings.ToLower(strings.TrimSpace(p.ID))
		p.Name = strings.TrimSpace(p.Name)
		if !roleIDPattern.MatchString(p.ID) || p.Name == "" || len(p.Name) > 120 || !validPermissionArray(p.Permissions) {
			writeAIError(w, 400, "id, name and a JSON permissions array are required")
			return
		}
		_, err := h.DB.ExecContext(r.Context(), `INSERT INTO public.ai_roles(role_id,name,description,permissions) VALUES($1,$2,$3,$4::jsonb)`, p.ID, p.Name, p.Description, string(p.Permissions))
		if err != nil {
			writeAIError(w, 409, "role could not be created: check unique id/name and catalog constraints")
			return
		}
		h.roleEvent(r, p.ID, "created", map[string]any{"name": p.Name})
		writeJSON(w, 201, map[string]any{"ok": true, "id": p.ID})
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (h *AIRoleAdminHandler) role(w http.ResponseWriter, r *http.Request, id string) {
	id = strings.Trim(id, "/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodPut:
		var p roleAdminPayload
		if !decodeSingleJSON(r, &p) {
			writeAIError(w, 400, "invalid JSON")
			return
		}
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" || len(p.Name) > 120 || !validPermissionArray(p.Permissions) {
			writeAIError(w, 400, "name and a JSON permissions array are required")
			return
		}
		res, err := h.DB.ExecContext(r.Context(), `UPDATE public.ai_roles SET name=$2,description=$3,permissions=$4::jsonb,enabled=COALESCE($5,enabled),is_user_facing=COALESCE($6,is_user_facing),updated_at=now() WHERE role_id=$1`, id, p.Name, p.Description, string(p.Permissions), p.Enabled, p.IsUserFacing)
		if err != nil {
			writeAIError(w, 409, "role could not be updated")
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			writeAIError(w, 404, "role not found")
			return
		}
		h.roleEvent(r, id, "updated", map[string]any{"name": p.Name})
		writeJSON(w, 200, map[string]any{"ok": true})
	case http.MethodDelete:
		var system bool
		err := h.DB.QueryRowContext(r.Context(), `SELECT is_system FROM public.ai_roles WHERE role_id=$1`, id).Scan(&system)
		if errors.Is(err, sql.ErrNoRows) {
			writeAIError(w, 404, "role not found")
			return
		}
		if err != nil {
			writeAIError(w, 500, "failed to read role")
			return
		}
		if system {
			writeAIError(w, 409, "system roles cannot be deleted; disable them instead")
			return
		}
		_, err = h.DB.ExecContext(r.Context(), `UPDATE public.ai_roles SET enabled=false,updated_at=now() WHERE role_id=$1`, id)
		if err != nil {
			writeAIError(w, 409, "role cannot be disabled while referenced")
			return
		}
		h.roleEvent(r, id, "disabled", map[string]any{})
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		methodNotAllowed(w, "PUT, DELETE")
	}
}

func (h *AIRoleAdminHandler) providers(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		rows, err := h.DB.QueryContext(r.Context(), `SELECT provider_id,name,provider_type,base_url,credential_ref,settings,enabled FROM public.ai_providers ORDER BY name`)
		if err != nil {
			writeAIError(w, 500, "failed to list providers")
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, n, t, u, c string
			var settings []byte
			var enabled bool
			if rows.Scan(&id, &n, &t, &u, &c, &settings, &enabled) != nil {
				writeAIError(w, 500, "failed to read providers")
				return
			}
			out = append(out, map[string]any{"id": id, "name": n, "type": t, "base_url": u, "credential_ref": c, "settings": json.RawMessage(settings), "enabled": enabled})
		}
		writeJSON(w, 200, map[string]any{"providers": out})
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, POST")
		return
	}
	var p struct {
		ID            string          `json:"id"`
		Name          string          `json:"name"`
		Type          string          `json:"type"`
		BaseURL       string          `json:"base_url"`
		CredentialRef string          `json:"credential_ref"`
		Settings      json.RawMessage `json:"settings"`
	}
	if !decodeSingleJSON(r, &p) {
		writeAIError(w, 400, "invalid JSON")
		return
	}
	parsedURL, urlErr := url.Parse(strings.TrimSpace(p.BaseURL))
	credentialRef := strings.TrimSpace(p.CredentialRef)
	validCredential := credentialRef == "legacy_config" || credentialRefPattern.MatchString(credentialRef)
	validURL := urlErr == nil && parsedURL != nil && parsedURL.Host != "" && parsedURL.User == nil && (parsedURL.Scheme == "https" || (parsedURL.Scheme == "http" && (parsedURL.Hostname() == "localhost" || parsedURL.Hostname() == "127.0.0.1" || parsedURL.Hostname() == "::1")))
	if !catalogIDPattern.MatchString(strings.ToLower(p.ID)) || strings.TrimSpace(p.Name) == "" || (p.Type != "openrouter" && p.Type != "openai-compatible") || !validURL || !validCredential || !validJSONObject(p.Settings) {
		writeAIError(w, 400, "invalid provider definition; use HTTPS and a credential environment-variable name, never a raw API key")
		return
	}
	_, err := h.DB.ExecContext(r.Context(), `INSERT INTO public.ai_providers(provider_id,name,provider_type,base_url,credential_ref,settings) VALUES($1,$2,$3,$4,$5,$6::jsonb)`, strings.ToLower(p.ID), strings.TrimSpace(p.Name), p.Type, strings.TrimSpace(p.BaseURL), strings.TrimSpace(p.CredentialRef), string(p.Settings))
	if err != nil {
		writeAIError(w, 409, "provider could not be created")
		return
	}
	writeJSON(w, 201, map[string]any{"ok": true})
}

func (h *AIRoleAdminHandler) models(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		rows, err := h.DB.QueryContext(r.Context(), `SELECT m.model_id,m.provider_id,m.name,m.provider_model_id,m.parameters,m.enabled FROM public.ai_models m ORDER BY m.name`)
		if err != nil {
			writeAIError(w, 500, "failed to list models")
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, pid, n, pm string
			var params []byte
			var enabled bool
			if rows.Scan(&id, &pid, &n, &pm, &params, &enabled) != nil {
				writeAIError(w, 500, "failed to read models")
				return
			}
			out = append(out, map[string]any{"id": id, "provider_id": pid, "name": n, "provider_model_id": pm, "parameters": json.RawMessage(params), "enabled": enabled})
		}
		writeJSON(w, 200, map[string]any{"models": out})
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, POST")
		return
	}
	var p struct {
		ID              string          `json:"id"`
		ProviderID      string          `json:"provider_id"`
		Name            string          `json:"name"`
		ProviderModelID string          `json:"provider_model_id"`
		Parameters      json.RawMessage `json:"parameters"`
	}
	if !decodeSingleJSON(r, &p) || !catalogIDPattern.MatchString(strings.ToLower(p.ID)) || !catalogIDPattern.MatchString(strings.ToLower(p.ProviderID)) || strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.ProviderModelID) == "" || !validJSONObject(p.Parameters) {
		writeAIError(w, 400, "invalid model definition")
		return
	}
	_, err := h.DB.ExecContext(r.Context(), `INSERT INTO public.ai_models(model_id,provider_id,name,provider_model_id,parameters) VALUES($1,$2,$3,$4,$5::jsonb)`, strings.ToLower(p.ID), strings.ToLower(p.ProviderID), strings.TrimSpace(p.Name), strings.TrimSpace(p.ProviderModelID), string(p.Parameters))
	if err != nil {
		writeAIError(w, 409, "model could not be created; verify provider exists and model id is unique")
		return
	}
	writeJSON(w, 201, map[string]any{"ok": true})
}

func (h *AIRoleAdminHandler) connectors(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	rows, err := h.DB.QueryContext(r.Context(), `SELECT connector_id,name,description,handler_key,input_schema,output_schema,enabled FROM public.ai_connectors ORDER BY name`)
	if err != nil {
		writeAIError(w, 500, "failed to list connectors")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, n, d, k string
		var in, outSchema []byte
		var enabled bool
		if rows.Scan(&id, &n, &d, &k, &in, &outSchema, &enabled) != nil {
			writeAIError(w, 500, "failed to read connectors")
			return
		}
		out = append(out, map[string]any{"id": id, "name": n, "description": d, "handler_key": k, "input_schema": json.RawMessage(in), "output_schema": json.RawMessage(outSchema), "enabled": enabled})
	}
	writeJSON(w, 200, map[string]any{"connectors": out})
}

func (h *AIRoleAdminHandler) roleModel(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/ai/admin/roles/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[1] != "model" {
		http.NotFound(w, r)
		return
	}
	roleID := parts[0]
	if r.Method == http.MethodGet {
		var modelID string
		err := h.DB.QueryRowContext(r.Context(), `SELECT model_id FROM public.ai_role_model_assignments WHERE role_id=$1`, roleID).Scan(&modelID)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, 200, map[string]any{"model_id": ""})
			return
		}
		if err != nil {
			writeAIError(w, 500, "failed to read model assignment")
			return
		}
		writeJSON(w, 200, map[string]any{"model_id": modelID})
		return
	}
	if r.Method != http.MethodPut {
		methodNotAllowed(w, "GET, PUT")
		return
	}
	var p struct {
		ModelID string `json:"model_id"`
	}
	if !decodeSingleJSON(r, &p) || strings.TrimSpace(p.ModelID) == "" {
		writeAIError(w, 400, "model_id is required")
		return
	}
	res, err := h.DB.ExecContext(r.Context(), `INSERT INTO public.ai_role_model_assignments(role_id,model_id,assigned_by)
SELECT r.role_id,m.model_id,'local-user' FROM public.ai_roles r
JOIN public.ai_models m ON m.model_id=$2 AND m.enabled=true
JOIN public.ai_providers p ON p.provider_id=m.provider_id AND p.enabled=true
WHERE r.role_id=$1 AND r.enabled=true
ON CONFLICT(role_id) DO UPDATE SET model_id=EXCLUDED.model_id,assigned_by='local-user',updated_at=now()`, roleID, p.ModelID)
	if err != nil {
		writeAIError(w, 409, "model assignment failed; verify role and model/provider are active")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeAIError(w, 409, "role or active model/provider not found")
		return
	}
	h.roleEvent(r, roleID, "model_assigned", map[string]any{"model_id": p.ModelID})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (h *AIRoleAdminHandler) roleConnector(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/ai/admin/roles/")
	if strings.HasSuffix(rest, "/connectors") && r.Method == http.MethodGet {
		roleID := strings.TrimSuffix(rest, "/connectors")
		rows, err := h.DB.QueryContext(r.Context(), `SELECT connector_id FROM public.ai_role_connector_assignments WHERE role_id=$1 AND enabled=true ORDER BY connector_id`, roleID)
		if err != nil {
			writeAIError(w, 500, "failed to read connector assignments")
			return
		}
		defer rows.Close()
		ids := []string{}
		for rows.Next() {
			var id string
			if rows.Scan(&id) != nil {
				writeAIError(w, 500, "failed to read connector assignments")
				return
			}
			ids = append(ids, id)
		}
		writeJSON(w, 200, map[string]any{"connector_ids": ids})
		return
	}
	parts := strings.Split(rest, "/connectors/")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	roleID, connectorID := parts[0], parts[1]
	if r.Method != http.MethodPut && r.Method != http.MethodDelete {
		methodNotAllowed(w, "GET, PUT, DELETE")
		return
	}
	if r.Method == http.MethodDelete {
		_, err := h.DB.ExecContext(r.Context(), `DELETE FROM public.ai_role_connector_assignments WHERE role_id=$1 AND connector_id=$2`, roleID, connectorID)
		if err != nil {
			writeAIError(w, 409, "connector assignment could not be removed")
			return
		}
		h.roleEvent(r, roleID, "connector_unassigned", map[string]any{"connector_id": connectorID})
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	res, err := h.DB.ExecContext(r.Context(), `INSERT INTO public.ai_role_connector_assignments(role_id,connector_id,enabled,assigned_by)
SELECT r.role_id,c.connector_id,true,'local-user' FROM public.ai_roles r
JOIN public.ai_connectors c ON c.connector_id=$2 AND c.enabled=true
WHERE r.role_id=$1 AND r.enabled=true
ON CONFLICT(role_id,connector_id) DO UPDATE SET enabled=true,assigned_by='local-user'`, roleID, connectorID)
	if err != nil {
		writeAIError(w, 409, "connector assignment failed; verify role and connector are active")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeAIError(w, 409, "role or active connector not found")
		return
	}
	h.roleEvent(r, roleID, "connector_assigned", map[string]any{"connector_id": connectorID})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (h *AIRoleAdminHandler) roleEvent(r *http.Request, roleID, event string, details any) {
	b, _ := json.Marshal(details)
	_, _ = h.DB.ExecContext(r.Context(), `INSERT INTO public.ai_role_events(role_id,event_type,actor_id,details) VALUES($1,$2,'local-user',$3::jsonb)`, roleID, event, string(b))
}
func validPermissionArray(raw json.RawMessage) bool {
	var v []any
	return len(raw) > 0 && json.Unmarshal(raw, &v) == nil && v != nil
}
func decodeSingleJSON(r *http.Request, v any) bool {
	d := json.NewDecoder(r.Body)
	if d.Decode(v) != nil {
		return false
	}
	var extra any
	return errors.Is(d.Decode(&extra), io.EOF)
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeAIError(w, http.StatusMethodNotAllowed, "method not allowed")
}

// AIRoleCatalogHandler exposes the active role names to the chat UI. Detailed
// operating instructions and permissions remain server-side.
type AIRoleCatalogHandler struct{ DB *sql.DB }

func (h *AIRoleCatalogHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if h == nil || h.DB == nil {
		writeAIError(w, http.StatusServiceUnavailable, "AI role catalog database is unavailable")
		return
	}
	rows, err := h.DB.QueryContext(r.Context(), `SELECT role_id,name,enabled FROM public.ai_roles WHERE enabled=true AND is_user_facing=true ORDER BY is_system DESC,lower(name)`)
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "failed to list active AI roles")
		return
	}
	defer rows.Close()
	roles := make([]map[string]string, 0)
	for rows.Next() {
		var id, name string
		var enabled bool
		if err := rows.Scan(&id, &name, &enabled); err != nil {
			writeAIError(w, 500, "failed to read active AI roles")
			return
		}
		roles = append(roles, map[string]string{"id": id, "name": name})
	}
	if err := rows.Err(); err != nil {
		writeAIError(w, 500, "failed to read active AI roles")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": roles})
}
