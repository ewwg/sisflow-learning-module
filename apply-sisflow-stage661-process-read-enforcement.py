#!/usr/bin/env python3
"""Apply SisFlow Stage 6.6.1 process-read Enforcement slice to the pinned baseline.

The script deliberately uses guarded structural replacements instead of `git apply`.
It checks every expected source fragment before writing any file.
"""
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parent
EXPECTED_HEAD = "ca6b82aed7835f01a9fe132ff025d24a8aa6f061"


def run_git(*args: str) -> str:
    p = subprocess.run(["git", *args], cwd=ROOT, text=True, capture_output=True)
    if p.returncode:
        raise RuntimeError(p.stderr.strip() or f"git {' '.join(args)} failed")
    return p.stdout.strip()


def read(rel: str) -> str:
    return (ROOT / rel).read_text(encoding="utf-8")


def replace_once(text: str, old: str, new: str, label: str) -> str:
    n = text.count(old)
    if n != 1:
        raise RuntimeError(f"{label}: expected exactly one source match, found {n}; no files changed")
    return text.replace(old, new, 1)


def regex_once(text: str, pattern: str, replacement: str, label: str) -> str:
    updated, n = re.subn(pattern, lambda _: replacement, text, count=1, flags=re.S | re.M)
    if n != 1:
        raise RuntimeError(f"{label}: expected exactly one structural match, found {n}; no files changed")
    return updated


