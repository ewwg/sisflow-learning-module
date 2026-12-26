#!/usr/bin/env python3
"""Fix Stage 6.7 analysis.decide parity default without changing Registry enforcement."""
from pathlib import Path

path = Path("internal/governance/analysis_decision.go")
if not path.is_file():
    raise SystemExit(f"Run from the SisFlow repository root; missing {path}")

source = path.read_text(encoding="utf-8")
old = """registryRequest := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Process: p, Operation: "analysis.decide", Resource: resource, Attributes: attrs}
\tif !decision.Allowed {"""
new = """registryRequest := GovernanceRegistryAuthorizationRequest{
\t\tActorID: participantID, Process: p, Operation: "analysis.decide",
\t\tResource: resource, LegacyOutcome: GovernanceAuthorizationAllowed,
\t\tLegacyGate: "policy_engine", Attributes: attrs,
\t}
\tif !decision.Allowed {"""
count = source.count(old)
if count != 1:
    raise SystemExit(f"Expected exactly one analysis.decide authorization block; found {count}. No files changed.")

path.write_text(source.replace(old, new, 1), encoding="utf-8", newline="\n")
print("Fixed analysis.decide parity baseline: PolicyEngine allow is now recorded as allowed before IAC projection.")
print("Registry remains authoritative; denied/indeterminate Registry decisions still fail closed.")
