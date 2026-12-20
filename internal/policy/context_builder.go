package policy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// PolicyContextRequest contains only server-resolved identity. Providers must
// never derive authoritative policy facts from resident-authored chat text.
type PolicyContextRequest struct {
	ConversationID     string
	ResidentID         string
	RepresentativeRole string
}

// ConversationContextRequest is retained as a source-compatible name for the
// first conversation-end integration.
type ConversationContextRequest = PolicyContextRequest

// ContextProvider is the generic trusted domain-service contract. A provider
// declares the facts it owns and returns only current authoritative values.
type ContextProvider interface {
	Name() string
	FactKeys() []string
	LoadFacts(context.Context, PolicyContextRequest) (facts map[string]any, sourceRef string, err error)
}

// ConversationContextProvider is retained as an alias while existing server
// integrations migrate to the generic ContextProvider contract.
type ConversationContextProvider = ContextProvider

// FactDefinition describes a typed fact independently of any one policy.
type FactDefinition struct {
	Key             string `json:"fact_key"`
	ValueType       string `json:"value_type"`
	Description     string `json:"description"`
	Owner           string `json:"owner"`
	NormativeStatus string `json:"normative_status,omitempty"`
}

type FactSource struct {
	Provider  string `json:"provider"`
	SourceRef string `json:"source_ref,omitempty"`
}

type BuiltConversationContext struct {
	Facts       map[string]any        `json:"facts"`
	FactSources map[string]FactSource `json:"fact_sources"`
	Providers   []string              `json:"providers"`
}

// ContextBuilder combines independently owned facts. Fact definitions are
// extensible; there is no policy-specific hard-coded allowlist.
type ContextBuilder struct {
	mu          sync.RWMutex
	definitions map[string]FactDefinition
	providers   []ContextProvider
}

func NewContextBuilder() *ContextBuilder {
	b := &ContextBuilder{definitions: make(map[string]FactDefinition)}
	// These fact definitions implement the approved Chat Interaction Policy.
	// Normative approval is independent of provider availability; absent facts
	// remain absent and therefore cannot produce an allow decision.
	for _, definition := range []FactDefinition{
		{Key: "resident.exit_allowed", ValueType: "boolean", Description: "Whether the resident's current mode permits ending the contact.", Owner: "resident-mode-service", NormativeStatus: "approved"},
		{Key: "representative.can_end_contact", ValueType: "boolean", Description: "Whether the active representative has authority to end this contact.", Owner: "representative-authority-service", NormativeStatus: "approved"},
		{Key: "access.exit_allowed", ValueType: "boolean", Description: "Whether the applicable access rule permits ending the contact.", Owner: "resident-access-service", NormativeStatus: "approved"},
		{Key: "procedures.blocking_contact", ValueType: "boolean", Description: "Whether an unfinished procedure blocks ending the contact.", Owner: "procedure-lifecycle-service", NormativeStatus: "approved"},
	} {
		b.definitions[definition.Key] = definition
	}
	return b
}

func validFactValueType(valueType string) bool {
	switch valueType {
	case "boolean", "string", "number", "integer", "object", "array", "json":
		return true
	default:
		return false
	}
}

func validateFactDefinition(definition FactDefinition) error {
	if strings.TrimSpace(definition.Key) == "" || strings.TrimSpace(definition.Owner) == "" || strings.TrimSpace(definition.Description) == "" {
		return errors.New("fact key, description and owner are required")
	}
	if strings.TrimSpace(definition.NormativeStatus) == "" {
		return fmt.Errorf("fact %q normative status is required", definition.Key)
	}
	if !validFactValueType(definition.ValueType) {
		return fmt.Errorf("fact %q has unsupported value type %q", definition.Key, definition.ValueType)
	}
	switch definition.NormativeStatus {
	case "unverified", "draft", "approved", "rejected":
	default:
		return fmt.Errorf("fact %q has unsupported normative status %q", definition.Key, definition.NormativeStatus)
	}
	return nil
}

