from pathlib import Path
import hashlib
import sys

ROOT = Path.cwd()
STORE = ROOT / "internal/governance/store.go"
AUTHORITY = ROOT / "internal/governance/authority_store.go"
TEST = ROOT / "internal/governance/authority_store_registry_enforcement_test.go"

for p in (STORE, AUTHORITY):
    if not p.is_file():
        raise SystemExit(f"Required source file not found: {p.relative_to(ROOT)}")
if TEST.exists():
    raise SystemExit(f"Refusing to overwrite existing file: {TEST.relative_to(ROOT)}")

store = STORE.read_text(encoding="utf-8")
authority = AUTHORITY.read_text(encoding="utf-8")

# Stage 6.6.1 must already be applied. This method persists the exact Registry
# decision without re-running AuthorizationService and is used by process.read.
if "func (s *GraphStore) ObserveRegistryDecision(" not in store:
    raise SystemExit("Stage 6.6.1 is not present: ObserveRegistryDecision was not found in store.go")

old_sig = '''func (s *GraphStore) AdvanceProcess(ctx context.Context, processID, command string, principal Principal, policy PolicyGraph, resource string, attributes, contextPatch map[string]any) (Process, error) {
'''
new_sig = '''func (s *GraphStore) AdvanceProcess(ctx context.Context, processID, command string, principal Principal, policy PolicyGraph, resource string, attributes, contextPatch map[string]any) (Process, error) {
	// Direct legacy callers retain their existing path. Runtime-authorized
	// transitions enter through AdvanceProcessWithAuthority below.
	return s.advanceProcess(ctx, processID, command, principal, policy, resource, attributes, contextPatch, false)
}

func (s *GraphStore) advanceProcess(ctx context.Context, processID, command string, principal Principal, policy PolicyGraph, resource string, attributes, contextPatch map[string]any, enforceRegistry bool) (Process, error) {
'''
if store.count(old_sig) != 1:
    raise SystemExit("Could not uniquely locate AdvanceProcess signature")
store = store.replace(old_sig, new_sig, 1)

old_policy_gate = '''	decision := (PolicyEngine{}).Evaluate(policy, principal, command, resource, attributes)
	if !decision.Allowed {
		s.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, GovernanceAuthorizationNotAllowed, "policy_engine", decision.Reason)
		return Process{}, fmt.Errorf("workflow transition denied: %s", decision.Reason)
	}
	iacRequest := IACAccessRequest{SubjectID: principal.ID, OperationID: command, ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attributes, OrganizationGraphID: principal.OrganizationGraphID, OrganizationVersion: principal.OrganizationVersion, PolicyGraphID: policy.ID, PolicyVersion: policy.Version}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	legacyOutcome, legacyGate, legacyReason := governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	s.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason)
	if iacErr != nil {
		return Process{}, iacErr
	}
'''
new_policy_gate = '''	var registryProcess Process
	if enforceRegistry {
		var err error
		registryProcess, err = s.GetProcess(ctx, processID)
		if err != nil {
			return Process{}, fmt.Errorf("load process before Registry authorization: %w", err)
		}
	}

	decision := (PolicyEngine{}).Evaluate(policy, principal, command, resource, attributes)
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
	iacRequest := IACAccessRequest{SubjectID: principal.ID, OperationID: command, ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attributes, OrganizationGraphID: principal.OrganizationGraphID, OrganizationVersion: principal.OrganizationVersion, PolicyGraphID: policy.ID, PolicyVersion: policy.Version}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	legacyOutcome, legacyGate, legacyReason := governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if enforceRegistry {
		if err := s.enforceRegistryProcessOperation(ctx, registryProcess, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason); err != nil {
			return Process{}, err
		}
	} else {
		s.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason)
	}
	if iacErr != nil {
		return Process{}, iacErr
	}
'''
if store.count(old_policy_gate) != 1:
    raise SystemExit("Could not uniquely locate the legacy Policy Engine/IAC gate in AdvanceProcess")
store = store.replace(old_policy_gate, new_policy_gate, 1)

