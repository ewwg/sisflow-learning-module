package ai

import (
	"context"
	"testing"

	"github.com/sisflow/learning-module/internal/policy"
)

func TestGovernanceTargetBindingFactProviderDeduplicatesResolvedResourceAttribute(t *testing.T) {
	provider := governanceTargetBindingFactProvider{}

	tests := []struct {
		name      string
		subjectID string
		targetID  string
		attribute any
		wantErr   bool
	}{
		{name: "matching attribute is reused", subjectID: "trainer", targetID: "trainer", attribute: true},
		{name: "mismatching attribute fails closed", subjectID: "trainer", targetID: "owner", attribute: true, wantErr: true},
		{name: "non boolean attribute fails closed", subjectID: "trainer", targetID: "trainer", attribute: "true", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			facts, source, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
				Operation: "assignment.create",
				Subject:   policy.AuthorizationSubject{ID: tt.subjectID},
				Resource: policy.AuthorizationResource{
					TargetID: tt.targetID,
					Attributes: map[string]any{
						"resource.target.is_subject": tt.attribute,
					},
				},
			})
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if _, ok := facts["resource.target.is_subject"]; ok {
				t.Fatal("provider emitted a duplicate resource.target.is_subject fact")
			}
			if source != "" {
				t.Fatalf("source = %q, want empty for reused fact", source)
			}
		})
	}
}
