package ai

import (
	"context"
	//"regexp"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/governance"
)

func TestGovernanceCommandForArgs(t *testing.T) {
	cases := []struct {
		name string
		args governanceToolArgs
		want string
	}{
		{"start process", governanceToolArgs{Operation: "start_process"}, "workflow.start"},
		{"single-call delegated task", governanceToolArgs{Operation: "delegate_task"}, "workflow.start"},
		{"create directive", governanceToolArgs{Operation: "create_directive"}, "directive.issue"},
		{"create assignment", governanceToolArgs{Operation: "create_assignment"}, "assignment.create"},
		{"retry failed execution", governanceToolArgs{Operation: "retry_execution"}, "assignment.retry_execution"},
		{"retry failed review", governanceToolArgs{Operation: "retry_review"}, "assignment.retry_review"},
		{"submit result", governanceToolArgs{Operation: "assignment_action", Action: "submit"}, "assignment.submit_result"},
		{"complete user dialogue", governanceToolArgs{Operation: "complete_user_dialogue"}, "assignment.submit_result"},
		{"advance process", governanceToolArgs{Operation: "advance_process", Command: "workflow.advance"}, "workflow.advance"},
		{"reauthorize", governanceToolArgs{Operation: "reauthorize_process_policy"}, "process.policy.reauthorize"},
		{"read process", governanceToolArgs{Operation: "read_process"}, "process.read"},
		{"read events", governanceToolArgs{Operation: "read_process_events"}, "process.events.read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := governanceCommandForArgs(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("command=%q want %q", got, tc.want)
			}
		})
	}
	if _, err := governanceCommandForArgs(governanceToolArgs{Operation: "assignment_action", Action: "unknown"}); err == nil {
		t.Fatal("unknown assignment action must fail")
	}
	if _, err := governanceCommandForArgs(governanceToolArgs{Operation: "advance_process"}); err == nil {
		t.Fatal("advance_process without command must fail")
	}
}

func TestGovernanceParticipantForDynamicRole(t *testing.T) {
	cases := map[Role]string{
		RoleOwner:               "owner",
		RoleCurator:             "curator",
		RoleTrainer:             "trainer",
		RolePsychologist:        "psychologist",
		RoleContentProvider:     "content-provider",
		Role("fashion_analyst"): "fashion-analyst",
	}
	for role, want := range cases {
		if got := governanceParticipantForRole(role); got != want {
			t.Errorf("role %q maps to %q, want %q", role, got, want)
		}
	}
	if got := governanceParticipantForRole(""); got != "" {
		t.Fatalf("empty role mapped to %q", got)
	}
}

func TestRequireRoleGovernancePermission(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	g := &GovernanceRuntime{Store: governance.NewGraphStore(db)}

	query := `(?s)SELECT permissions\s+FROM public\.ai_roles\s+WHERE role_id=\$1 AND enabled=true`
	mock.ExpectQuery(query).WithArgs("curator").WillReturnRows(sqlmock.NewRows([]string{"permissions"}).AddRow([]byte(`["directive.issue","assignment.create"]`)))
	if err := g.requireRoleGovernancePermission(context.Background(), RoleCurator, "directive.issue"); err != nil {
		t.Fatalf("expected allow, got %v", err)
	}

	mock.ExpectQuery(query).WithArgs("curator").WillReturnRows(sqlmock.NewRows([]string{"permissions"}).AddRow([]byte(`["directive.issue"]`)))
	if err := g.requireRoleGovernancePermission(context.Background(), RoleCurator, "workflow.start"); err == nil || !strings.Contains(err.Error(), "does not allow command") {
		t.Fatalf("expected allowlist denial, got %v", err)
	}

	mock.ExpectQuery(query).WithArgs("trainer").WillReturnRows(sqlmock.NewRows([]string{"permissions"}).AddRow([]byte(`[]`)))
	if err := g.requireRoleGovernancePermission(context.Background(), RoleTrainer, "workflow.start"); err == nil {
		t.Fatal("empty permissions must deny")
	}
	mock.ExpectQuery(query).WithArgs("trainer").WillReturnRows(sqlmock.NewRows([]string{"permissions"}).AddRow([]byte(`[]`)))
	if err := g.requireRoleGovernancePermission(context.Background(), RoleTrainer, "process.read"); err != nil {
		t.Fatalf("read-only process capability should be available to enabled roles: %v", err)
	}

	mock.ExpectQuery(query).WithArgs("disabled-role").WillReturnRows(sqlmock.NewRows([]string{"permissions"}))
	if err := g.requireRoleGovernancePermission(context.Background(), Role("disabled-role"), "workflow.start"); err == nil {
		t.Fatal("missing/disabled role must deny")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestActiveAssignmentLifecycleToolResult(t *testing.T) {
	const currentID = "assignment-current"
	tests := []struct {
		name       string
		args       governanceToolArgs
		wantReject bool
	}{
		{"reject submit of current assignment", governanceToolArgs{Operation: "assignment_action", AssignmentID: currentID, Action: "submit"}, true},
		{"reject return of current assignment", governanceToolArgs{Operation: "assignment_action", AssignmentID: currentID, Action: "return"}, true},
		{"reject any action for current assignment", governanceToolArgs{Operation: "assignment_action", AssignmentID: currentID, Action: "resolve_blocker"}, true},
		{"reject retry of current assignment", governanceToolArgs{Operation: "retry_execution", AssignmentID: currentID}, true},
		{"reject review retry of current assignment", governanceToolArgs{Operation: "retry_review", AssignmentID: currentID}, true},
		{"allow other assignment to proceed to policy checks", governanceToolArgs{Operation: "assignment_action", AssignmentID: "assignment-other", Action: "submit"}, false},
		{"do not intercept unrelated operation", governanceToolArgs{Operation: "read_process"}, false},
		{"allow explicit dialogue completion", governanceToolArgs{Operation: "complete_user_dialogue", AssignmentID: currentID}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, rejected := activeAssignmentLifecycleToolResult(currentID, tt.args)
			if rejected != tt.wantReject {
				t.Fatalf("rejected=%v, want %v", rejected, tt.wantReject)
			}
			if !rejected {
				return
			}
			if result["ok"] != false {
				t.Fatalf("expected ok=false, got %#v", result["ok"])
			}
			if result["code"] != "active_assignment_lifecycle_owned_by_dispatch" {
				t.Fatalf("unexpected code: %#v", result["code"])
			}
			if _, ok := result["instruction"].(string); !ok {
				t.Fatalf("expected recovery instruction, got %#v", result["instruction"])
			}
		})
	}
}
