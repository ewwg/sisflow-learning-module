package policy

import (
	"context"
	"testing"
)

func TestContextBuilderSupportsNewTypedFactsWithoutCodeAllowlist(t *testing.T) {
	b := NewContextBuilder()
	if err := b.RegisterFactDefinition(FactDefinition{
		Key: "resident.current_stage", ValueType: "integer",
		Description: "Current stage resolved by the resident state service.",
		Owner:       "resident-state-service", NormativeStatus: "unverified",
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Register(testConversationContextProvider{
		name: "resident-state", keys: []string{"resident.current_stage"},
		facts: map[string]any{"resident.current_stage": 3}, ref: "resident-state-revision-3",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := b.Build(context.Background(), PolicyContextRequest{
		ConversationID: "conversation-1", ResidentID: "resident-1", RepresentativeRole: "trainer",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Facts["resident.current_stage"] != 3 {
		t.Fatalf("dynamic typed fact was not preserved: %#v", got.Facts)
	}
	if got.FactSources["resident.current_stage"].SourceRef != "resident-state-revision-3" {
		t.Fatalf("dynamic fact provenance was not preserved: %#v", got.FactSources)
	}
}

func TestContextBuilderRejectsProviderFactMissingFromRegistry(t *testing.T) {
	b := NewContextBuilder()
	if err := b.Register(testConversationContextProvider{
		name: "unregistered-source", keys: []string{"resident.unregistered"},
		facts: map[string]any{"resident.unregistered": "x"},
	}); err != nil {
		t.Fatal(err)
	}
	_, err := b.Build(context.Background(), PolicyContextRequest{
		ConversationID: "c", ResidentID: "u", RepresentativeRole: "trainer",
	})
	if err == nil {
		t.Fatal("provider fact missing from Fact Registry was accepted")
	}
}
