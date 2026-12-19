package policy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// ConversationContextRequest contains only server-resolved identity. Providers
// must not derive policy facts from resident-authored chat messages.
type ConversationContextRequest struct {
	ConversationID     string
	ResidentID         string
	RepresentativeRole string
}

// ConversationContextProvider is the trusted domain-service contract.
// FactKeys declares the complete set of facts owned by this provider.
// LoadConversationEndFacts must return only current, authoritative values.
type ConversationContextProvider interface {
	Name() string
	FactKeys() []string
	LoadConversationEndFacts(context.Context, ConversationContextRequest) (facts map[string]any, sourceRef string, err error)
}

type FactSource struct {
	Provider  string `json:"provider"`
	SourceRef string `json:"source_ref,omitempty"`
}

type BuiltConversationContext struct {
	Facts       map[string]any       `json:"facts"`
	FactSources map[string]FactSource `json:"fact_sources"`
	Providers   []string             `json:"providers"`
}

// ContextBuilder combines independently owned facts. It rejects ambiguous
// ownership and conflicting values instead of applying an arbitrary winner.
type ContextBuilder struct {
	mu        sync.RWMutex
	providers []ConversationContextProvider
}

var conversationEndFactKeys = map[string]bool{
	"resident.exit_allowed":            true,
	"representative.can_end_contact":   true,
	"access.exit_allowed":              true,
	"procedures.blocking_contact":      true,
}

func NewContextBuilder() *ContextBuilder {
	return &ContextBuilder{}
}

func (b *ContextBuilder) Register(provider ConversationContextProvider) error {
	if b == nil || provider == nil {
		return errors.New("conversation context builder and provider are required")
	}
	name := strings.TrimSpace(provider.Name())
	keys := provider.FactKeys()
	if name == "" || len(keys) == 0 {
		return errors.New("conversation context provider name and fact keys are required")
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if !conversationEndFactKeys[key] {
			return fmt.Errorf("provider %q declares unsupported conversation-end fact %q", name, key)
		}
		if seen[key] {
			return fmt.Errorf("provider %q declares fact %q more than once", name, key)
		}
		seen[key] = true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, existing := range b.providers {
		if existing.Name() == name {
			return fmt.Errorf("conversation context provider %q is already registered", name)
		}
		for _, existingKey := range existing.FactKeys() {
			if seen[existingKey] {
				return fmt.Errorf("conversation context fact %q already has an owner", existingKey)
			}
		}
	}
	b.providers = append(b.providers, provider)
	sort.Slice(b.providers, func(i, j int) bool {
		return b.providers[i].Name() < b.providers[j].Name()
	})
	return nil
}

func (b *ContextBuilder) HasProviders() bool {
	if b == nil {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.providers) > 0
}

func (b *ContextBuilder) Build(ctx context.Context, request ConversationContextRequest) (BuiltConversationContext, error) {
	if b == nil {
		return BuiltConversationContext{}, errors.New("conversation context builder is not configured")
	}
	if strings.TrimSpace(request.ConversationID) == "" ||
		strings.TrimSpace(request.ResidentID) == "" ||
		strings.TrimSpace(request.RepresentativeRole) == "" {
		return BuiltConversationContext{}, errors.New("server-resolved conversation, resident and representative role are required")
	}
	b.mu.RLock()
	providers := append([]ConversationContextProvider(nil), b.providers...)
	b.mu.RUnlock()

	out := BuiltConversationContext{
		Facts:       map[string]any{},
		FactSources: map[string]FactSource{},
		Providers:   make([]string, 0, len(providers)),
	}
	for _, provider := range providers {
		facts, sourceRef, err := provider.LoadConversationEndFacts(ctx, request)
		if err != nil {
			return BuiltConversationContext{}, fmt.Errorf("provider %q: %w", provider.Name(), err)
		}
		declared := make(map[string]bool, len(provider.FactKeys()))
		for _, key := range provider.FactKeys() {
			declared[key] = true
		}
		for key, value := range facts {
			if !declared[key] {
				return BuiltConversationContext{}, fmt.Errorf("provider %q returned undeclared fact %q", provider.Name(), key)
			}
			if _, ok := value.(bool); !ok {
				return BuiltConversationContext{}, fmt.Errorf("provider %q returned non-boolean value for %q", provider.Name(), key)
			}
			if _, exists := out.Facts[key]; exists {
				return BuiltConversationContext{}, fmt.Errorf("multiple providers returned fact %q", key)
			}
			out.Facts[key] = value
			out.FactSources[key] = FactSource{Provider: provider.Name(), SourceRef: sourceRef}
		}
		out.Providers = append(out.Providers, provider.Name())
	}
	return out, nil
}

// RefreshConversationContext resolves the conversation's resident and active
// representative from PostgreSQL, asks trusted providers for current facts,
// and replaces the complete fact snapshot in one upsert. Missing facts remain
// absent. A provider error aborts the check; stale facts are never used as a
// fallback after a failed refresh.
func (e *Engine) RefreshConversationContext(ctx context.Context, conversationID string) error {
	if e == nil || e.DB == nil || e.ContextBuilder == nil {
		return errors.New("conversation policy context builder is not configured")
	}
	var request ConversationContextRequest
	err := e.DB.QueryRowContext(ctx, `
		SELECT id::text, user_id, active_role
		FROM public.ai_conversations
		WHERE id=$1::uuid
	`, conversationID).Scan(&request.ConversationID, &request.ResidentID, &request.RepresentativeRole)
	if err != nil {
		return fmt.Errorf("resolve conversation policy identity: %w", err)
	}
	built, err := e.ContextBuilder.Build(ctx, request)
	if err != nil {
		return err
	}
	sourceRef, err := json.Marshal(built.FactSources)
	if err != nil {
		return fmt.Errorf("encode conversation fact provenance: %w", err)
	}
	source := "policy-context-builder"
	if len(built.Providers) > 0 {
		source += ":" + strings.Join(built.Providers, ",")
	}
	// UpsertResidentContext replaces the entire facts object atomically. This
	// intentionally removes facts not confirmed by the current provider set.
	return e.UpsertResidentContext(
		ctx,
		request.ResidentID,
		request.RepresentativeRole,
		built.Facts,
		source,
		string(sourceRef),
		"policy-context-builder",
	)
}

// Ensure the implementation remains tied to the existing SQL-backed engine.
