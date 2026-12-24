package ai

import (
	"strings"
	"testing"

	"github.com/sisflow/learning-module/internal/policy"
)

func TestGovernanceProcessSubjectResourceBinding(t *testing.T) {
	tests := []struct {
		name      string
		subject   policy.AuthorizationSubject
		processID string
		wantErr   string
	}{
		{
			name: "matching process binding is accepted",
			subject: policy.AuthorizationSubject{
				ID:         "trainer",
				Attributes: map[string]any{"subject.governance.process_id": "process-1"},
			},
			processID: "process-1",
		},
		{
			name: "different resource process is rejected",
			subject: policy.AuthorizationSubject{
				ID:         "trainer",
				Attributes: map[string]any{"subject.governance.process_id": "process-1"},
			},
			processID: "process-2",
			wantErr:   "does not match resource process",
		},
		{
			name: "missing process binding is rejected",
			subject: policy.AuthorizationSubject{
				ID:         "trainer",
				Attributes: map[string]any{},
			},
			processID: "process-1",
			wantErr:   "not bound to a resolved process",
		},
		{
			name: "non-string process binding is rejected",
			subject: policy.AuthorizationSubject{
				ID:         "trainer",
				Attributes: map[string]any{"subject.governance.process_id": true},
			},
			processID: "process-1",
			wantErr:   "not bound to a resolved process",
		},
		{
			name: "missing subject identity is rejected",
			subject: policy.AuthorizationSubject{
				Attributes: map[string]any{"subject.governance.process_id": "process-1"},
			},
			processID: "process-1",
			wantErr:   "subject identity is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateGovernanceProcessSubjectBinding(tt.subject, tt.processID)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected binding to pass, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}
