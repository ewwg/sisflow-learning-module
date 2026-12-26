#!/usr/bin/env python3
"""Correct the Stage 6.7 authorization E2E source fixes.

Baseline: ewwg/sisflow-learning-module @ 327bcda85f6ae8f0891d3fd084059f5caf7548ef
Run from repository root. This edits source/tests only; no database or historical rows.
"""
from pathlib import Path
import re
import sys

ROOT = Path.cwd()

# Prepare all files in memory, validate every target, then write atomically per file.
files = {}
def load(path):
    p = ROOT / path
    if not p.is_file():
        raise SystemExit(f"ERROR: missing file: {path}; no changes written")
    files[path] = p.read_text(encoding="utf-8")
    return files[path]

def exactly_one(path, old, new, label=None):
    src = load(path)
    n = src.count(old)
    if n != 1:
        raise SystemExit(f"ERROR: {path}: expected one {label or 'target'}, found {n}; no changes written")
    files[path] = src.replace(old, new, 1)

def regex_one(path, pattern, replacement, label):
    src = load(path)
    out, n = re.subn(pattern, replacement, src, count=1, flags=re.S)
    if n != 1:
        raise SystemExit(f"ERROR: {path}: expected one {label}, found {n}; no changes written")
    files[path] = out

# 1. Trusted fact derives from canonical server-resolved identities.
exactly_one(
    "internal/ai/governance_target_binding_fact.go",
    '''\t\t// Missing resolver output is explicitly false. The relevant Registry
\t\t// rule therefore cannot match unless a server resolver supplied true.
\t\tsameSubject, ok := request.Resource.Attributes["resource.target.is_subject"].(bool)
\t\tif !ok {
\t\t\tsameSubject = false
\t\t}
''',
    '''\t\t// Subject and Resource identities are resolved by trusted server
\t\t// resolvers. Derive the registered fact from those canonical identities.
\t\tsameSubject := request.Resource.ID == request.Subject.ID
''',
    "target-binding provider implementation",
)

# 2. Remove duplicate fact from resource attributes; provider owns this fact.
path = "internal/ai/governance_process_authorization.go"
exactly_one(path,
    '\t\t"resource.target.is_subject":          ref.TargetID == subject.ID,\n',
    '', "interaction resource duplicate target-binding attribute")
exactly_one(path,
    '\t\tattributes["resource.target.is_subject"] = targetID == subject.ID\n',
    '', "process resource duplicate target-binding attribute")

# 3. Replace provider test function as a unit (whitespace-independent matching).
new_func = '''func TestGovernanceTargetBindingFactProvider(t *testing.T) {
\tprovider := governanceTargetBindingFactProvider{}
\tif provider.Name() != "governance-target-binding-resolver" {
\t\tt.Fatalf("provider name = %q", provider.Name())
\t}
\tif got := provider.FactKeys(); len(got) != 1 || got[0] != "resource.target.is_subject" {
\t\tt.Fatalf("fact keys = %#v", got)
\t}

\ttests := []struct {
\t\tname        string
\t\toperation   string
\t\tsubjectID   string
\t\tresourceID  string
\t\twantPresent bool
\t\twant        bool
\t}{
\t\t{name: "own interaction", operation: "governance.interactions.read", subjectID: "trainer", resourceID: "trainer", wantPresent: true, want: true},
\t\t{name: "not own interaction", operation: "governance.interactions.read", subjectID: "trainer", resourceID: "owner", wantPresent: true, want: false},
\t\t{name: "missing binding fails closed", operation: "governance.interactions.read", subjectID: "trainer", resourceID: "", wantPresent: true, want: false},
\t\t{name: "unrelated operation", operation: "workflow.advance", subjectID: "trainer", resourceID: "trainer", wantPresent: false},
\t}
\tfor _, tt := range tests {
\t\tt.Run(tt.name, func(t *testing.T) {
\t\t\tfacts, source, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
\t\t\t\tOperation: tt.operation,
\t\t\t\tSubject:   policy.AuthorizationSubject{ID: tt.subjectID},
\t\t\t\tResource:  policy.AuthorizationResource{ID: tt.resourceID},
\t\t\t})
\t\t\tif err != nil {
\t\t\t\tt.Fatal(err)
\t\t\t}
\t\t\tvalue, present := facts["resource.target.is_subject"]
\t\t\tif present != tt.wantPresent {
\t\t\t\tt.Fatalf("fact present = %v, want %v", present, tt.wantPresent)
\t\t\t}
\t\t\tif present && value != tt.want {
\t\t\t\tt.Fatalf("fact = %#v, want %v", value, tt.want)
\t\t\t}
\t\t\tif present && source == "" {
\t\t\t\tt.Fatal("fact source reference is empty")
\t\t\t}
\t\t\tif !present && source != "" {
\t\t\t\tt.Fatalf("unexpected source reference %q", source)
\t\t\t}
\t\t})
\t}
}'''
regex_one("internal/ai/governance_target_binding_fact_test.go",
          r"func TestGovernanceTargetBindingFactProvider\(t \*testing\.T\) \{.*?\n\}",
          new_func,
          "Governance target-binding provider test function")

