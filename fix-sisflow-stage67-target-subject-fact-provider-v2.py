#!/usr/bin/env python3
"""Register the trusted provider for resource.target.is_subject (Stage 6.7)."""
from pathlib import Path
import hashlib

ROOT = Path.cwd()
source = ROOT / "internal/ai/governance_process_authorization.go"
provider = ROOT / "internal/ai/governance_target_binding_fact.go"
test = ROOT / "internal/ai/governance_target_binding_fact_test.go"
migration = ROOT / "db/migrations/20261226_01_governance_policy_registry_v4.sql"

for p in (source, migration):
    if not p.is_file():
        raise SystemExit(f"ERROR: required file is missing: {p.relative_to(ROOT)}")
if provider.exists() or test.exists():
    raise SystemExit("ERROR: target-binding provider patch appears to be already applied; no files changed")

s = source.read_text(encoding="utf-8")
anchor = '''\tif err := iac.RegisterGovernanceProcessAccessFactProvider(service, db); err != nil {\n\t\treturn nil, fmt.Errorf("register Governance process access fact provider: %w", err)\n\t}\n\treturn &governanceProcessReadAuthorizer{service: service}, nil\n'''
replacement = '''\tif err := iac.RegisterGovernanceProcessAccessFactProvider(service, db); err != nil {\n\t\treturn nil, fmt.Errorf("register Governance process access fact provider: %w", err)\n\t}\n\tif err := registerGovernanceTargetBindingFactProvider(service); err != nil {\n\t\treturn nil, fmt.Errorf("register Governance target-binding fact provider: %w", err)\n\t}\n\treturn &governanceProcessReadAuthorizer{service: service}, nil\n'''
if s.count(anchor) != 1:
    raise SystemExit(f"ERROR: expected exactly one authorizer registration anchor, found {s.count(anchor)}; no files changed")
if '"resource.target.is_subject":          ref.TargetID == subject.ID' not in s:
    raise SystemExit("ERROR: interaction resolver does not derive target binding from trusted identities; no files changed")
if 'attributes["resource.target.is_subject"] = targetID == subject.ID' not in s:
    raise SystemExit("ERROR: process resolver does not derive target binding from trusted identities; no files changed")
ms = migration.read_text(encoding="utf-8")
if "'resource.target.is_subject','boolean'" not in ms or "'governance-target-binding-resolver'" not in ms:
    raise SystemExit("ERROR: Registry migration does not declare the expected target-binding fact owner; no files changed")

provider_text = r'''package ai

import (
    "context"
    "fmt"

    "github.com/sisflow/learning-module/internal/policy"
)

// governanceTargetBindingFactProvider promotes the target binding computed by
// the server-side Governance resource resolver into the typed Fact Registry.
// It never reads request attributes or model/user supplied claims.
type governanceTargetBindingFactProvider struct{}

func (governanceTargetBindingFactProvider) Name() string {
    return "governance-target-binding-resolver"
}

func (governanceTargetBindingFactProvider) FactKeys() []string {
    return []string{"resource.target.is_subject"}
}

func (governanceTargetBindingFactProvider) LoadAuthorizationFacts(_ context.Context, request policy.AuthorizationFactContext) (map[string]any, string, error) {
    switch request.Operation {
    case "assignment.read", "assignment.schedule.create", "governance.interactions.read":
        // Missing resolver output is explicitly false. The relevant Registry
        // rule therefore cannot match unless a server resolver supplied true.
        sameSubject, ok := request.Resource.Attributes["resource.target.is_subject"].(bool)
        if !ok {
            sameSubject = false
        }
        source := fmt.Sprintf("governance-target-binding:%s:%s:%s", request.Operation, request.Subject.ID, request.Resource.ID)
        return map[string]any{"resource.target.is_subject": sameSubject}, source, nil
    default:
        // Do not manufacture a fact for operations whose resource has no target.
        return map[string]any{}, "", nil
    }
}

func registerGovernanceTargetBindingFactProvider(service *policy.AuthorizationService) error {
    if service == nil {
        return fmt.Errorf("authorization service is required")
    }
    for _, existing := range service.FactProviders {
        if existing != nil && existing.Name() == (governanceTargetBindingFactProvider{}).Name() {
            return fmt.Errorf("Governance target-binding fact provider is already registered")
        }
    }
    service.FactProviders = append(service.FactProviders, governanceTargetBindingFactProvider{})
    return nil
}
'''

test_text = r'''package ai

import (
    "context"
    "testing"

    "github.com/sisflow/learning-module/internal/policy"
)

func TestGovernanceTargetBindingFactProvider(t *testing.T) {
    provider := governanceTargetBindingFactProvider{}
    if provider.Name() != "governance-target-binding-resolver" {
        t.Fatalf("provider name = %q", provider.Name())
    }
    if got := provider.FactKeys(); len(got) != 1 || got[0] != "resource.target.is_subject" {
        t.Fatalf("fact keys = %#v", got)
    }

    tests := []struct {
        name string
        operation string
        attrs map[string]any
        wantPresent bool
        want bool
    }{
        {name: "own interaction", operation: "governance.interactions.read", attrs: map[string]any{"resource.target.is_subject": true}, wantPresent: true, want: true},
        {name: "not own interaction", operation: "governance.interactions.read", attrs: map[string]any{"resource.target.is_subject": false}, wantPresent: true, want: false},
        {name: "missing binding fails closed", operation: "governance.interactions.read", attrs: map[string]any{}, wantPresent: true, want: false},
        {name: "unrelated operation", operation: "workflow.advance", attrs: map[string]any{}, wantPresent: false},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            facts, source, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
                Operation: tt.operation,
                Subject: policy.AuthorizationSubject{ID: "trainer"},
                Resource: policy.AuthorizationResource{ID: "trainer", Attributes: tt.attrs},
            })
            if err != nil { t.Fatal(err) }
            value, present := facts["resource.target.is_subject"]
            if present != tt.wantPresent { t.Fatalf("fact present = %v, want %v", present, tt.wantPresent) }
            if present && value != tt.want { t.Fatalf("fact = %#v, want %v", value, tt.want) }
            if present && source == "" { t.Fatal("fact source reference is empty") }
            if !present && source != "" { t.Fatalf("unexpected source reference %q", source) }
        })
    }
}

func TestRegisterGovernanceTargetBindingFactProvider(t *testing.T) {
    service := &policy.AuthorizationService{}
    if err := registerGovernanceTargetBindingFactProvider(service); err != nil { t.Fatal(err) }
    if len(service.FactProviders) != 1 { t.Fatalf("providers = %d, want 1", len(service.FactProviders)) }
    if err := registerGovernanceTargetBindingFactProvider(service); err == nil { t.Fatal("expected duplicate registration to fail") }
}
'''

# All validations are complete. Write the three-file patch atomically per file.
source.write_text(s.replace(anchor, replacement, 1), encoding="utf-8", newline="")
provider.write_text(provider_text, encoding="utf-8", newline="")
test.write_text(test_text, encoding="utf-8", newline="")
for p in (source, provider, test):
    print(f"UPDATED {p.relative_to(ROOT)} sha256={hashlib.sha256(p.read_bytes()).hexdigest()}")
print("OK: registered typed server-resolved target-binding fact provider")
