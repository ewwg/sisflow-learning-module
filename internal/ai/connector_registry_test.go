package ai

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type staticConnectorAssignments []ConnectorSpec

func (s staticConnectorAssignments) ResolveAssignedConnectors(context.Context, Role) ([]ConnectorSpec, error) {
	return append([]ConnectorSpec(nil), s...), nil
}

func TestResolveRoleConnectorToolsUsesOnlyAssignedRegisteredHandlers(t *testing.T) {
	assignments := staticConnectorAssignments{{
		ID: "lookup", Name: "Lookup", Description: "Read-only lookup", HandlerKey: "lookup_handler",
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`),
		OutputSchema: json.RawMessage(`{"type":"object"}`),
	}}
	handlers := NewConnectorHandlerRegistry()
	if err := handlers.Register("lookup_handler", func(context.Context, Role, json.RawMessage) (any, error) { return map[string]bool{"ok": true}, nil }); err != nil {
		t.Fatal(err)
	}
	tools, resolved, err := ResolveRoleConnectorTools(context.Background(), Role("analyst"), assignments, handlers)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Function.Name != "lookup" {
		t.Fatalf("unexpected tools: %#v", tools)
	}
	if _, ok := resolved["lookup"]; !ok {
		t.Fatal("trusted handler was not resolved for assigned connector")
	}
}

func TestResolveRoleConnectorToolsFailsClosedForUnknownHandler(t *testing.T) {
	assignments := staticConnectorAssignments{{
		ID: "db_defined", Name: "DB defined", HandlerKey: "not_registered",
		InputSchema: json.RawMessage(`{"type":"object"}`), OutputSchema: json.RawMessage(`{"type":"object"}`),
	}}
	_, _, err := ResolveRoleConnectorTools(context.Background(), Role("analyst"), assignments, NewConnectorHandlerRegistry())
	if err == nil {
		t.Fatal("expected unknown handler to be rejected")
	}
}

func TestConnectorHandlerRegistryRejectsDuplicateAndNilHandlers(t *testing.T) {
	registry := NewConnectorHandlerRegistry()
	if err := registry.Register("handler", nil); err == nil {
		t.Fatal("expected nil handler rejection")
	}
	handler := func(context.Context, Role, json.RawMessage) (any, error) { return nil, nil }
	if err := registry.Register("handler", handler); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("handler", handler); err == nil {
		t.Fatal("expected duplicate handler rejection")
	}
	if _, ok := registry.Handler("missing"); ok {
		t.Fatal("unexpected handler for missing key")
	}
}

func TestValidateConnectorSpecRejectsNonObjectSchema(t *testing.T) {
	err := validateConnectorSpec(ConnectorSpec{ID: "x", Name: "X", HandlerKey: "x", InputSchema: json.RawMessage(`[]`), OutputSchema: json.RawMessage(`{}`)})
	if err == nil || errors.Is(err, nil) {
		t.Fatal("expected array schema to be rejected")
	}
}