# 4. Unknown allow is indeterminate when it could change the default-deny result.
exactly_one("internal/policy/authorization.go",
'''\tvar (
\t\tmatchedAllow []Rule
\t\tmatchedDeny  []Rule
\t\tunknownDeny  bool
\t\tmissing      = map[string]struct{}{}
\t)
''',
'''\tvar (
\t\tmatchedAllow []Rule
\t\tmatchedDeny  []Rule
\t\tunknownAllow bool
\t\tunknownDeny  bool
\t\tmissing      = map[string]struct{}{}
\t)
''', "authorization evaluator outcome state")
exactly_one("internal/policy/authorization.go",
'''\t\tif len(unresolved) > 0 && rule.Effect == AuthorizationNotAllowed {
\t\t\tunknownDeny = true
\t\t}
''',
'''\t\tif len(unresolved) > 0 {
\t\t\tswitch rule.Effect {
\t\t\tcase AuthorizationNotAllowed:
\t\t\t\tunknownDeny = true
\t\t\tcase AuthorizationAllowed:
\t\t\t\tunknownAllow = true
\t\t\t}
\t\t}
''', "unresolved rule-effect tracking")
exactly_one("internal/policy/authorization.go",
'''\tcase len(matchedAllow) > 0:
\t\tdecision.Outcome = AuthorizationAllowed
\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)
\t\tdecision.Rationale = matchedAllow[0].Rationale
\tdefault:
''',
'''\tcase len(matchedAllow) > 0:
\t\tdecision.Outcome = AuthorizationAllowed
\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)
\t\tdecision.Rationale = matchedAllow[0].Rationale
\tcase unknownAllow:
\t\tdecision.Outcome = AuthorizationIndeterminate
\t\tdecision.Rationale = "Нельзя подтвердить применимость разрешающего правила: отсутствуют необходимые факты."
\tdefault:
''', "authorization decision switch")

# 5. Add regression tests before the existing default-deny test.
new_tests = '''func TestAuthorizationEngineMissingPotentialAllowIsIndeterminate(t *testing.T) {
\treq, rules := authorizationFixture()
\trules.Rules = []Rule{{
\t\tID: "allow-after-process-access", Effect: AuthorizationAllowed, Priority: 10, Order: 0,
\t\tWhen: []Condition{{Path: "resource.process.access", Operator: "equals", Value: true}},
\t\tRationale: "Process access is confirmed.",
\t}}
\tgot, err := (AuthorizationEngine{}).Evaluate(req, rules)
\tif err != nil {
\t\tt.Fatal(err)
\t}
\tif got.Outcome != AuthorizationIndeterminate || len(got.MissingContext) != 1 || got.MissingContext[0] != "resource.process.access" {
\t\tt.Fatalf("missing allow fact must remain indeterminate, not default-deny: %#v", got)
\t}
}

func TestAuthorizationEngineKnownAllowRemainsAllowedWithOtherUnknownAllow(t *testing.T) {
\treq, rules := authorizationFixture()
\trules.Rules = append(rules.Rules, Rule{
\t\tID: "allow-needs-extra-fact", Effect: AuthorizationAllowed, Priority: 20, Order: 2,
\t\tWhen: []Condition{{Path: "facts.extra_approval", Operator: "equals", Value: true}},
\t\tRationale: "Extra approval is present.",
\t})
\tgot, err := (AuthorizationEngine{}).Evaluate(req, rules)
\tif err != nil {
\t\tt.Fatal(err)
\t}
\tif got.Outcome != AuthorizationAllowed {
\t\tt.Fatalf("a separately matched allow must remain sufficient: %#v", got)
\t}
}

'''
exactly_one("internal/policy/authorization_test.go",
            "func TestAuthorizationEngineDefaultsToDeny(t *testing.T) {\n",
            new_tests + "func TestAuthorizationEngineDefaultsToDeny(t *testing.T) {\n",
            "authorization regression-test insertion point")

# Write only after every target in every file has passed validation.
for path, content in files.items():
    (ROOT / path).write_text(content, encoding="utf-8", newline="")
    print(f"UPDATED {path}")

print("\nAll source edits applied. No DB migrations, records, pins, or historical data were changed.")
print("Run:")
print("  gofmt -w internal/ai/governance_target_binding_fact.go internal/ai/governance_target_binding_fact_test.go internal/ai/governance_process_authorization.go internal/policy/authorization.go internal/policy/authorization_test.go")
print("  go test ./internal/policy ./internal/ai ./internal/governance -count=1")
