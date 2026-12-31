package ai

import (
	"context"
	"testing"

	"github.com/sisflow/learning-module/internal/policy"
)

func TestGovernanceTargetBindingFactProvider(t *testing.T) {
	provider := governanceTargetBindingFactProvider{}
	if provider.Name() != "governance-target-binding-resolver" {
		t.Fatalf("provider name = %q", provider.Name())
	}
	if got := provider.FactKeys(); len(got) != 1 || got[0] != "resource.target.is_subject" {
		t.Fatalf("fact keys = %#v", got)
	}

	tests := []struct {
		name        string
		operation   string
		subjectID   string
		resourceID  string
		targetID    string
		wantPresent bool
		want        bool
		wantErr     bool
	}{
		{name: "own interaction", operation: "governance.interactions.read", subjectID: "trainer", resourceID: "interaction-id", targetID: "trainer", wantPresent: true, want: true},
		{name: "not own interaction", operation: "governance.interactions.read", subjectID: "trainer", resourceID: "interaction-id", targetID: "owner", wantPresent: true, want: false},
		{name: "process resource uses resolved target", operation: "assignment.read", subjectID: "trainer", resourceID: "process-id", targetID: "trainer", wantPresent: true, want: true},
		{name: "assignment creation uses resolved target", operation: "assignment.create", subjectID: "methodology-head", resourceID: "process-id", targetID: "methodology-specialist", wantPresent: true, want: false},
		{name: "assignment creation requires resolved target", operation: "assignment.create", subjectID: "methodology-head", resourceID: "process-id", wantErr: true},
		{name: "missing target fails closed", operation: "governance.interactions.read", subjectID: "trainer", resourceID: "interaction-id", wantErr: true},
		{name: "unrelated operation", operation: "workflow.advance", subjectID: "trainer", resourceID: "process-id", targetID: "trainer", wantPresent: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			facts, source, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
				Operation: tt.operation,
				Subject:   policy.AuthorizationSubject{ID: tt.subjectID},
				Resource:  policy.AuthorizationResource{ID: tt.resourceID, TargetID: tt.targetID},
			})
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			value, present := facts["resource.target.is_subject"]
			if present != tt.wantPresent {
				t.Fatalf("fact present = %v, want %v", present, tt.wantPresent)
			}
			if present && value != tt.want {
				t.Fatalf("fact = %#v, want %v", value, tt.want)
			}
			if present && source == "" {
				t.Fatal("fact source reference is empty")
			}
			if !present && source != "" {
				t.Fatalf("unexpected source reference %q", source)
			}
		})
	}
}

func TestRegisterGovernanceTargetBindingFactProvider(t *testing.T) {
	service := &policy.AuthorizationService{}
	if err := registerGovernanceTargetBindingFactProvider(service); err != nil {
		t.Fatal(err)
	}
	if len(service.FactProviders) != 1 {
		t.Fatalf("providers = %d, want 1", len(service.FactProviders))
	}
	if err := registerGovernanceTargetBindingFactProvider(service); err == nil {
		t.Fatal("expected duplicate registration to fail")
	}
}
