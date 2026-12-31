package ai

import (
	"context"
	"testing"
)

func TestRuntimeDataScopeRequiresExplicitKey(t *testing.T) {
	if _, err := NewRuntimeDataScope("  "); err == nil {
		t.Fatal("empty runtime data scope must be rejected")
	}
	if _, err := (&ContextBuilder{}).Build(context.Background(), ""); err == nil {
		t.Fatal("ContextBuilder must not invent a default data scope")
	}
	if _, err := (&Orchestrator{}).ChatWithDecisionAndEmbeddingForRoleWithScope(
		context.Background(), RuntimeDataScope{}, RoleOwner, nil, Decision{}, nil, "", "", 0,
	); err == nil {
		t.Fatal("Orchestrator must reject an uninitialized data scope")
	}
}

func TestLegacySingleUserDataScopeIsExplicitStorageCompatibilityOnly(t *testing.T) {
	scope := LegacySingleUserDataScope()
	key, err := scope.StorageKey()
	if err != nil {
		t.Fatal(err)
	}
	if key != "local-user" {
		t.Fatalf("unexpected legacy storage key %q", key)
	}
	recipient, err := LegacySingleUserNotificationRecipient().Key()
	if err != nil {
		t.Fatal(err)
	}
	if recipient != "local-user" {
		t.Fatalf("unexpected legacy notification recipient %q", recipient)
	}
}
