package ai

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
