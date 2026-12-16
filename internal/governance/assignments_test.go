package governance

import (
	"database/sql"
	"testing"
	"time"
)

func TestResolveAssignmentActionMapsCommandsWithoutHardcodingNextState(t *testing.T) {
	base := Assignment{ID: "a1", AssignedTo: "agent-1", Status: "assigned"}
	cases := []struct {
		action, actor, command, event string
		payload                       map[string]any
		wantErr                       bool
	}{
		{"block", "agent-1", "assignment.report_blocked", "assignment_blocked", nil, false},
		{"clarification", "agent-1", "assignment.request_clarification", "clarification_requested", nil, false},
		{"resolve_blocker", "owner", "assignment.resolve_blocker", "assignment_unblocked", nil, false},
		{"resolve_clarification", "owner", "assignment.resolve_clarification", "assignment_clarification_resolved", nil, false},
		{"submit", "agent-1", "assignment.submit_result", "result_submitted", map[string]any{"result": "ok"}, false},
		{"submit", "local-user", "", "", map[string]any{"result": "ok"}, true},
		{"approve", "reviewer", "assignment.review_result", "result_accepted", nil, false},
		{"return", "reviewer", "assignment.review_result", "result_returned", map[string]any{"comment": "revise"}, false},
		{"return", "reviewer", "", "", nil, true},
		{"approve", "agent-1", "", "", nil, true},
		{"return", "agent-1", "", "", map[string]any{"comment": "revise"}, true},
		{"accept", "agent-1", "", "", nil, true},
		{"decline", "agent-1", "", "", nil, true},
		{"cancel", "agent-1", "", "", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			cmd, event, err := resolveAssignmentAction(tc.action, base, tc.actor, tc.payload)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%t", err, tc.wantErr)
			}
			if err == nil && (cmd != tc.command || event != tc.event) {
				t.Fatalf("got %q/%q", cmd, event)
			}
		})
	}
}

func TestAssignmentActionMappingIsSeparateFromUserStartGate(t *testing.T) {
	a := Assignment{ID: "a1", AssignedTo: "agent-1", Status: "assigned"}
	if _, _, err := resolveAssignmentAction("submit", a, "agent-1", map[string]any{"result": "ok"}); err != nil {
		t.Fatalf("execution must not depend on acknowledgement: %v", err)
	}
	if _, _, err := resolveAssignmentAction("block", a, "agent-1", nil); err != nil {
		t.Fatalf("blockage report must not depend on acknowledgement: %v", err)
	}
}

func TestValidateAssignmentSubmitExecutionRequiresExplicitActiveStart(t *testing.T) {
	started := sql.NullTime{Valid: true}
	execution := sql.NullString{String: "execution-1", Valid: true}
	cases := []struct {
		name, status, executionID string
		started                   sql.NullTime
		dispatchID                sql.NullString
		wantErr                   bool
	}{
		{name: "not started", status: "processing", dispatchID: execution, wantErr: true},
		{name: "awaiting rework", started: started, status: "awaiting_rework", executionID: "execution-1", dispatchID: execution, wantErr: true},
		{name: "pending", started: started, status: "pending", executionID: "execution-1", dispatchID: execution, wantErr: true},
		{name: "missing execution id", started: started, status: "processing", dispatchID: execution, wantErr: true},
		{name: "stale execution id", started: started, status: "processing", executionID: "old", dispatchID: execution, wantErr: true},
		{name: "valid synchronous", started: started, status: "processing", executionID: "execution-1", dispatchID: execution},
		{name: "valid interactive", started: started, status: "execution_started", executionID: "execution-1", dispatchID: execution},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAssignmentSubmitExecution(tc.started, tc.status, tc.dispatchID, map[string]any{"execution_id": tc.executionID})
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v wantErr=%t", err, tc.wantErr)
			}
		})
	}
}

func ptrTime(v time.Time) *time.Time { return &v }

func TestAssignmentCommandRegistryUsesAcknowledgementNotAccept(t *testing.T) {
	commands := DefaultCommands()
	if _, ok := commands.Lookup("assignment.accept"); ok {
		t.Fatal("assignment.accept must not be a registered lifecycle command")
	}
	if _, ok := commands.Lookup("assignment.acknowledge"); !ok {
		t.Fatal("assignment.acknowledge must be registered")
	}
	if _, ok := commands.Lookup("assignment.start"); !ok {
		t.Fatal("assignment.start must be registered")
	}
}
