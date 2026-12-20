package policy

import (
	"context"
	"errors"
	"testing"
)

type testConversationContextProvider struct {
	name  string
	keys  []string
	facts map[string]any
	ref   string
	err   error
}

func (p testConversationContextProvider) Name() string       { return p.name }
func (p testConversationContextProvider) FactKeys() []string { return p.keys }
func (p testConversationContextProvider) LoadFacts(context.Context, PolicyContextRequest) (map[string]any, string, error) {
	return p.facts, p.ref, p.err
}

func TestContextBuilderCombinesOnlyDeclaredServerFacts(t *testing.T) {
	b := NewContextBuilder()
	if err := b.Register(testConversationContextProvider{
		name: "resident-mode", keys: []string{"resident.exit_allowed"},
		facts: map[string]any{"resident.exit_allowed": true}, ref: "mode-revision-7",
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Register(testConversationContextProvider{
		name: "procedure-state", keys: []string{"procedures.blocking_contact"},
		facts: map[string]any{"procedures.blocking_contact": false}, ref: "procedure-snapshot-12",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := b.Build(context.Background(), ConversationContextRequest{
		ConversationID: "conversation-1", ResidentID: "resident-1", RepresentativeRole: "trainer",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Facts["resident.exit_allowed"] != true || got.Facts["procedures.blocking_contact"] != false {
		t.Fatalf("unexpected facts: %#v", got.Facts)
	}
	if _, ok := got.Facts["access.exit_allowed"]; ok {
		t.Fatal("builder invented a fact without a provider")
	}
	if got.FactSources["resident.exit_allowed"].SourceRef != "mode-revision-7" {
		t.Fatalf("fact provenance was not preserved: %#v", got.FactSources)
	}
}

func TestContextBuilderRejectsOverlappingFactOwnership(t *testing.T) {
	b := NewContextBuilder()
	if err := b.Register(testConversationContextProvider{name: "one", keys: []string{"resident.exit_allowed"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.Register(testConversationContextProvider{name: "two", keys: []string{"resident.exit_allowed"}}); err == nil {
		t.Fatal("overlapping fact ownership accepted")
	}
}

func TestContextBuilderRejectsUndeclaredAndNonBooleanFacts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		facts map[string]any
	}{
		{name: "undeclared", facts: map[string]any{"access.exit_allowed": true}},
		{name: "non-boolean", facts: map[string]any{"resident.exit_allowed": "yes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := NewContextBuilder()
			if err := b.Register(testConversationContextProvider{
				name: "provider", keys: []string{"resident.exit_allowed"}, facts: tc.facts,
			}); err != nil {
				t.Fatal(err)
			}
			_, err := b.Build(context.Background(), ConversationContextRequest{
				ConversationID: "c", ResidentID: "u", RepresentativeRole: "trainer",
			})
			if err == nil {
				t.Fatal("invalid provider output accepted")
			}
		})
	}
}

func TestContextBuilderPropagatesProviderErrors(t *testing.T) {
	b := NewContextBuilder()
	want := errors.New("source unavailable")
	if err := b.Register(testConversationContextProvider{
		name: "access-order", keys: []string{"access.exit_allowed"}, err: want,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := b.Build(context.Background(), ConversationContextRequest{
		ConversationID: "c", ResidentID: "u", RepresentativeRole: "trainer",
	})
	if !errors.Is(err, want) {
		t.Fatalf("expected provider error %v, got %v", want, err)
	}
}

func TestContextBuilderRequiresServerResolvedIdentity(t *testing.T) {
	b := NewContextBuilder()
	_, err := b.Build(context.Background(), ConversationContextRequest{})
	if err == nil {
		t.Fatal("empty identity accepted")
	}
}

func TestBuiltInPolicyFactsReflectApprovedNormativeStatus(t *testing.T) {
	b := NewContextBuilder()
	for _, key := range []string{
		"resident.exit_allowed",
		"representative.can_end_contact",
		"access.exit_allowed",
		"procedures.blocking_contact",
	} {
		definition, ok := b.definitions[key]
		if !ok {
			t.Fatalf("built-in fact %q is missing", key)
		}
		if definition.NormativeStatus != "approved" {
			t.Errorf("fact %q normative status=%q, want approved", key, definition.NormativeStatus)
		}
	}
}
