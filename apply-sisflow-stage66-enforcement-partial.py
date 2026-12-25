#!/usr/bin/env python3
"""
SisFlow Governance Stage 6.6 partial enforcement migration.

Base: df603db81439ac9d4f3f52db2b06a31ae399c7f6
Scope:
  * enforce Registry decisions in the shared assignment/directive authorization gate
    (loadAuthorizedProcessTx), covering directive.issue and assignment lifecycle calls;
  * enforce Registry decisions for analysis.decide.
This script intentionally does NOT change workflow.start or process.policy.reauthorize.
Those need dedicated preflight / target-policy resolver handling.
"""
from pathlib import Path

ROOT = Path(__file__).resolve().parent

def read(rel):
    p = ROOT / rel
    if not p.exists():
        raise SystemExit(f"Missing file: {rel}")
    return p.read_text(encoding="utf-8")

def write(rel, content):
    (ROOT / rel).write_text(content, encoding="utf-8", newline="\n")

def replace_once(text, old, new, label):
    n = text.count(old)
    if n != 1:
        raise SystemExit(f"{label}: expected exactly one match, found {n}; no files written")
    return text.replace(old, new, 1)

store_path = "internal/governance/store.go"
store = read(store_path)
helper = r'''
// enforceRegistryRequest evaluates the universal Registry exactly once, persists
// the correlated decision, and fails closed on resolver, engine, audit, or
// parity-observation errors. Legacy Policy Engine and IAC results are evidence
// for parity only; they cannot grant access when the Registry denies.
func (s *GraphStore) enforceRegistryRequest(ctx context.Context, request GovernanceRegistryAuthorizationRequest) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("Governance database is not configured")
	}
	if strings.TrimSpace(request.RequestID) == "" {
		request.RequestID = fmt.Sprintf("governance-enforcement:%d:%s:%s:%s",
			time.Now().UTC().UnixNano(), request.Operation, request.ActorID, request.Process.ID)
	}
	var decision GovernanceRegistryAuthorizationDecision
	var registryErr error
	if s.RegistryAuthorizer == nil {
		registryErr = fmt.Errorf("Governance Registry authorizer is not configured")
	} else {
		decision, registryErr = s.RegistryAuthorizer.AuthorizeGovernanceOperation(ctx, request)
	}
	if err := s.ObserveRegistryDecision(ctx, request, decision, registryErr); err != nil {
		return fmt.Errorf("Governance Registry decision/audit persistence failed closed: %w", err)
	}
	if err := governanceRegistryEnforcementError(decision, nil); err != nil {
		return err
	}
	return nil
}
'''
store = replace_once(
    store,
    "// VerifyAuthorizationParitySchema checks that Stage 6.5 durable observations",
    helper + "\n// VerifyAuthorizationParitySchema checks that Stage 6.5 durable observations",
    "insert enforceRegistryRequest"
)

assign_path = "internal/governance/assignments.go"
assign = read(assign_path)
old_denied = '''		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
		s.evaluateRegistryShadow(ctx, registryRequest)
		return p, org, policy, principal, fmt.Errorf("%s denied: %s", command, decision.Reason)'''
new_denied = '''		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
		if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
			return p, org, policy, principal, enforceErr
		}
		return p, org, policy, principal, fmt.Errorf("%s denied: %s", command, decision.Reason)'''
assign = replace_once(assign, old_denied, new_denied, "assignment legacy-deny branch")

old_allowed = '''	registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	s.evaluateRegistryShadow(ctx, registryRequest)
	if iacErr != nil {
		return p, org, policy, principal, iacErr
	}'''
new_allowed = '''	registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return p, org, policy, principal, enforceErr
	}
	if iacErr != nil {
		return p, org, policy, principal, iacErr
	}'''
assign = replace_once(assign, old_allowed, new_allowed, "assignment legacy-allow/IAC branch")

analysis_path = "internal/governance/analysis_decision.go"
analysis = read(analysis_path)
old_analysis_denied = '''	decision := (PolicyEngine{}).Evaluate(policy, principal, "analysis.decide", resource, attrs)
	registryRequest := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Process: p, Operation: "analysis.decide", Resource: resource, Attributes: attrs}
	if !decision.Allowed {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
		s.evaluateRegistryShadow(ctx, registryRequest)
		return Process{}, fmt.Errorf("analysis decision denied: %s", decision.Reason)
	}'''
new_analysis_denied = '''	decision := (PolicyEngine{}).Evaluate(policy, principal, "analysis.decide", resource, attrs)
	registryRequest := GovernanceRegistryAuthorizationRequest{ActorID: participantID, Process: p, Operation: "analysis.decide", Resource: resource, Attributes: attrs}
	if !decision.Allowed {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
		if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
			return Process{}, enforceErr
		}
		return Process{}, fmt.Errorf("analysis decision denied: %s", decision.Reason)
	}'''
analysis = replace_once(analysis, old_analysis_denied, new_analysis_denied, "analysis legacy-deny branch")

old_analysis_allowed = '''	registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	s.evaluateRegistryShadow(ctx, registryRequest)
	if iacErr != nil {
		return Process{}, iacErr
	}'''
new_analysis_allowed = '''	registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return Process{}, enforceErr
	}
	if iacErr != nil {
		return Process{}, iacErr
	}'''
analysis = replace_once(analysis, old_analysis_allowed, new_analysis_allowed, "analysis legacy-allow/IAC branch")

for required in ('"fmt"', '"strings"', '"time"'):
    if required not in store.split("import (",1)[1].split(")",1)[0]:
        raise SystemExit(f"store.go missing required import {required}; no files written")

write(store_path, store)
write(assign_path, assign)
write(analysis_path, analysis)
print("Stage 6.6 Registry Enforcement partial migration applied.")
print("Changed:")
print("  internal/governance/store.go")
print("  internal/governance/assignments.go")
print("  internal/governance/analysis_decision.go")
print("Covered: directive.issue, assignment lifecycle via loadAuthorizedProcessTx, analysis.decide.")
print("Not covered: workflow.start and process.policy.reauthorize.")
print("This is a partial slice, not the complete Stage 6.6 cutover.")