def main() -> int:
    head = run_git("rev-parse", "HEAD")
    if head != EXPECTED_HEAD:
        raise RuntimeError(f"wrong baseline: HEAD={head}; expected {EXPECTED_HEAD}")
    # The patcher itself is expected to be copied into the repository root.
    # Ignore only this exact untracked helper file; all other tracked or
    # untracked changes remain protected from overwrite.
    status = run_git("status", "--porcelain", "--untracked-files=all")
    self_rel = Path(__file__).resolve().relative_to(ROOT).as_posix()
    dirty = []
    for line in status.splitlines():
        code = line[:2]
        path = line[3:] if len(line) > 3 else ""
        if code == "??" and path == self_rel:
            continue
        dirty.append(line)
    if dirty:
        raise RuntimeError(
            "working tree has changes other than this helper script; "
            "refusing to overwrite local changes:\n" + "\n".join(dirty)
        )

    files = {
        "internal/governance/store.go": read("internal/governance/store.go"),
        "internal/ai/governance_process_authorization.go": read("internal/ai/governance_process_authorization.go"),
        "internal/ai/governance_tools.go": read("internal/ai/governance_tools.go"),
        "internal/ai/governance_process_authorization_postgres_e2e_test.go": read("internal/ai/governance_process_authorization_postgres_e2e_test.go"),
    }

    store = files["internal/governance/store.go"]
    store_insert = r'''// ObserveRegistryDecision persists a decision that was already evaluated by
// the Registry adapter. Unlike ObserveRegistryShadow, it does not evaluate the
// policy a second time. Persistence errors are returned so Enforcement callers
// can fail closed when the correlated observation cannot be recorded.
func (s *GraphStore) ObserveRegistryDecision(ctx context.Context, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("Governance database is not configured")
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Governance Registry request ID is required")
	}
	if registryErr == nil && decision.RequestID != request.RequestID {
		registryErr = fmt.Errorf("Governance Registry correlation id %q does not match request %q", decision.RequestID, request.RequestID)
	}
	if registryErr == nil && decision.Outcome != GovernanceAuthorizationAllowed && decision.Outcome != GovernanceAuthorizationNotAllowed && decision.Outcome != GovernanceAuthorizationIndeterminate {
		registryErr = fmt.Errorf("Governance Registry returned invalid outcome %q", decision.Outcome)
	}
	if request.LegacyOutcome != GovernanceAuthorizationAllowed && request.LegacyOutcome != GovernanceAuthorizationNotAllowed && request.LegacyOutcome != GovernanceAuthorizationIndeterminate && request.LegacyOutcome != GovernanceAuthorizationNotComparable {
		request.LegacyOutcome = GovernanceAuthorizationNotComparable
	}
	status := governanceParityStatus(request.LegacyOutcome, decision.Outcome, registryErr)
	if err := s.persistGovernanceParityObservation(ctx, request, decision, status, registryErr); err != nil {
		return err
	}
	return registryErr
}

'''
    store = replace_once(store,
        "func (s *GraphStore) persistGovernanceParityObservation(ctx context.Context, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, status string, registryErr error) error {",
        store_insert + "func (s *GraphStore) persistGovernanceParityObservation(ctx context.Context, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, status string, registryErr error) error {",
        "store.go insertion")
    files["internal/governance/store.go"] = store

    auth = files["internal/ai/governance_process_authorization.go"]
    helper = r'''func governanceRegistryEnforcementError(decision governance.GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if registryErr != nil {
		return fmt.Errorf("Governance Registry authorization failed closed: %w", registryErr)
	}
	switch decision.Outcome {
	case governance.GovernanceAuthorizationAllowed:
		return nil
	case governance.GovernanceAuthorizationNotAllowed:
		return fmt.Errorf("Governance Registry denied operation: %s", decision.Rationale)
	case governance.GovernanceAuthorizationIndeterminate:
		return fmt.Errorf("Governance Registry decision is indeterminate: %s", decision.Rationale)
	default:
		return fmt.Errorf("Governance Registry returned invalid enforcement outcome %q", decision.Outcome)
	}
}

'''
    auth = replace_once(auth, "type governanceProcessResourceRef struct {", helper + "type governanceProcessResourceRef struct {", "process authorization helper insertion")
    files["internal/ai/governance_process_authorization.go"] = auth

    tools = files["internal/ai/governance_tools.go"]
    tools = replace_once(tools, '\t"strings"\n', '\t"strings"\n\t"time"\n', "time import")
    pattern = r"// authorizeProcessRead runs the generic Registry runtime in shadow mode while\n.*?\n}\n\n// authorizeProcessReadLegacy remains the temporary enforcement baseline until\n.*?\nfunc \(g \*GovernanceRuntime\) authorizeProcessReadLegacy"
    replacement = r'''// authorizeProcessRead enforces the process-pinned Policy Registry decision.
// The former process-read gate is retained only as a parity observation; it
// cannot grant access when the Registry denies or cannot decide.
func (g *GovernanceRuntime) authorizeProcessRead(ctx context.Context, p governance.Process, actor, command string) error {
	if g == nil {
		return fmt.Errorf("Governance runtime is unavailable")
	}
	if g.Store == nil || g.Store.DB == nil {
		return fmt.Errorf("Governance process store is unavailable")
	}
	if g.ProcessReadAuthorization == nil {
		authorizer, err := newGovernanceProcessReadAuthorizer(g.Store.DB)
		if err != nil {
			return fmt.Errorf("initialize Governance process AuthorizationService: %w", err)
		}
		g.ProcessReadAuthorization = authorizer
		g.Store.SetRegistryAuthorizer(authorizer)
	}
	request := governance.GovernanceRegistryAuthorizationRequest{
		RequestID: fmt.Sprintf("governance-enforced:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1)),
		ActorID: actor, Process: p, Operation: command, Resource: "workflow." + p.GraphID,
		LegacyOutcome: governance.GovernanceAuthorizationIndeterminate,
		LegacyGate: "process_read_legacy_parity_only",
	}
	registryDecision, registryErr := g.ProcessReadAuthorization.AuthorizeGovernanceOperation(ctx, request)
	legacyOutcome, legacyErr := g.authorizeProcessReadLegacy(ctx, p, actor, command)
	legacyReason := ""
	if legacyErr != nil {
		legacyReason = legacyErr.Error()
	}
	request.LegacyOutcome = legacyOutcome
	request.LegacyReason = legacyReason
	if err := g.Store.ObserveRegistryDecision(ctx, request, registryDecision, registryErr); err != nil {
		return fmt.Errorf("persist Governance Registry enforcement audit: %w", err)
	}
	return governanceRegistryEnforcementError(registryDecision, registryErr)
}

// authorizeProcessReadLegacy is retained only to produce comparison telemetry
// during the staged migration. Its result never grants access to process data.
func (g *GovernanceRuntime) authorizeProcessReadLegacy'''
    tools = regex_once(tools, pattern, replacement, "authorizeProcessRead function replacement")
    files["internal/ai/governance_tools.go"] = tools

    e2e = files["internal/ai/governance_process_authorization_postgres_e2e_test.go"]
    old_comment = '''// TestGovernanceProcessReadAuthorizationPostgresE2E exercises the actual
// Governance tool execution path against PostgreSQL. It verifies both the
// Registry decision/audit and the currently active enforcement path.
//
// IMPORTANT: this test deliberately documents the current shadow-mode
// cutover state: authorizeProcessRead returns the legacy enforcement result.
// The Registry must independently produce the same result and write its audit.'''
    new_comment = '''// TestGovernanceProcessReadAuthorizationPostgresE2E exercises the actual
// Governance tool execution path against PostgreSQL. It verifies that the
// process-pinned Registry decision is authoritative and that its correlated
// decision/parity audits are persisted before process data is returned.'''
    e2e = replace_once(e2e, old_comment, new_comment, "E2E test header")
    old_assert = '''// error is not proof of a policy denial. The legacy enforcement
				// path must return its explicit authorization-denied result.
				if !strings.Contains(callErr.Error(), "process read denied:") {
					t.Fatalf("expected explicit process authorization denial for %s, got unrelated error: %v", tc.actor, callErr)'''
    new_assert = '''// error is not proof of a policy denial. Registry must return its
				// explicit authorization-denied result.
				if !strings.Contains(callErr.Error(), "Governance Registry denied operation:") {
					t.Fatalf("expected explicit Registry authorization denial for %s, got unrelated error: %v", tc.actor, callErr)'''
    e2e = replace_once(e2e, old_assert, new_assert, "E2E denial assertion")
    files["internal/ai/governance_process_authorization_postgres_e2e_test.go"] = e2e

    new_test_rel = "internal/ai/governance_registry_enforcement_test.go"
    new_test_path = ROOT / new_test_rel
    if new_test_path.exists():
        raise RuntimeError(f"{new_test_rel} already exists; refusing to overwrite")
    new_test = '''package ai

import (
	"errors"
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
)

func TestGovernanceRegistryEnforcementOutcomeFailsClosed(t *testing.T) {
	tests := []struct {
		name        string
		outcome     string
		registryErr error
		wantErr     bool
	}{
		{name: "allowed", outcome: governance.GovernanceAuthorizationAllowed, wantErr: false},
		{name: "denied", outcome: governance.GovernanceAuthorizationNotAllowed, wantErr: true},
		{name: "indeterminate", outcome: governance.GovernanceAuthorizationIndeterminate, wantErr: true},
		{name: "evaluation error", registryErr: errors.New("registry unavailable"), wantErr: true},
		{name: "invalid outcome", outcome: "unknown", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := governanceRegistryEnforcementError(governance.GovernanceRegistryAuthorizationDecision{Outcome: tt.outcome}, tt.registryErr)
			if (err != nil) != tt.wantErr {
				t.Fatalf("governanceRegistryEnforcementError() error=%v, wantErr=%v", err, tt.wantErr)
			}
		})
	}
}
'''

    # All preconditions succeeded. Only now write the four modified/new files.
    for rel, content in files.items():
        (ROOT / rel).write_text(content, encoding="utf-8", newline="")
    new_test_path.write_text(new_test, encoding="utf-8", newline="")
    print("Stage 6.6.1 process-read Enforcement slice applied.")
    print("Changed files:")
    for rel in (*files.keys(), new_test_rel):
        print("  " + rel)
    print("Next: gofmt -w on the five listed Go files, then run the targeted tests.")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        raise SystemExit(1)