func (b *ContextBuilder) RegisterFactDefinition(definition FactDefinition) error {
	if b == nil {
		return errors.New("policy context builder is not configured")
	}
	if err := validateFactDefinition(definition); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.definitions[definition.Key]; exists {
		return fmt.Errorf("policy fact %q is already registered", definition.Key)
	}
	b.definitions[definition.Key] = definition
	return nil
}

// ReplaceFactDefinitions installs the active database-backed Fact Registry
// snapshot atomically. Provider ownership remains registered in trusted code.
func (b *ContextBuilder) ReplaceFactDefinitions(definitions []FactDefinition) error {
	if b == nil {
		return errors.New("policy context builder is not configured")
	}
	if len(definitions) == 0 {
		return errors.New("active policy Fact Registry is empty")
	}
	next := make(map[string]FactDefinition, len(definitions))
	for _, definition := range definitions {
		if err := validateFactDefinition(definition); err != nil {
			return err
		}
		if _, exists := next[definition.Key]; exists {
			return fmt.Errorf("duplicate policy fact definition %q", definition.Key)
		}
		next[definition.Key] = definition
	}
	b.mu.Lock()
	b.definitions = next
	b.mu.Unlock()
	return nil
}

func (b *ContextBuilder) ValidateFactKeys(keys []string) error {
	if b == nil {
		return errors.New("policy context builder is not configured")
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, key := range keys {
		if _, ok := b.definitions[key]; !ok {
			return fmt.Errorf("policy fact %q is not registered in the Fact Registry", key)
		}
	}
	return nil
}

func (b *ContextBuilder) ValidateFacts(facts map[string]any) error {
	if b == nil {
		return errors.New("policy context builder is not configured")
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for key, value := range facts {
		definition, ok := b.definitions[key]
		if !ok {
			return fmt.Errorf("policy fact %q is not registered in the Fact Registry", key)
		}
		if err := validateFactValue(definition, value); err != nil {
			return err
		}
	}
	return nil
}

func validateFactValue(definition FactDefinition, value any) error {
	valid := false
	switch definition.ValueType {
	case "boolean":
		_, valid = value.(bool)
	case "string":
		_, valid = value.(string)
	case "number":
		switch value.(type) {
		case float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
			valid = true
		}
	case "integer":
		switch v := value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			valid = true
		case float64:
			valid = v == float64(int64(v))
		}
	case "object":
		valid = reflect.ValueOf(value).IsValid() && reflect.ValueOf(value).Kind() == reflect.Map
	case "array":
		valid = reflect.ValueOf(value).IsValid() && (reflect.ValueOf(value).Kind() == reflect.Slice || reflect.ValueOf(value).Kind() == reflect.Array)
	case "json":
		_, err := json.Marshal(value)
		valid = err == nil && value != nil
	}
	if !valid {
		return fmt.Errorf("policy fact %q must have value type %s", definition.Key, definition.ValueType)
	}
	if _, err := json.Marshal(value); err != nil {
		return fmt.Errorf("policy fact %q is not valid JSON: %w", definition.Key, err)
	}
	return nil
}

func (b *ContextBuilder) Register(provider ContextProvider) error {
	if b == nil || provider == nil {
		return errors.New("policy context builder and provider are required")
	}
	name := strings.TrimSpace(provider.Name())
	keys := provider.FactKeys()
	if name == "" || len(keys) == 0 {
		return errors.New("policy context provider name and fact keys are required")
	}
	seen := map[string]bool{}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] {
			return fmt.Errorf("provider %q declares an empty or duplicate fact key", name)
		}
		seen[key] = true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, existing := range b.providers {
		if existing.Name() == name {
			return fmt.Errorf("policy context provider %q is already registered", name)
		}
		for _, existingKey := range existing.FactKeys() {
			if seen[existingKey] {
				return fmt.Errorf("policy context fact %q already has an owner", existingKey)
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

func (b *ContextBuilder) Build(ctx context.Context, request PolicyContextRequest) (BuiltConversationContext, error) {
	if b == nil {
		return BuiltConversationContext{}, errors.New("policy context builder is not configured")
	}
	if strings.TrimSpace(request.ConversationID) == "" ||
		strings.TrimSpace(request.ResidentID) == "" ||
		strings.TrimSpace(request.RepresentativeRole) == "" {
		return BuiltConversationContext{}, errors.New("server-resolved conversation, resident and representative role are required")
	}
	b.mu.RLock()
	providers := append([]ContextProvider(nil), b.providers...)
	definitions := make(map[string]FactDefinition, len(b.definitions))
	for key, definition := range b.definitions {
		definitions[key] = definition
	}
	b.mu.RUnlock()

	out := BuiltConversationContext{
		Facts:       map[string]any{},
		FactSources: map[string]FactSource{},
		Providers:   make([]string, 0, len(providers)),
	}
	for _, provider := range providers {
		declared := make(map[string]bool, len(provider.FactKeys()))
		for _, key := range provider.FactKeys() {
			if _, ok := definitions[key]; !ok {
				return BuiltConversationContext{}, fmt.Errorf("provider %q declares fact %q missing from the Fact Registry", provider.Name(), key)
			}
			declared[key] = true
		}
		facts, sourceRef, err := provider.LoadFacts(ctx, request)
		if err != nil {
			return BuiltConversationContext{}, fmt.Errorf("provider %q: %w", provider.Name(), err)
		}
		for key, value := range facts {
			if !declared[key] {
				return BuiltConversationContext{}, fmt.Errorf("provider %q returned undeclared fact %q", provider.Name(), key)
			}
			if err := validateFactValue(definitions[key], value); err != nil {
				return BuiltConversationContext{}, fmt.Errorf("provider %q: %w", provider.Name(), err)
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

// loadFactDefinitions refreshes the runtime schema from the active Fact
// Registry. A missing migration/catalog is an error, never an implicit schema.
func (e *Engine) loadFactDefinitions(ctx context.Context) error {
	if e == nil || e.DB == nil || e.ContextBuilder == nil {
		return errors.New("policy Fact Registry database or context builder is unavailable")
	}
	rows, err := e.DB.QueryContext(ctx, `
		SELECT fact_key, value_type, description, owner, normative_status
		FROM public.policy_registry_fact_definitions
		WHERE status = 'active'
		ORDER BY fact_key
	`)
	if err != nil {
		return fmt.Errorf("load active policy Fact Registry definitions: %w", err)
	}
	defer rows.Close()
	definitions := make([]FactDefinition, 0)
	for rows.Next() {
		var definition FactDefinition
		if err := rows.Scan(&definition.Key, &definition.ValueType, &definition.Description, &definition.Owner, &definition.NormativeStatus); err != nil {
			return fmt.Errorf("scan policy Fact Registry definition: %w", err)
		}
		definitions = append(definitions, definition)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate policy Fact Registry definitions: %w", err)
	}
	if err := e.ContextBuilder.ReplaceFactDefinitions(definitions); err != nil {
		return err
	}
	return nil
}

// RefreshConversationContext resolves the conversation's resident and active
// representative from PostgreSQL, asks trusted providers for current facts,
// and atomically replaces the complete fact snapshot. Missing facts stay absent.
func (e *Engine) RefreshConversationContext(ctx context.Context, conversationID string) error {
	if e == nil || e.DB == nil || e.ContextBuilder == nil {
		return errors.New("conversation policy context builder is not configured")
	}
	if err := e.loadFactDefinitions(ctx); err != nil {
		return err
	}
	var request PolicyContextRequest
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
	return e.UpsertConversationContext(ctx, request.ConversationID, request.ResidentID,
		request.RepresentativeRole, built.Facts, built.FactSources, source,
		string(sourceRef), "policy-context-builder")
}
