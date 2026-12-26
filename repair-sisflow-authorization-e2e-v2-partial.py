#!/usr/bin/env python3
"""Repair the partial application of fix-sisflow-authorization-e2e-v2.py.
Run from the SisFlow repository root. Source-only; no database or historical rows.
"""
from pathlib import Path
import sys

ROOT = Path.cwd()

def read(rel):
    p = ROOT / rel
    if not p.is_file():
        raise SystemExit(f"ERROR: missing file {rel}; no changes written")
    return p.read_text(encoding="utf-8")

changes = {}

# authorization.go: repair all three evaluator edits that the previous script
# accidentally failed to retain because its helper reloaded the original file.
rel = "internal/policy/authorization.go"
s = read(rel)
if "unknownAllow" not in s:
    old = '''\tvar (\n\t\tmatchedAllow []Rule\n\t\tmatchedDeny  []Rule\n\t\tunknownDeny  bool\n\t\tmissing      = map[string]struct{}{}\n\t)'''
    new = '''\tvar (\n\t\tmatchedAllow []Rule\n\t\tmatchedDeny  []Rule\n\t\tunknownAllow bool\n\t\tunknownDeny  bool\n\t\tmissing      = map[string]struct{}{}\n\t)'''
    if s.count(old) != 1:
        raise SystemExit(f"ERROR: {rel}: cannot uniquely locate evaluator state; no changes written")
    s = s.replace(old, new, 1)

old = '''\t\tif len(unresolved) > 0 && rule.Effect == AuthorizationNotAllowed {\n\t\t\tunknownDeny = true\n\t\t}'''
new = '''\t\tif len(unresolved) > 0 {\n\t\t\tswitch rule.Effect {\n\t\t\tcase AuthorizationNotAllowed:\n\t\t\t\tunknownDeny = true\n\t\t\tcase AuthorizationAllowed:\n\t\t\t\tunknownAllow = true\n\t\t\t}\n\t\t}'''
if old in s:
    s = s.replace(old, new, 1)
elif 'case AuthorizationAllowed:\n\t\t\t\tunknownAllow = true' not in s:
    raise SystemExit(f"ERROR: {rel}: cannot uniquely locate unresolved-rule tracking; no changes written")

if 'case unknownAllow:' not in s:
    old = '''\tcase len(matchedAllow) > 0:\n\t\tdecision.Outcome = AuthorizationAllowed\n\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)\n\t\tdecision.Rationale = matchedAllow[0].Rationale\n\tdefault:'''
    new = '''\tcase len(matchedAllow) > 0:\n\t\tdecision.Outcome = AuthorizationAllowed\n\t\tdecision.MatchedRuleIDs = ruleIDs(matchedAllow)\n\t\tdecision.Rationale = matchedAllow[0].Rationale\n\tcase unknownAllow:\n\t\tdecision.Outcome = AuthorizationIndeterminate\n\t\tdecision.Rationale = "Нельзя подтвердить применимость разрешающего правила: отсутствуют необходимые факты."\n\tdefault:'''
    if s.count(old) != 1:
        raise SystemExit(f"ERROR: {rel}: cannot uniquely locate decision switch; no changes written")
    s = s.replace(old, new, 1)
changes[rel] = s

# governance_process_authorization.go: v2's repeated reload meant only the
# second of these two deletions was retained. Remove either duplicate safely.
rel = "internal/ai/governance_process_authorization.go"
s = read(rel)
for fragment, label in [
    ('\t\t"resource.target.is_subject":          ref.TargetID == subject.ID,\n', 'interaction resolver target-binding attribute'),
    ('\t\tattributes["resource.target.is_subject"] = targetID == subject.ID\n', 'process resolver target-binding attribute'),
]:
    if fragment in s:
        s = s.replace(fragment, '', 1)
changes[rel] = s

# All validation is complete before writing either file.
for rel, content in changes.items():
    (ROOT / rel).write_text(content, encoding="utf-8", newline="")
    print(f"UPDATED {rel}")

print("\nRepair applied. No DB migrations, records, pins, or historical data were changed.")
print("Run:")
print("  gofmt -w internal/ai/governance_process_authorization.go internal/policy/authorization.go")
print("  go test ./internal/policy ./internal/ai ./internal/governance -count=1")
