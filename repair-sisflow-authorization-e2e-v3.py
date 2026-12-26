#!/usr/bin/env python3
"""Repair the missing unknownAllow declaration after the earlier partial repair.
Run from the SisFlow repository root. Source-only; no database or historical rows.
"""
from pathlib import Path
import re
import sys

path = Path('internal/policy/authorization.go')
if not path.is_file():
    raise SystemExit(f'ERROR: missing file: {path}; no changes written')
s = path.read_text(encoding='utf-8')

# Inspect the evaluator state block itself. Do not search the whole file for
# unknownAllow: its later use in the switch does not declare the variable.
pattern = re.compile(
    r'(\tvar \(\n'
    r'(?:(?!\t\)).)*?'
    r'\t\tmatchedAllow \[\]Rule\n'
    r'\t\tmatchedDeny  \[\]Rule\n'
    r')(?:\t\tunknownAllow bool\n)?'
    r'(\t\tunknownDeny  bool\n'
    r'\t\tmissing      = map\[string\]struct\{\}\{\}\n'
    r'\t\))',
    re.S,
)
matches = list(pattern.finditer(s))
if len(matches) != 1:
    raise SystemExit(f'ERROR: expected one authorization evaluator state block, found {len(matches)}; no changes written')
m = matches[0]
block = m.group(0)
if '\t\tunknownAllow bool\n' not in block:
    replacement = m.group(1) + '\t\tunknownAllow bool\n' + m.group(2)
    s = s[:m.start()] + replacement + s[m.end():]
    print('ADDED unknownAllow declaration to evaluator state')
else:
    print('unknownAllow declaration already exists')

# Confirm the unresolved-allow path is tracked, not just referenced in switch.
if 'case AuthorizationAllowed:\n\t\t\t\tunknownAllow = true' not in s:
    old = '''\t\tif len(unresolved) > 0 && rule.Effect == AuthorizationNotAllowed {
\t\t\tunknownDeny = true
\t\t}'''
    new = '''\t\tif len(unresolved) > 0 {
\t\t\tswitch rule.Effect {
\t\t\tcase AuthorizationNotAllowed:
\t\t\t\tunknownDeny = true
\t\t\tcase AuthorizationAllowed:
\t\t\t\tunknownAllow = true
\t\t\t}
\t\t}'''
    if s.count(old) != 1:
        raise SystemExit('ERROR: unresolved-rule tracking is neither fixed nor uniquely patchable; no changes written')
    s = s.replace(old, new, 1)
    print('ADDED unresolved-allow tracking')
else:
    print('unresolved-allow tracking already exists')

# Verify switch use is present exactly once and state declaration exists.
if s.count('case unknownAllow:') != 1:
    raise SystemExit('ERROR: expected exactly one unknownAllow decision branch; no changes written')
if s.count('\t\tunknownAllow bool\n') != 1:
    raise SystemExit('ERROR: unknownAllow declaration is not unique; no changes written')

path.write_text(s, encoding='utf-8', newline='')
print(f'UPDATED {path}')
print('No other files, database records, policy versions, process pins, or historical data were changed.')
print('\nRun:')
print('  gofmt -w internal/policy/authorization.go')
print('  go test ./internal/policy ./internal/ai ./internal/governance -count=1')
