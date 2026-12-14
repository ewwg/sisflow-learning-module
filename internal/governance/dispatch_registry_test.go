package governance

import (
	"context"
	"testing"
)

type registryTestExecutor struct{ name string }

func (e registryTestExecutor) Execute(context.Context, ExecutionRequest) (ExecutionOutcome, error) {
	return ExecutionOutcome{Result: []byte(`{"executor":"` + e.name + `"}`)}, nil
}

func TestExecutorRegistryUsesUniversalDefault(t *testing.T) {
	registry := NewExecutorRegistry()
	universal := registryTestExecutor{name: "universal"}
	if err := registry.RegisterDefault(universal); err != nil {
		t.Fatal(err)
	}
	got, ok := registry.lookup("new-agent-added-in-organization-graph")
	if !ok {
		t.Fatal("new participant did not resolve to universal executor")
	}
	if got.(registryTestExecutor).name != "universal" {
		t.Fatal("unexpected default executor")
	}
}

func TestExecutorRegistryExplicitExecutorOverridesDefault(t *testing.T) {
	registry := NewExecutorRegistry()
	if err := registry.RegisterDefault(registryTestExecutor{name: "universal"}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("sissy", registryTestExecutor{name: "learning-runtime"}); err != nil {
		t.Fatal(err)
	}
	got, ok := registry.lookup("sissy")
	if !ok {
		t.Fatal("explicit executor was not found")
	}
	if got.(registryTestExecutor).name != "learning-runtime" {
		t.Fatal("default executor overrode explicit Learning Runtime executor")
	}
}
