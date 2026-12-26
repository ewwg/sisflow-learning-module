#!/usr/bin/env python3
"""Apply the two authorization E2E corrections on the SisFlow repository.

1. Resolve resource.target.is_subject from the already server-resolved subject
   and target identities, avoiding a duplicate trusted-fact/resource attribute.
2. Preserve three-valued semantics for an unresolved allow rule: if no known
   allow or deny decides the request, an unresolved allow yields indeterminate,
   not the default not_allowed outcome.

Source baseline: ewwg/sisflow-learning-module commit
327bcda85f6ae8f0891d3fd084059f5caf7548ef.
Run from the repository root. No database or historical records are modified.
"""
from pathlib import Path
import hashlib
import sys

BASE = Path.cwd()

def replace_once(path: str, old: str, new: str) -> None:
    p = BASE / path
    if not p.is_file():
        raise SystemExit(f"ERROR: missing file: {path}")
    s = p.read_text(encoding="utf-8")
    count = s.count(old)
    if count != 1:
        raise SystemExit(f"ERROR: expected exactly one target in {path}, found {count}; no changes written")
    p.write_text(s.replace(old, new, 1), encoding="utf-8", newline="")
    print(f"UPDATED {path}")

# First edit is performed only after every target is validated in-memory.
changes = {
"internal/ai/governance_target_binding_fact.go": (
'''\t\t// Missing resolver output is explicitly false. The relevant Registry
\t\t// rule therefore cannot match unless a server resolver supplied true.
\t\tsameSubject, ok := request.Resource.Attributes["resource.target.is_subject"].(bool)
\t\tif !ok {
\t\t\tsameSubject = false
\t\t}
''',
'''\t\t// Subject and Resource identities were resolved by trusted server
\t\t// resolvers. Derive the registered fact from those canonical identities
\t\t// rather than copying the same fact from Resource.Attributes: the
\t\t// AuthorizationService stores provider facts separately and rejects
\t\t// duplicate fact keys across those channels.
\t\tsameSubject := request.Resource.ID == request.Subject.ID
'''),
"internal/ai/governance_target_binding_fact_test.go": (
'''\t\ttests := []struct {
\t\tname        string
\t\toperation   string
\t\tattrs       map[string]any
\t\twantPresent bool
\t\twant        bool
\t}{
\t\t{name: "own interaction", operation: "governance.interactions.read", attrs: map[string]any{"resource.target.is_subject": true}, wantPresent: true, want: true},
\t\t{name: "not own interaction", operation: "governance.interactions.read", attrs: map[string]any{"resource.target.is_subject": false}, wantPresent: true, want: false},
\t\t{name: "missing binding fails closed", operation: "governance.interactions.read", attrs: map[string]any{}, wantPresent: true, want: false},
\t\t{name: "unrelated operation", operation: "workflow.advance", attrs: map[string]any{}, wantPresent: false},
\t}
''',
'''\ttests := []struct {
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
'''),
"internal/ai/governance_target_binding_fact_test.go#call": (
'''\t\t\tfacts, source, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
\t\t\t\tOperation: tt.operation,
\t\t\t\tSubject:   policy.AuthorizationSubject{ID: "trainer"},
\t\t\t\tResource:  policy.AuthorizationResource{ID: "trainer", Attributes: tt.attrs},
\t\t\t})
''',
'''\t\t\tfacts, source, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
\t\t\t\tOperation: tt.operation,
\t\t\t\tSubject:   policy.AuthorizationSubject{ID: tt.subjectID},
\t\t\t\tResource:  policy.AuthorizationResource{ID: tt.resourceID},
\t\t\t})
'''),
"internal/policy/authorization.go": (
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
'''),
"internal/policy/authorization.go#unknown": (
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
'''),
"internal/policy/authorization.go#switch": (
'''\tcase unknownDeny:
\t\tdecision.Outcome = AuthorizationIndeterminate
\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)
\t\tdecision.Rationale = "Нельзя подтвердить отсутствие запрещающего правила: отсутствуют необходимые факты."
\tcase len(matchedAllow) > 0:
''',
'''\tcase unknownDeny:
\t\tdecision.Outcome = AuthorizationIndeterminate
\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)
\t\tdecision.Rationale = "Нельзя подтвердить отсутствие запрещающего правила: отсутствуют необходимые факты."
\tcase len(matchedAllow) > 0:
'''),
}

