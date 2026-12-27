package ai

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/policy"
)

func TestEvaluateAccessControlConstraintMatches(t *testing.T) {
	tests := []struct {
		name        string
		matches     []accessControlConstraintRuleMatch
		target      string
		wantDeny    bool
		wantApplies bool
		wantInAllow bool
	}{
		{
			name:   "no constraints leaves baseline unconstrained",
			target: "curator", wantInAllow: true,
		},
		{
			name:    "exact deny matches target",
			matches: []accessControlConstraintRuleMatch{{ConstraintID: "d1", Effect: "deny", SelectorType: "exact", SelectorValue: "curator"}},
			target:  "curator", wantDeny: true, wantInAllow: true,
		},
		{
			name:    "wildcard deny matches every target",
			matches: []accessControlConstraintRuleMatch{{ConstraintID: "d1", Effect: "deny", SelectorType: "all", SelectorValue: "*"}},
			target:  "trainer", wantDeny: true, wantInAllow: true,
		},
		{
			name: "selectors within one allow-only constraint are unioned",
			matches: []accessControlConstraintRuleMatch{
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "exact", SelectorValue: "curator"},
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "exact", SelectorValue: "trainer"},
			},
			target: "trainer", wantApplies: true, wantInAllow: true,
		},
		{
			name: "different allow-only constraints intersect",
			matches: []accessControlConstraintRuleMatch{
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "all", SelectorValue: "*"},
				{ConstraintID: "a2", Effect: "allow_only", SelectorType: "exact", SelectorValue: "curator"},
			},
			target: "trainer", wantApplies: true, wantInAllow: false,
		},
		{
			name: "deny overrides an allow-only match",
			matches: []accessControlConstraintRuleMatch{
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "all", SelectorValue: "*"},
				{ConstraintID: "d1", Effect: "deny", SelectorType: "exact", SelectorValue: "curator"},
			},
			target: "curator", wantDeny: true, wantApplies: true, wantInAllow: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotDeny, gotApplies, gotInAllow := evaluateAccessControlConstraintMatches(tt.matches, tt.target)
			if gotDeny != tt.wantDeny || gotApplies != tt.wantApplies || gotInAllow != tt.wantInAllow {
				t.Fatalf("got (deny=%t applies=%t in_allowlist=%t), want (deny=%t applies=%t in_allowlist=%t)",
					gotDeny, gotApplies, gotInAllow, tt.wantDeny, tt.wantApplies, tt.wantInAllow)
			}
		})
	}
}

func TestUserOperationRuleSetResolverPinsExactV1(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()

	query := regexp.QuoteMeta(`
		SELECT rs.rule_set_id, rs.version
		FROM public.policy_registry_rule_sets rs
		JOIN public.policy_registry_documents d
		  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
		WHERE rs.policy_id=$1 AND rs.rule_set_id=$2
		  AND rs.version=$3 AND rs.policy_version=1
		  AND rs.decision_type_id=$4 AND rs.scope=$5
		  AND d.status='published'`)
	mock.ExpectQuery(query).
		WithArgs(userOperationAccessPolicyID, userOperationAccessRuleSetID, 1, userOperationAccessDecision, userOperationAccessScope).
		WillReturnRows(sqlmock.NewRows([]string{"rule_set_id", "version"}).AddRow(userOperationAccessRuleSetID, 1))

	got, err := (userOperationRuleSetResolver{db: db}).ResolveAuthorizationRuleSet(context.Background(), policyRuleSetContextForTest())
	if err != nil {
		t.Fatalf("ResolveAuthorizationRuleSet: %v", err)
	}
	if got.RuleSetID != userOperationAccessRuleSetID || got.Version != 1 {
		t.Fatalf("pin=%+v, want %s@1", got, userOperationAccessRuleSetID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func policyRuleSetContextForTest() policy.AuthorizationRuleSetContext {
	return policy.AuthorizationRuleSetContext{
		DecisionTypeID: userOperationAccessDecision,
		Scope:          userOperationAccessScope,
	}
}
