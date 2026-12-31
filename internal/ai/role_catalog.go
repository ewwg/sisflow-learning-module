package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var ErrAIRoleNotFound = errors.New("AI role does not exist or is disabled")

const roleCatalogSelect = `SELECT role_id, name, description, chat_instructions, governance_instructions
FROM public.ai_roles
WHERE role_id=$1 AND enabled=true`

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
	err := c.DB.QueryRowContext(ctx, roleCatalogSelect, roleID).Scan(&resolvedID, &role.Title, &role.Description, &role.ChatInstructions, &role.GovernanceInstructions)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleContext{}, fmt.Errorf("%w: %q", ErrAIRoleNotFound, roleID)
	}
	if err != nil {
		return RoleContext{}, fmt.Errorf("resolve AI role %q: %w", roleID, err)
	}
	role.ID = Role(resolvedID)
	// Role catalog rows identify the AI operating role; they do not grant
	// Governance authority. Trusted actor and command permissions are resolved
	// independently from the pinned Organization and Policy Graphs by IAC.
	role.Authority = "role"
	return role, nil
}
