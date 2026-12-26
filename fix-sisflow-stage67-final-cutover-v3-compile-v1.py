#!/usr/bin/env python3
"""Fix compile defects in Stage 6.7 final cutover v3 patch.

Applies only to a working tree where apply-sisflow-stage67-final-cutover-v3.py
has already been applied. Stages all edits before writing any file.
"""
from pathlib import Path

ROOT = Path.cwd()
STAGED = {}

def read(rel):
    p = ROOT / rel
    if not p.is_file():
        raise RuntimeError(f"required file is missing: {rel}")
    return STAGED.get(rel, p.read_text(encoding="utf-8"))

def replace_once(text, old, new, label):
    count = text.count(old)
    if count != 1:
        raise RuntimeError(f"{label}: expected exactly one anchor, found {count}")
    return text.replace(old, new, 1)

# 1. Expose the Registry decision to the caller that writes the process event.
p = "internal/governance/store.go"
s = read(p)
old = '''func (s *GraphStore) enforceRegistryRequest(ctx context.Context, request GovernanceRegistryAuthorizationRequest) error {
\trequest, decision, registryErr := s.evaluateRegistryRequest(ctx, request)
\tif err := s.ObserveRegistryDecision(ctx, request, decision, registryErr); err != nil {
\t\treturn fmt.Errorf("Governance Registry decision/audit persistence failed closed: %w", err)
\t}
\treturn governanceRegistryEnforcementError(decision, nil)
}'''
new = '''func (s *GraphStore) enforceRegistryRequest(ctx context.Context, request GovernanceRegistryAuthorizationRequest) error {
\t_, err := s.enforceRegistryRequestWithDecision(ctx, request)
\treturn err
}

// enforceRegistryRequestWithDecision returns the exact decision already
// evaluated and durably observed, allowing the process event to retain its
// Registry request/rule correlation without evaluating authorization twice.
func (s *GraphStore) enforceRegistryRequestWithDecision(ctx context.Context, request GovernanceRegistryAuthorizationRequest) (GovernanceRegistryAuthorizationDecision, error) {
\trequest, decision, registryErr := s.evaluateRegistryRequest(ctx, request)
\tif err := s.ObserveRegistryDecision(ctx, request, decision, registryErr); err != nil {
\t\treturn decision, fmt.Errorf("Governance Registry decision/audit persistence failed closed: %w", err)
\t}
\tif err := governanceRegistryEnforcementError(decision, nil); err != nil {
\t\treturn decision, err
\t}
\treturn decision, nil
}'''
s = replace_once(s, old, new, "return exact Registry decision")
STAGED[p] = s

# 2. StartProcessWithAuthority has a Registry decision, not a legacy PolicyDecision.
p = "internal/governance/authority_store.go"
s = read(p)
s = replace_once(
    s,
    '"policy_version": policyVersion, "authorization_rule": decision.RuleID}',
    '"policy_version": policyVersion, "authorization_request_id": registryDecision.RequestID, "authorization_rule_ids": registryDecision.MatchedRuleIDs}',
    "use workflow.start Registry decision metadata",
)
# Policy reauthorization must capture the same Registry decision that is enforced.
s = replace_once(
    s,
    'if err = s.enforceRegistryRequest(ctx, reauthRequest); err != nil {\n\t\treturn Process{}, err\n\t}',
    'registryDecision, registryErr := s.enforceRegistryRequestWithDecision(ctx, reauthRequest)\n\tif registryErr != nil {\n\t\treturn Process{}, registryErr\n\t}',
    "capture policy reauthorization Registry decision",
)
s = replace_once(
    s,
    '"reason": reason, "authorization_rule": decision.RuleID}',
    '"reason": reason, "authorization_request_id": registryDecision.RequestID, "authorization_rule_ids": registryDecision.MatchedRuleIDs}',
    "use policy reauthorization Registry decision metadata",
)
STAGED[p] = s

# 3. iacErr is intentionally local to the parity branch and already consumed
# by governanceLegacyOutcomeAfterIAC; remove the stale out-of-scope no-op.
p = "internal/governance/assignments.go"
s = read(p)
s = replace_once(
    s,
    '\t// IAC remains parity evidence. The Registry decision is authoritative.\n\t_ = iacErr\n\treturn p, org, policy, principal, nil',
    '\t// IAC remains parity evidence. The Registry decision is authoritative.\n\treturn p, org, policy, principal, nil',
    "remove out-of-scope IAC error reference",
)
STAGED[p] = s

for rel, content in STAGED.items():
    (ROOT / rel).write_text(content, encoding="utf-8", newline="\n")
print("Applied Stage 6.7 compile correction:")
for rel in STAGED:
    print(f" - {rel}")
