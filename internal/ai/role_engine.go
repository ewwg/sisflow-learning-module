package ai

import (
	"encoding/json"
	"strings"
)

// Role is the active operating identity of the shared AI core.
type Role string

const (
	RoleCurator         Role = "curator"
	RoleTrainer         Role = "trainer"
	RolePsychologist    Role = "psychologist"
	RoleOwner           Role = "owner"
	RoleContentProvider Role = "content_provider"
)

// RoleContext contains server-resolved role metadata. Description is a
// human-readable identity description; execution instructions are separated
// by context and must never be mixed.
type RoleContext struct {
	ID                     Role            `json:"id"`
	Title                  string          `json:"title"`
	Authority              string          `json:"authority"`
	Description            string          `json:"description,omitempty"`
	ChatInstructions       string          `json:"chat_instructions,omitempty"`
	GovernanceInstructions string          `json:"governance_instructions,omitempty"`
	Permissions            json.RawMessage `json:"permissions,omitempty"`
}

type RoleEngine struct{}

func NewRoleEngine() *RoleEngine { return &RoleEngine{} }

func (e *RoleEngine) Resolve(requested, current string) RoleContext {
	candidate := strings.ToLower(strings.TrimSpace(requested))
	if candidate == "" {
		candidate = strings.ToLower(strings.TrimSpace(current))
	}
	if !validRoleID(candidate) {
		candidate = string(RoleCurator)
	}
	role := Role(candidate)
	authority := "role"
	if role == RoleOwner {
		authority = "superuser"
	}
	// RoleEngine is a compatibility fallback only. The canonical production
	// resolver loads title, identity and instructions from public.ai_roles.
	// Never collapse an otherwise valid catalog role to Curator here.
	return RoleContext{ID: role, Title: candidate, Authority: authority}
}

func (e *RoleEngine) Valid(role string) bool {
	return validRoleID(role)
}

func validRoleID(value string) bool {
	value = strings.TrimSpace(strings.ToLower(value))
	if len(value) == 0 || len(value) > 64 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, r := range value[1:] {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}
