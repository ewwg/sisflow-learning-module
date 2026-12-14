package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var ErrAIRoleNotFound = errors.New("AI role does not exist or is disabled")

// RoleResolver resolves active role definitions from the canonical catalog.
// A configured resolver is authoritative: unknown or disabled roles fail closed.
type RoleResolver interface {
	ResolveRole(context.Context, string, string) (RoleContext, error)
}

type PostgresRoleCatalog struct{ DB *sql.DB }

func NewPostgresRoleCatalog(db *sql.DB) *PostgresRoleCatalog {
	return &PostgresRoleCatalog{DB: db}
}

func (c *PostgresRoleCatalog) ResolveRole(ctx context.Context, requested, current string) (RoleContext, error) {
	if c == nil || c.DB == nil {
		return RoleContext{}, errors.New("AI role catalog database is not configured")
	}
	roleID := strings.ToLower(strings.TrimSpace(requested))
	if roleID == "" {
		roleID = strings.ToLower(strings.TrimSpace(current))
	}
	if roleID == "" {
		roleID = string(RoleCurator)
	}
	var role RoleContext
	var resolvedID string
	var permissions json.RawMessage
	err := c.DB.QueryRowContext(ctx, `
		SELECT role_id, name, description, chat_instructions, governance_instructions, permissions
		FROM public.ai_roles
		WHERE role_id=$1 AND enabled=true`, roleID,
	).Scan(&resolvedID, &role.Title, &role.Description, &role.ChatInstructions, &role.GovernanceInstructions, &permissions)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleContext{}, fmt.Errorf("%w: %q", ErrAIRoleNotFound, roleID)
	}
	if err != nil {
		return RoleContext{}, fmt.Errorf("resolve AI role %q: %w", roleID, err)
	}
	var permissionItems []json.RawMessage
	if len(permissions) == 0 || !json.Valid(permissions) || !strings.HasPrefix(strings.TrimSpace(string(permissions)), "[") || json.Unmarshal(permissions, &permissionItems) != nil {
		return RoleContext{}, fmt.Errorf("AI role %q has invalid permissions JSON array", roleID)
	}
	role.ID = Role(resolvedID)
	role.Permissions = append(json.RawMessage(nil), permissions...)
	role.Authority = "role"
	if role.ID == RoleOwner {
		role.Authority = "superuser"
	}
	return role, nil
}
