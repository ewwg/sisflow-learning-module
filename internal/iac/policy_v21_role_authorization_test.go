package iac

import (
	"context"
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
)

func TestOrganizationV7PolicyV21RestrictionAuthorization(t *testing.T) {
	org := loadExample[governance.OrganizationGraph](t, "../../governance/examples/v1/organization-v7.example.json")
	policy := loadExample[governance.PolicyGraph](t, "../../governance/examples/v1/policy-v21.example.json")

	snapshot, err := BuildSnapshot(org, policy, governance.DefaultCommands())
	if err != nil {
		t.Fatalf("build Organization v7 / Policy v21 snapshot: %v", err)
	}

	store := &MemorySnapshotStore{Current: snapshot}
	svc := &Service{
		Identity:  MemoryIdentity("regime-control-head"),
		Snapshots: store,
		Objects:   SnapshotObjectResolver{Snapshots: store},
		Audit:     &MemoryAudit{},
	}

	request := AccessRequest{
		Operation: Operation{ID: "regime_control.restriction.apply"},
		Object:    ObjectRef{Type: "subject", ID: "sissy"},
		Context:   AccessContext{Resource: "participant.sissy"},
	}

	tests := []struct {
		name       string
		subjectID  string
		wantEffect DecisionEffect
		wantRule   string
	}{
		{
			name:       "Regime and Control Head may apply restrictions",
			subjectID:  "regime-control-head",
			wantEffect: EffectAllow,
			wantRule:   "regime-control-head-restriction-apply",
		},
		{
			name:       "Owner may apply restrictions",
			subjectID:  "owner",
			wantEffect: EffectAllow,
			wantRule:   "owner-can-regime_control-restriction-apply",
		},
		{
			name:       "Administrative Apparatus Head may not apply restrictions",
			subjectID:  "administrative-apparatus-head",
			wantEffect: EffectDeny,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc.Identity = MemoryIdentity(tt.subjectID)
			decision, err := svc.Authorize(context.Background(), request)
			if err != nil {
				t.Fatalf("authorize: %v", err)
			}
			if decision.Effect != tt.wantEffect {
				t.Fatalf("decision=%+v, want effect %q", decision, tt.wantEffect)
			}
			if tt.wantRule != "" && decision.PolicyRuleID != tt.wantRule {
				t.Fatalf("decision matched policy rule %q, want %q: %+v", decision.PolicyRuleID, tt.wantRule, decision)
			}
			if tt.wantEffect == EffectDeny && decision.PolicyRuleID != "" {
				t.Fatalf("Administrative Apparatus Head unexpectedly matched a policy rule: %+v", decision)
			}
		})
	}
}
