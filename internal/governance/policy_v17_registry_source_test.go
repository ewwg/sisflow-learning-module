package governance

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type policySourceFixture struct {
	ContractVersion int          `json:"contract_version"`
	GraphID         string       `json:"graph_id"`
	Version         int          `json:"version"`
	Rules           []PolicyRule `json:"rules"`
}

func TestGovernancePolicyV17PreservesV16RulesAndSingleProcessAccessFact(t *testing.T) {
	load := func(name string) policySourceFixture {
		t.Helper()
		raw, err := os.ReadFile("../../governance/examples/v1/" + name)
		if err != nil {
			t.Fatal(err)
		}
		var doc policySourceFixture
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	v16 := load("policy-v16.example.json")
	v17 := load("policy-v17.example.json")
	if v16.GraphID != "sisflow-ai-governance-policy" || v17.GraphID != v16.GraphID || v16.Version != 16 || v17.Version != 17 {
		t.Fatalf("unexpected graph identity: v16=%s@%d v17=%s@%d", v16.GraphID, v16.Version, v17.GraphID, v17.Version)
	}
	if len(v16.Rules) != 179 || len(v17.Rules) != 179 {
		t.Fatalf("rule count: v16=%d v17=%d, want 179", len(v16.Rules), len(v17.Rules))
	}
	if !reflect.DeepEqual(v16.Rules, v17.Rules) {
		t.Fatal("v17 must preserve the exact v16 normative rule array")
	}
	for _, id := range []string{"agent-can-read-assigned-process", "agent-can-read-events-of-assigned-process"} {
		count := 0
		for _, rule := range v17.Rules {
			if rule.ID != id {
				continue
			}
			for _, condition := range rule.Conditions {
				if condition.Path == "resource.process.access" && condition.Operator == "equals" && condition.Value == true {
					count++
				}
			}
		}
		if count != 1 {
			t.Fatalf("rule %s has %d resource.process.access conditions, want exactly 1", id, count)
		}
	}
}
