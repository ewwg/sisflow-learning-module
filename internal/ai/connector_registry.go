package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// ConnectorSpec is the database-owned contract for a connector. Executable
// behaviour is never loaded from PostgreSQL; HandlerKey must resolve to a
// trusted handler registered by the server.
type ConnectorSpec struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	HandlerKey   string          `json:"handler_key"`
	InputSchema  json.RawMessage `json:"input_schema"`
	OutputSchema json.RawMessage `json:"output_schema"`
}

// ConnectorAssignmentResolver returns only connectors explicitly enabled for
// the active role and whose role and connector catalog entries are enabled.
type ConnectorAssignmentResolver interface {
	ResolveAssignedConnectors(context.Context, Role) ([]ConnectorSpec, error)
}

type PostgresConnectorResolver struct{ DB *sql.DB }

func NewPostgresConnectorResolver(db *sql.DB) *PostgresConnectorResolver {
	return &PostgresConnectorResolver{DB: db}
}

func (r *PostgresConnectorResolver) ResolveAssignedConnectors(ctx context.Context, role Role) ([]ConnectorSpec, error) {
	if r == nil || r.DB == nil {
		return nil, errors.New("connector assignment database is not configured")
	}
	roleID := strings.TrimSpace(string(role))
	if roleID == "" {
		return nil, errors.New("active role is required to resolve connectors")
	}
	rows, err := r.DB.QueryContext(ctx, `
		SELECT c.connector_id, c.name, c.description, c.handler_key,
		       c.input_schema, c.output_schema
		FROM public.ai_roles r
		JOIN public.ai_role_connector_assignments a ON a.role_id = r.role_id
		JOIN public.ai_connectors c ON c.connector_id = a.connector_id
		WHERE r.role_id = $1 AND r.enabled = TRUE
		  AND a.enabled = TRUE AND c.enabled = TRUE
		ORDER BY c.connector_id
	`, roleID)
	if err != nil {
		return nil, fmt.Errorf("resolve connectors assigned to role %q: %w", roleID, err)
	}
	defer rows.Close()
	connectors := make([]ConnectorSpec, 0)
	for rows.Next() {
		var item ConnectorSpec
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &item.HandlerKey, &item.InputSchema, &item.OutputSchema); err != nil {
			return nil, fmt.Errorf("scan connector assigned to role %q: %w", roleID, err)
		}
		if err := validateConnectorSpec(item); err != nil {
			return nil, fmt.Errorf("invalid connector catalog entry %q: %w", item.ID, err)
		}
		connectors = append(connectors, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate connectors assigned to role %q: %w", roleID, err)
	}
	return connectors, nil
}

func validateConnectorSpec(item ConnectorSpec) error {
	if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.HandlerKey) == "" {
		return errors.New("connector id, name and handler_key are required")
	}
	for field, schema := range map[string]json.RawMessage{"input_schema": item.InputSchema, "output_schema": item.OutputSchema} {
		if len(schema) == 0 || !json.Valid(schema) {
			return fmt.Errorf("%s must contain valid JSON", field)
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(schema, &object); err != nil || object == nil {
			return fmt.Errorf("%s must be a JSON object", field)
		}
	}
	return nil
}

// ConnectorHandler is trusted server-side code. The role and connector ID are
// supplied by the runtime, never taken from connector arguments.
type ConnectorHandler func(context.Context, Role, json.RawMessage) (any, error)

type ConnectorHandlerRegistry struct {
	mu       sync.RWMutex
	handlers map[string]ConnectorHandler
}

func NewConnectorHandlerRegistry() *ConnectorHandlerRegistry {
	return &ConnectorHandlerRegistry{handlers: make(map[string]ConnectorHandler)}
}

func (r *ConnectorHandlerRegistry) Register(handlerKey string, handler ConnectorHandler) error {
	if r == nil {
		return errors.New("connector handler registry is nil")
	}
	key := strings.TrimSpace(handlerKey)
	if key == "" || handler == nil {
		return errors.New("handler key and handler are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.handlers[key]; exists {
		return fmt.Errorf("connector handler %q is already registered", key)
	}
	r.handlers[key] = handler
	return nil
}

func (r *ConnectorHandlerRegistry) Handler(handlerKey string) (ConnectorHandler, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	handler, ok := r.handlers[strings.TrimSpace(handlerKey)]
	return handler, ok
}

// NewBuiltinConnectorHandlerRegistry registers the two built-in connectors
// whose execution is owned by dedicated orchestrator pipelines. The sentinel
// handlers are never called for those IDs; their presence proves that the
// database catalog references a known trusted server-side capability.
func NewBuiltinConnectorHandlerRegistry() *ConnectorHandlerRegistry {
	registry := NewConnectorHandlerRegistry()
	for _, key := range []string{"search_user_context", "governance_execute"} {
		if err := registry.Register(key, func(context.Context, Role, json.RawMessage) (any, error) {
			return nil, fmt.Errorf("built-in connector must be dispatched by its dedicated runtime")
		}); err != nil {
			return nil
		}
	}
	return registry
}

// ResolveRoleConnectorTools intersects database assignments with trusted
// server handlers. A missing handler is a hard error: a catalog row must never
// silently become an executable tool or be substituted with another handler.
func ResolveRoleConnectorTools(ctx context.Context, role Role, assignments ConnectorAssignmentResolver, handlers *ConnectorHandlerRegistry) ([]ToolDefinition, map[string]ConnectorHandler, error) {
	if assignments == nil {
		return nil, nil, errors.New("connector assignment resolver is not configured")
	}
	if handlers == nil {
		return nil, nil, errors.New("connector handler registry is not configured")
	}
	connectors, err := assignments.ResolveAssignedConnectors(ctx, role)
	if err != nil {
		return nil, nil, err
	}
	definitions := make([]ToolDefinition, 0, len(connectors))
	resolved := make(map[string]ConnectorHandler, len(connectors))
	for _, connector := range connectors {
		if err := validateConnectorSpec(connector); err != nil {
			return nil, nil, fmt.Errorf("connector %q has an invalid contract: %w", connector.ID, err)
		}
		handler, ok := handlers.Handler(connector.HandlerKey)
		if !ok {
			return nil, nil, fmt.Errorf("connector %q references unregistered trusted handler %q", connector.ID, connector.HandlerKey)
		}
		if _, duplicate := resolved[connector.ID]; duplicate {
			return nil, nil, fmt.Errorf("duplicate connector assignment %q", connector.ID)
		}
		definitions = append(definitions, ToolDefinition{Type: "function", Function: ToolFunctionSchema{
			Name: connector.ID, Description: connector.Description, Parameters: append(json.RawMessage(nil), connector.InputSchema...),
		}})
		resolved[connector.ID] = handler
	}
	return definitions, resolved, nil
}
