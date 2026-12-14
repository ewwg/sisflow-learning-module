package governance

import (
	"context"
	"encoding/json"
	"testing"
)

type stubExecutor struct {
	outcome ExecutionOutcome
	err     error
}

func (s stubExecutor) Execute(context.Context, ExecutionRequest) (ExecutionOutcome, error) {
	return s.outcome, s.err
}

func TestExecutorRegistryRequiresServerRegistration(t *testing.T) {
	r := NewExecutorRegistry()
	if err := r.Register("agent-1", stubExecutor{outcome: ExecutionOutcome{Result: json.RawMessage(`{"ok":true}`)}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.lookup("agent-1"); !ok {
		t.Fatal("registered executor not found")
	}
	if err := r.Register("agent-1", stubExecutor{}); err == nil {
		t.Fatal("duplicate executor registration accepted")
	}
	if err := r.Register("", stubExecutor{}); err == nil {
		t.Fatal("empty participant id accepted")
	}
}

func TestValidateExecutionOutcome(t *testing.T) {
	cases := []struct {
		name    string
		outcome ExecutionOutcome
		wantErr bool
	}{
		{"result", ExecutionOutcome{Result: json.RawMessage(`{"done":true}`)}, false},
		{"started", ExecutionOutcome{Started: json.RawMessage(`{"session_id":"s1"}`)}, false},
		{"blocked", ExecutionOutcome{BlockedReason: "missing prerequisite"}, false},
		{"clarification", ExecutionOutcome{ClarificationQuestion: "which course version?"}, false},
		{"empty", ExecutionOutcome{}, true},
		{"ambiguous", ExecutionOutcome{BlockedReason: "blocked", ClarificationQuestion: "question"}, true},
		{"started-and-result", ExecutionOutcome{Started: json.RawMessage(`{"session_id":"s1"}`), Result: json.RawMessage(`{"done":true}`)}, true},
		{"bad-json-is-validated-later", ExecutionOutcome{Result: json.RawMessage(`{`)}, false},
		{"oversized", ExecutionOutcome{Result: json.RawMessage(make([]byte, (1<<20)+1))}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateExecutionOutcome(tc.outcome)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%t", err, tc.wantErr)
			}
		})
	}
}

type panicExecutor struct{}

func (panicExecutor) Execute(context.Context, ExecutionRequest) (ExecutionOutcome, error) {
	panic("test panic")
}

func TestInvokeExecutorConvertsPanicToError(t *testing.T) {
	_, err := invokeExecutor(context.Background(), panicExecutor{}, ExecutionRequest{ExecutionID: "exec-1"})
	if err == nil {
		t.Fatal("executor panic must be converted to an error")
	}
}
