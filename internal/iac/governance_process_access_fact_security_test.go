package iac

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/policy"
)

func TestGovernanceProcessAccessFactUsesResolvedIDsAndIgnoresSpoofedAttributes(t *testing.T) {
	const (
		resolvedProcessID = "00000000-0000-4000-8000-000000000017"
		resolvedActorID   = "resolved-trainer-17"
	)

	tests := []struct {
		name     string
		assigned bool
		want     bool
	}{
		{name: "database says not assigned despite spoofed allow attribute", assigned: false, want: false},
		{name: "database confirms assignment for resolved identities", assigned: true, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			mock.ExpectQuery("SELECT").
				WithArgs(resolvedProcessID, resolvedActorID).
				WillReturnRows(sqlmock.NewRows([]string{"assigned", "initiated", "local_initiated", "process_initiator"}).
					AddRow(tt.assigned, false, false, false))

			provider := GovernanceProcessAccessFactProvider{DB: db}
			facts, sourceRef, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
				Principal: policy.AuthorizationPrincipal{Kind: "governance_participant", ID: "untrusted-principal-field"},
				Subject: policy.AuthorizationSubject{
					Kind: "agent", ID: resolvedActorID,
					Attributes: map[string]any{
						"subject.id":         "forged-actor-id",
						"subject.role.owner": false,
					},
				},
				Resource: policy.AuthorizationResource{
					Type: "workflow", ID: resolvedProcessID,
					Attributes: map[string]any{
						"resource.id":             "00000000-0000-4000-8000-000000000099",
						"resource.process.access": true,
					},
				},
				Operation: "process.read",
				Scope:     "governance",
			})
			if err != nil {
				t.Fatalf("LoadAuthorizationFacts returned error: %v", err)
			}
			if got, ok := facts["resource.process.access"].(bool); !ok || got != tt.want {
				t.Fatalf("resource.process.access = %#v, want %v", facts["resource.process.access"], tt.want)
			}
			if sourceRef != "governance-process:"+resolvedProcessID {
				t.Fatalf("source reference = %q, want resolved process reference", sourceRef)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