# Validate all edit targets and uniqueness before writing any file.
for key, (old, new) in changes.items():
    if key.endswith("#call") or key.endswith("#unknown") or key.endswith("#switch"):
        path = key.split("#", 1)[0]
    else:
        path = key
    p = BASE / path
    if not p.is_file():
        raise SystemExit(f"ERROR: missing file: {path}")
    count = p.read_text(encoding="utf-8").count(old)
    if count != 1:
        raise SystemExit(f"ERROR: expected exactly one target in {path}, found {count}; no changes written")

# For the decision switch, add unresolved-allow handling after a known allow
# has had precedence. An unresolved allow only changes default-deny to unknown.
old_switch, _ = changes["internal/policy/authorization.go#switch"]
new_switch = old_switch.replace(
'''\tcase len(matchedAllow) > 0:
''',
'''\tcase len(matchedAllow) > 0:
''', 1)
# Insert the new branch after the complete matched-allow branch using a separate
# stable anchor to preserve deny-overrides and known-allow precedence.
switch_tail_old = '''\tcase len(matchedAllow) > 0:
\t\tdecision.Outcome = AuthorizationAllowed
\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)
\t\tdecision.Rationale = matchedAllow[0].Rationale
\tdefault:
'''
switch_tail_new = '''\tcase len(matchedAllow) > 0:
\t\tdecision.Outcome = AuthorizationAllowed
\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)
\t\tdecision.Rationale = matchedAllow[0].Rationale
\tcase unknownAllow:
\t\tdecision.Outcome = AuthorizationIndeterminate
\t\tdecision.Rationale = "Нельзя подтвердить применимость разрешающего правила: отсутствуют необходимые факты."
\tdefault:
'''
p = BASE / "internal/policy/authorization.go"
s = p.read_text(encoding="utf-8")
if s.count(switch_tail_old) != 1:
    raise SystemExit("ERROR: expected exactly one authorization outcome switch tail; no changes written")

# Add explicit regression tests for unknown allow behavior.
test_path = BASE / "internal/policy/authorization_test.go"
test_src = test_path.read_text(encoding="utf-8")
anchor = '''func TestAuthorizationEngineDefaultsToDeny(t *testing.T) {
'''
new_tests = '''func TestAuthorizationEngineMissingPotentialAllowIsIndeterminate(t *testing.T) {
\treq, rules := authorizationFixture()
\trules.Rules = []Rule{{
\t\tID: "allow-after-process-access", Effect: "allowed", Priority: 10, Order: 0,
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
\t\tID: "allow-needs-extra-fact", Effect: "allowed", Priority: 20, Order: 2,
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
if test_src.count(anchor) != 1:
    raise SystemExit("ERROR: could not locate authorization test insertion point; no changes written")

# Commit the prepared source transformations.
for key, (old, new) in changes.items():
    path = key.split("#", 1)[0]
    p = BASE / path
    s = p.read_text(encoding="utf-8")
    p.write_text(s.replace(old, new, 1), encoding="utf-8", newline="")
    print(f"UPDATED {path}")
p.write_text(p.read_text(encoding="utf-8").replace(switch_tail_old, switch_tail_new, 1), encoding="utf-8", newline="")
print("UPDATED internal/policy/authorization.go (unknown allow outcome)")
test_path.write_text(test_src.replace(anchor, new_tests + anchor, 1), encoding="utf-8", newline="")
print("UPDATED internal/policy/authorization_test.go")

print("\nDone. Run: gofmt -w internal/ai/governance_target_binding_fact.go internal/ai/governance_target_binding_fact_test.go internal/policy/authorization.go internal/policy/authorization_test.go")
print("Then: go test ./internal/policy ./internal/ai ./internal/governance -count=1")
