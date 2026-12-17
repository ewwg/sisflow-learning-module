package ai

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed prompts/*.md
var embeddedPrompts embed.FS

// PromptStore loads editable Markdown prompts from an optional runtime
// directory, falling back to the versioned prompt files shipped with SisFlow.
type PromptStore struct {
	Dir string
}

func NewPromptStore(dir string) *PromptStore { return &PromptStore{Dir: strings.TrimSpace(dir)} }

func (s *PromptStore) Load(name string) (string, error) {
	name = filepath.Clean(strings.TrimSpace(name))
	if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
		return "", fmt.Errorf("invalid AI prompt name %q", name)
	}
	if s != nil && s.Dir != "" {
		path := filepath.Join(s.Dir, name)
		if content, err := os.ReadFile(path); err == nil {
			if value := strings.TrimSpace(string(content)); value != "" {
				return value, nil
			}
			return "", fmt.Errorf("AI prompt %q is empty", name)
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("read AI prompt %q: %w", path, err)
		}
	}
	content, err := fs.ReadFile(embeddedPrompts, filepath.ToSlash(filepath.Join("prompts", name)))
	if err != nil {
		return "", fmt.Errorf("AI prompt %q is unavailable: %w", name, err)
	}
	value := strings.TrimSpace(string(content))
	if value == "" {
		return "", fmt.Errorf("AI prompt %q is empty", name)
	}
	return value, nil
}

// Role loads the legacy combined Owner prompt used by internal Owner
// initiation flows. For Owner, the immutable Governance contract is appended
// after the runtime prompt so an override cannot remove or replace it.
// User-facing chat must use ChatRole or ChatRoleContext instead.
func (s *PromptStore) Role(role Role) (string, error) {
	prompt, err := s.ChatRole(role)
	if err != nil {
		return "", err
	}
	if role == RoleOwner {
		mandatory, readErr := embeddedOwnerGovernanceInstructions()
		if readErr != nil {
			return "", readErr
		}
		if !strings.Contains(prompt, mandatory) {
			prompt = strings.TrimSpace(prompt) + "\n\n" + mandatory
		}
	}
	return prompt, nil
}

// ChatRole loads only the user-facing role prompt. It never includes the
// mandatory Owner Governance contract or any Governance-only instructions.
func (s *PromptStore) ChatRole(role Role) (string, error) {
	if !validRoleID(string(role)) {
		return "", fmt.Errorf("invalid AI role id %q", role)
	}
	// Resolve prompts by role ID rather than a fixed built-in role list.
	// In production, PostgresRoleCatalog supplies the data-backed instructions
	// through ChatRoleContext; this file-based path remains a compatibility
	// fallback for deployments that explicitly use prompt files.
	return s.Load(string(role) + ".md")
}

func (s *PromptStore) ownerChatDelegationInstructions() (string, error) {
	content, err := fs.ReadFile(embeddedPrompts, "prompts/owner_chat_delegation.md")
	if err != nil {
		return "", fmt.Errorf("load Owner chat delegation instructions: %w", err)
	}
	instructions := strings.TrimSpace(string(content))
	if instructions == "" {
		return "", fmt.Errorf("Owner chat delegation instructions are empty")
	}
	return instructions, nil
}

func embeddedOwnerGovernanceInstructions() (string, error) {
	content, err := fs.ReadFile(embeddedPrompts, "prompts/owner_governance.md")
	if err != nil {
		return "", fmt.Errorf("load mandatory Owner Governance instructions: %w", err)
	}
	mandatory := strings.TrimSpace(string(content))
	if mandatory == "" {
		return "", fmt.Errorf("mandatory Owner Governance instructions are empty")
	}
	return mandatory, nil
}

// RoleContext is retained as a compatibility alias for user-facing chat.
// Governance callers must use GovernanceRoleContext explicitly.
func (s *PromptStore) RoleContext(role RoleContext) (string, error) {
	return s.ChatRoleContext(role)
}

// ChatRoleContext builds the user-facing system prompt. It deliberately does
// not read or append Governance instructions.
func (s *PromptStore) ChatRoleContext(role RoleContext) (string, error) {
	instructions := strings.TrimSpace(role.ChatInstructions)
	if instructions == "" {
		return "", fmt.Errorf("AI role %q has no chat instructions", role.ID)
	}
	parts := []string{roleIdentity(role), instructions}
	if role.ID == RoleOwner {
		delegation, err := s.ownerChatDelegationInstructions()
		if err != nil {
			return "", err
		}
		parts = append(parts, delegation)
	}
	return strings.Join(parts, "\n\n"), nil
}

// GovernanceExecutionContract loads the shared, data-backed execution contract.
// Deployments may override it in the runtime prompt directory.
func (s *PromptStore) GovernanceExecutionContract() (string, error) {
	return s.Load("governance_execution.md")
}

// GovernanceInteractionContract loads the shared, data-backed contract for
// receiving and answering inter-role Governance interactions.
func (s *PromptStore) GovernanceInteractionContract() (string, error) {
	return s.Load("governance_interaction.md")
}

// GovernanceRoleContext builds the role-specific part of a Governance
// execution prompt. Empty role-specific Governance instructions are valid;
// callers append GovernanceExecutionContract separately.
func (s *PromptStore) GovernanceRoleContext(role RoleContext) (string, error) {
	identity := roleIdentity(role)
	instructions := strings.TrimSpace(role.GovernanceInstructions)
	parts := []string{identity}
	if instructions != "" {
		parts = append(parts, instructions)
	}
	if role.ID == RoleOwner {
		// This embedded contract is an invariant, not a replaceable runtime
		// prompt. Append it after role-specific instructions unless those
		// instructions already contain the complete canonical contract.
		mandatory, err := embeddedOwnerGovernanceInstructions()
		if err != nil {
			return "", err
		}
		if !strings.Contains(instructions, mandatory) {
			parts = append(parts, mandatory)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

func roleIdentity(role RoleContext) string {
	title := strings.TrimSpace(role.Title)
	if title == "" {
		title = string(role.ID)
	}
	identity := fmt.Sprintf("Ты действуешь в SisFlow в роли «%s» (role_id: %s).", title, role.ID)
	if description := strings.TrimSpace(role.Description); description != "" {
		identity += "\n" + description
	}
	return identity
}

// LoadRoleContext is a context-aware adapter for user-facing chat callers.
func (s *PromptStore) LoadRoleContext(_ context.Context, role RoleContext) (string, error) {
	return s.ChatRoleContext(role)
}
