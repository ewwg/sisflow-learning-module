package ai

import (
	"testing"
	"time"

	"github.com/sisflow/learning-module/internal/governance"
)

func TestIsInterdepartmentalDepartmentHeadPairUsesOrganizationDepartments(t *testing.T) {
	org := governance.OrganizationGraph{Departments: []governance.Department{
		{ID: "dept-a", HeadParticipantID: "head-a", Status: "active"},
		{ID: "dept-b", HeadParticipantID: "head-b", Status: "active"},
		{ID: "dept-c", HeadParticipantID: "head-c", Status: "inactive"},
	}}
	if !isInterdepartmentalDepartmentHeadPair(org, "head-a", "head-b") {
		t.Fatal("different active department heads must be recognized")
	}
	if isInterdepartmentalDepartmentHeadPair(org, "head-a", "head-a") {
		t.Fatal("same department head must not be interdepartmental")
	}
	if isInterdepartmentalDepartmentHeadPair(org, "head-a", "head-c") {
		t.Fatal("inactive department head must not be recognized")
	}
	if isInterdepartmentalDepartmentHeadPair(org, "head-a", "trainer") {
		t.Fatal("ordinary AI participant must not be treated as department head")
	}
}

func TestGovernanceDeadlineWorkerUsesDedicatedSystemPrincipal(t *testing.T) {
	if got := governanceAuthorizationPrincipalKind(governanceDeadlineWorkerPrincipal); got != "governance_system" {
		t.Fatalf("deadline worker principal kind = %q, want governance_system", got)
	}
	if got := governanceAuthorizationPrincipalKind("local-user"); got != "governance_participant" {
		t.Fatalf("local-user must not have a dedicated principal kind: %q", got)
	}
	if got := governanceAuthorizationPrincipalKind("trainer"); got != "governance_participant" {
		t.Fatalf("participant principal kind changed: %q", got)
	}
}

func TestParseGovernanceRequestDueAt(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := parseGovernanceRequestDueAt("", now); err == nil {
		t.Fatal("missing due_at must be rejected")
	}
	if _, err := parseGovernanceRequestDueAt("2026-12-21T11:00:00Z", now); err == nil {
		t.Fatal("past due_at must be rejected")
	}
	if _, err := parseGovernanceRequestDueAt("2026-12-22 12:00:00", now); err == nil {
		t.Fatal("timestamp without timezone must be rejected")
	}
	got, err := parseGovernanceRequestDueAt("2026-12-22T12:00:00+03:00", now)
	if err != nil {
		t.Fatalf("valid future RFC3339 due_at rejected: %v", err)
	}
	if got.UTC().Format(time.RFC3339) != "2026-12-22T09:00:00Z" {
		t.Fatalf("unexpected due_at normalization: %s", got.UTC())
	}
}
