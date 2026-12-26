#!/usr/bin/env python3
'''Stage 6.7 Registry-authority migration for the pinned SisFlow base.
Exact-match, all-or-nothing file update. No database/history mutation.
'''
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parent
BASE = "4666bc648289b7ef0ca82cba79ad792e89e1820e"
head = subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, capture_output=True, text=True, check=True).stdout.strip()
if head != BASE:
    raise SystemExit(f"Wrong base commit: expected {BASE}, got {head}")

def apply_block(data, path, old, new):
    count = data.count(old)
    if count != 1:
        raise RuntimeError(f"{path}: expected exactly one matching block, found {count}")
    return data.replace(old, new, 1)

files = [
    "internal/governance/analysis_decision.go",
    "internal/governance/store.go",
    "internal/governance/assignments.go",
]
staged = {name: (ROOT / name).read_text(encoding="utf-8") for name in files}

p = "internal/governance/analysis_decision.go"
staged[p] = apply_block(staged[p], p,
'''	if !decision.Allowed {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
		if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
			return Process{}, enforceErr
		}
		return Process{}, fmt.Errorf("analysis decision denied: %s", decision.Reason)
	}
''',
'''	if !decision.Allowed {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
	}
''')
staged[p] = apply_block(staged[p], p,
'''	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return Process{}, enforceErr
	}
	if iacErr != nil {
		return Process{}, iacErr
	}
''',
'''	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	if registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed {
		registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	}
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return Process{}, enforceErr
	}
	// IAC remains parity evidence. The Registry decision is authoritative.
	_ = iacErr
''')

p = "internal/governance/store.go"
staged[p] = apply_block(staged[p], p,
'''	decision := (PolicyEngine{}).Evaluate(policy, principal, command, resource, attributes)
	if !decision.Allowed {
		if enforceRegistry {
			if err := s.enforceRegistryProcessOperation(ctx, registryProcess, principal.ID, command, resource, attributes, GovernanceAuthorizationNotAllowed, "policy_engine", decision.Reason); err != nil {
				return Process{}, err
			}
		} else {
			s.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, GovernanceAuthorizationNotAllowed, "policy_engine", decision.Reason)
		}
		return Process{}, fmt.Errorf("workflow transition denied: %s", decision.Reason)
	}
''',
'''	decision := (PolicyEngine{}).Evaluate(policy, principal, command, resource, attributes)
	legacyOutcome, legacyGate, legacyReason := GovernanceAuthorizationAllowed, "policy_engine", ""
	if !decision.Allowed {
		legacyOutcome, legacyReason = GovernanceAuthorizationNotAllowed, decision.Reason
		if !enforceRegistry {
			s.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason)
			return Process{}, fmt.Errorf("workflow transition denied: %s", decision.Reason)
		}
	}
''')
staged[p] = apply_block(staged[p], p,
'''	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	legacyOutcome, legacyGate, legacyReason := governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if enforceRegistry {
''',
'''	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	if legacyOutcome == GovernanceAuthorizationAllowed || legacyOutcome == "" {
		legacyOutcome, legacyGate, legacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	}
	if enforceRegistry {
''')
staged[p] = apply_block(staged[p], p,
'''	if iacErr != nil {
		return Process{}, iacErr
	}
	if contextPatch == nil {
''',
'''	if iacErr != nil && !enforceRegistry {
		return Process{}, iacErr
	}
	// In Registry Enforcement mode, IAC is parity evidence only.
	if contextPatch == nil {
''')

p = "internal/governance/assignments.go"
staged[p] = apply_block(staged[p], p,
'''	if !decision.Allowed {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
		if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
			return p, org, policy, principal, enforceErr
		}
		return p, org, policy, principal, fmt.Errorf("%s denied: %s", command, decision.Reason)
	}
''',
'''	if !decision.Allowed {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
	}
''')
staged[p] = apply_block(staged[p], p,
'''	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return p, org, policy, principal, enforceErr
	}
	if iacErr != nil {
		return p, org, policy, principal, iacErr
	}
''',
'''	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	if registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed || registryRequest.LegacyOutcome == "" {
		registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	}
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return p, org, policy, principal, enforceErr
	}
	// IAC remains parity evidence. The Registry decision is authoritative.
	_ = iacErr
''')

for name, data in staged.items():
    (ROOT / name).write_text(data, encoding="utf-8", newline="\n")

print("Stage 6.7 Registry-authority migration applied.")
print("Changed: internal/governance/analysis_decision.go, store.go, assignments.go")
print("No historical DB rows, process pins, audit records, or conversation authorization were changed.")
