package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
)

// ConversationPermissionAdminHandler manages the direct allow/deny registry.
// Authentication is intentionally not added here: this server currently runs
// in the existing trusted single-user administrative environment.
type ConversationPermissionAdminHandler struct {
	DB *sql.DB
}

type conversationPermissionUpdate struct {
	Decision string `json:"decision"`
}

func (h *ConversationPermissionAdminHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.DB == nil {
		writeAIError(w, http.StatusServiceUnavailable, "Хранилище разрешений недоступно.")
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/admin/conversation-permissions"), "/")
	if path == "" {
		switch r.Method {
		case http.MethodGet:
			h.list(w, r)
		default:
			methodNotAllowed(w, "GET")
		}
		return
	}
	if strings.Contains(path, "/") {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodPut:
		h.update(w, r, path)
	default:
		methodNotAllowed(w, "PUT")
	}
}

func (h *ConversationPermissionAdminHandler) list(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.QueryContext(r.Context(), `
		SELECT operation_id,label,decision,description,updated_by,updated_at
		FROM public.conversation_operation_permissions
		WHERE operation_id <> 'conversation.end.complete'
		ORDER BY operation_id`)
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось загрузить реестр разрешений.")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, label, decision, description, updatedBy string
		var updatedAt any
		if err := rows.Scan(&id, &label, &decision, &description, &updatedBy, &updatedAt); err != nil {
			writeAIError(w, http.StatusInternalServerError, "Не удалось прочитать реестр разрешений.")
			return
		}
		items = append(items, map[string]any{
			"operation_id": id, "label": label, "decision": decision,
			"description": description, "updated_by": updatedBy, "updated_at": updatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		writeAIError(w, http.StatusInternalServerError, "Ошибка чтения реестра разрешений.")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"permissions": items})
}

func (h *ConversationPermissionAdminHandler) update(w http.ResponseWriter, r *http.Request, operationID string) {
	if len(operationID) > 160 || !strings.HasPrefix(operationID, "conversation.") {
		writeAIError(w, http.StatusBadRequest, "Некорректный идентификатор операции.")
		return
	}
	var input conversationPermissionUpdate
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeAIError(w, http.StatusBadRequest, "Некорректный JSON.")
		return
	}
	if input.Decision != "allowed" && input.Decision != "not_allowed" {
		writeAIError(w, http.StatusBadRequest, "decision должен быть allowed или not_allowed.")
		return
	}

	tx, err := h.DB.BeginTx(r.Context(), nil)
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось начать транзакцию.")
		return
	}
	defer tx.Rollback()

	var oldDecision string
	err = tx.QueryRowContext(r.Context(),
		`SELECT decision FROM public.conversation_operation_permissions WHERE operation_id=$1 FOR UPDATE`,
		operationID).Scan(&oldDecision)
	if err == sql.ErrNoRows {
		writeAIError(w, http.StatusNotFound, "Операция не зарегистрирована.")
		return
	}
	if err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось прочитать текущее разрешение.")
		return
	}
	if _, err = tx.ExecContext(r.Context(), `
		UPDATE public.conversation_operation_permissions
		SET decision=$2,updated_by='local-user',updated_at=now()
		WHERE operation_id=$1`, operationID, input.Decision); err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось сохранить разрешение.")
		return
	}
	if oldDecision != input.Decision {
		if _, err = tx.ExecContext(r.Context(), `
			INSERT INTO public.conversation_operation_permission_audit
				(operation_id,old_decision,new_decision,changed_by)
			VALUES($1,$2,$3,'local-user')`, operationID, oldDecision, input.Decision); err != nil {
			writeAIError(w, http.StatusInternalServerError, "Не удалось записать аудит изменения.")
			return
		}
	}
	if err = tx.Commit(); err != nil {
		writeAIError(w, http.StatusInternalServerError, "Не удалось зафиксировать разрешение.")
		return
	}
	writeAIJSON(w, http.StatusOK, map[string]any{"ok": true, "operation_id": operationID, "decision": input.Decision})
}

// checkConversationOperationPermission is called from the authoritative chat
// request path, not only from the UI.
func checkConversationOperationPermission(r *http.Request, db *sql.DB, operationID string) (bool, error) {
	if db == nil {
		return false, sql.ErrConnDone
	}
	var decision string
	err := db.QueryRowContext(r.Context(), `
		SELECT decision FROM public.conversation_operation_permissions WHERE operation_id=$1`,
		operationID).Scan(&decision)
	if err != nil {
		return false, err
	}
	return decision == "allowed", nil
}