helper_anchor = '''// analysis is a reserved Governance namespace. It may only be changed
'''
helper = '''// enforceRegistryProcessOperation makes the Registry decision authoritative
// for a pinned, existing process operation. The legacy result is recorded only
// for parity; it cannot grant access when the Registry denies or is indeterminate.
func (s *GraphStore) enforceRegistryProcessOperation(ctx context.Context, process Process, actor, operation, resource string, attributes map[string]any, legacyOutcome, legacyGate, legacyReason string) error {
	request := GovernanceRegistryAuthorizationRequest{
		ActorID: actor, Process: process, Operation: operation, Resource: resource,
		LegacyOutcome: legacyOutcome, LegacyGate: legacyGate, LegacyReason: legacyReason,
		RequestID: fmt.Sprintf("governance-enforcement:%d:%s:%s", time.Now().UTC().UnixNano(), process.ID, operation),
		Attributes: attributes,
	}
	var registryDecision GovernanceRegistryAuthorizationDecision
	var registryErr error
	if s == nil || s.RegistryAuthorizer == nil {
		registryErr = fmt.Errorf("Governance Registry authorizer is not configured")
	} else {
		registryDecision, registryErr = s.RegistryAuthorizer.AuthorizeGovernanceOperation(ctx, request)
	}
	if err := s.ObserveRegistryDecision(ctx, request, registryDecision, registryErr); err != nil {
		return fmt.Errorf("Governance Registry enforcement failed closed: %w", err)
	}
	if err := governanceRegistryEnforcementError(registryDecision, registryErr); err != nil {
		return err
	}
	return nil
}

func governanceRegistryEnforcementError(decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if registryErr != nil {
		return fmt.Errorf("Governance Registry evaluation failed closed: %w", registryErr)
	}
	switch decision.Outcome {
	case GovernanceAuthorizationAllowed:
		return nil
	case GovernanceAuthorizationNotAllowed:
		return fmt.Errorf("Governance Registry denied operation: %s", decision.Rationale)
	case GovernanceAuthorizationIndeterminate:
		return fmt.Errorf("Governance Registry decision is indeterminate; operation denied: %s", decision.Rationale)
	default:
		return fmt.Errorf("Governance Registry returned invalid authorization outcome %q", decision.Outcome)
	}
}

'''
if store.count(helper_anchor) != 1:
    raise SystemExit("Could not uniquely locate insertion point for Registry enforcement helpers")
store = store.replace(helper_anchor, helper + helper_anchor, 1)

old_call = '''	return s.AdvanceProcess(ctx, processID, command, principal, policy, resource, attributes, contextPatch)
'''
new_call = '''	// Participant-initiated transitions are Registry-enforced. The Dispatch-
	// owned assignment -> execution transition remains on its separate trusted
	// internal path and is not silently folded into this cutover slice.
	return s.advanceProcess(ctx, processID, command, principal, policy, resource, attributes, contextPatch, !dispatchInternal)
'''
if authority.count(old_call) != 1:
    raise SystemExit("Could not uniquely locate AdvanceProcess call in advanceProcessWithAuthority")
authority = authority.replace(old_call, new_call, 1)

test = '''package governance

import "testing"

func TestGovernanceRegistryEnforcementErrorFailsClosed(t *testing.T) {
	tests := []struct {
		name       string
		decision   GovernanceRegistryAuthorizationDecision
		wantErr    bool
	}{
		{name: "allowed", decision: GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationAllowed}},
		{name: "denied", decision: GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationNotAllowed, Rationale: "rule denied"}, wantErr: true},
		{name: "indeterminate", decision: GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationIndeterminate, Rationale: "missing fact"}, wantErr: true},
		{name: "invalid outcome", decision: GovernanceRegistryAuthorizationDecision{Outcome: "unknown"}, wantErr: true},
		{name: "empty outcome", decision: GovernanceRegistryAuthorizationDecision{}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := governanceRegistryEnforcementError(tc.decision, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestGovernanceRegistryEnforcementEvaluationErrorFailsClosed(t *testing.T) {
	if err := governanceRegistryEnforcementError(GovernanceRegistryAuthorizationDecision{Outcome: GovernanceAuthorizationAllowed}, errTestRegistryUnavailable{}); err == nil {
		t.Fatal("Registry evaluation error unexpectedly allowed operation")
	}
}

type errTestRegistryUnavailable struct{}

func (errTestRegistryUnavailable) Error() string { return "Registry unavailable" }
'''

# Write only after every anchor and prerequisite has been validated.
STORE.write_text(store, encoding="utf-8", newline="\n")
AUTHORITY.write_text(authority, encoding="utf-8", newline="\n")
TEST.write_text(test, encoding="utf-8", newline="\n")

print("Stage 6.6.2 workflow.advance Enforcement slice applied.")
print("Changed files:")
print("  internal/governance/store.go")
print("  internal/governance/authority_store.go")
print("  internal/governance/authority_store_registry_enforcement_test.go")
print("Scope: participant-initiated AdvanceProcessWithAuthority only.")
print("Dispatch-owned assignment -> execution remains on its separate trusted path.")
print("workflow.start is intentionally not changed in this slice; it requires a preflight resolver because no process row exists yet.")
