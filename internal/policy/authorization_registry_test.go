package policy

import (
	"context"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func authorizationRegistryFixture() (AuthorizationRequest, AuthorizationRuleSet) {
	req := AuthorizationRequest{
		DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document",
		Subject:  AuthorizationSubject{Kind: "ai_role", ID: "trainer"},
		Resource: AuthorizationResource{Type: "kb_document", ID: "curriculum", Attributes: map[string]any{"resource.visibility": "internal"}},
	}
	set := AuthorizationRuleSet{RuleSet: RuleSet{
		RuleSetID: "authorization.default", Version: 3, PolicyID: "authorization", PolicyVersion: 3,
		DecisionTypeID: "authorization.operation", Scope: "kb.document",
		Outcomes: []string{"allowed", "not_allowed", "indeterminate"},
		Rules: []Rule{
			{ID: "allow-internal", Effect: "allowed", Priority: 10, Order: 0, When: []Condition{{Path: "resource.visibility", Operator: "equals", Value: "internal"}}, Rationale: "Internal resource is allowed."},
			{ID: "deny-trainer", Effect: "not_allowed", Priority: 5, Order: 1, When: []Condition{{Path: "subject.id", Operator: "equals", Value: "owner"}}, Rationale: "Owner-only deny fixture."},
		},
	}}
	return req, set
}

func TestLoadAuthorizationRuleSetLoadsExactPinnedVersionIncludingRetiredDocument(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(`(?s)SELECT\s+rs\.rule_set_id.*d\.status IN \(.+retired.+\).*WHERE rs\.rule_set_id = \$1\s+AND rs\.version = \$2`).
		WithArgs("authorization.default", 3).
		WillReturnRows(sqlmock.NewRows([]string{"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes", "rule_id", "effect", "priority", "rule_order", "conditions", "rationale"}).
			AddRow("authorization.default", 3, "authorization", 3, "authorization.operation", "kb.document", []byte(`["allowed","not_allowed","indeterminate"]`), "allow-internal", "allowed", 10, 0, []byte(`[{"path":"resource.visibility","operator":"equals","value":"internal"}]`), "Internal resource is allowed."))
	mock.ExpectQuery(`(?s)SELECT source_rule_id, target_rule_id, relation_type, metadata\s+FROM public\.policy_registry_rule_relations`).
		WithArgs("authorization.default", 3).
		WillReturnRows(sqlmock.NewRows([]string{"source_rule_id", "target_rule_id", "relation_type", "metadata"}))
	got, err := (&Engine{DB: db}).LoadAuthorizationRuleSet(context.Background(), "authorization.default", 3)
	if err != nil {
		t.Fatal(err)
	}
	if got.RuleSet.RuleSetID != "authorization.default" || got.RuleSet.Version != 3 || len(got.RuleSet.Rules) != 1 {
		t.Fatalf("unexpected Rule Set: %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadAuthorizationRuleSetRejectsMissingPinnedVersion(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(`(?s)SELECT\s+rs\.rule_set_id`).WithArgs("authorization.default", 99).
		WillReturnRows(sqlmock.NewRows([]string{"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes", "rule_id", "effect", "priority", "rule_order", "conditions", "rationale"}))
	if _, err := (&Engine{DB: db}).LoadAuthorizationRuleSet(context.Background(), "authorization.default", 99); err == nil {
		t.Fatal("missing pinned version must fail closed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorizationRelations(t *testing.T) {
	t.Run("overrides", func(t *testing.T) {
		req, set := authorizationRegistryFixture()
		set.RuleSet.Rules[1].When = []Condition{{Path: "subject.id", Operator: "equals", Value: "trainer"}}
		set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "deny-trainer", TargetRuleID: "allow-internal", RelationType: "overrides"}}
		got, err := (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(req, set)
		if err != nil {
			t.Fatal(err)
		}
		if got.Outcome != AuthorizationNotAllowed || len(got.MatchedRuleIDs) != 1 || got.MatchedRuleIDs[0] != "deny-trainer" {
			t.Fatalf("unexpected decision: %#v", got)
		}
	})
	t.Run("requires", func(t *testing.T) {
		req, set := authorizationRegistryFixture()
		set.RuleSet.Rules = []Rule{
			{ID: "source", Effect: "allowed", When: []Condition{{Path: "resource.visibility", Operator: "equals", Value: "internal"}}, Rationale: "source"},
			{ID: "target", Effect: "allowed", When: []Condition{{Path: "subject.id", Operator: "equals", Value: "owner"}}, Rationale: "target"},
		}
		set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "source", TargetRuleID: "target", RelationType: "requires"}}
		got, err := (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(req, set)
		if err != nil {
			t.Fatal(err)
		}
		if got.Outcome != AuthorizationNotAllowed {
			t.Fatalf("requirement must not grant: %#v", got)
		}
	})
	t.Run("excludes conflict", func(t *testing.T) {
		req, set := authorizationRegistryFixture()
		set.RuleSet.Rules[1].When = []Condition{{Path: "subject.id", Operator: "equals", Value: "trainer"}}
		set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "allow-internal", TargetRuleID: "deny-trainer", RelationType: "excludes"}}
		got, err := (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(req, set)
		if err != nil {
			t.Fatal(err)
		}
		if got.Outcome != AuthorizationIndeterminate {
			t.Fatalf("conflict must be indeterminate: %#v", got)
		}
	})
	t.Run("refines", func(t *testing.T) {
		req, set := authorizationRegistryFixture()
		set.RuleSet.Rules = []Rule{
			{ID: "base", Effect: "not_allowed", When: []Condition{{Path: "resource.visibility", Operator: "equals", Value: "internal"}}, Rationale: "base"},
			{ID: "refinement", Effect: "allowed", When: []Condition{{Path: "resource.visibility", Operator: "equals", Value: "internal"}}, Rationale: "refinement"},
		}
		set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "refinement", TargetRuleID: "base", RelationType: "refines"}}
		got, err := (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(req, set)
		if err != nil {
			t.Fatal(err)
		}
		if got.Outcome != AuthorizationAllowed || len(got.MatchedRuleIDs) != 1 || got.MatchedRuleIDs[0] != "refinement" {
			t.Fatalf("unexpected decision: %#v", got)
		}
	})
	t.Run("missing relation fact", func(t *testing.T) {
		req, set := authorizationRegistryFixture()
		set.RuleSet.Rules[1].When = []Condition{{Path: "facts.approval", Operator: "equals", Value: true}}
		set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "deny-trainer", TargetRuleID: "allow-internal", RelationType: "overrides"}}
		got, err := (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(req, set)
		if err != nil {
			t.Fatal(err)
		}
		if got.Outcome != AuthorizationIndeterminate || len(got.MissingContext) != 1 || got.MissingContext[0] != "facts.approval" {
			t.Fatalf("missing fact must remain indeterminate: %#v", got)
		}
	})
	t.Run("overrides ignores unresolved source when target cannot match", func(t *testing.T) {
		req, set := authorizationRegistryFixture()
		set.RuleSet.Rules[0].When = []Condition{{Path: "subject.id", Operator: "equals", Value: "not-trainer"}}
		set.RuleSet.Rules[1].When = []Condition{{Path: "facts.approval", Operator: "equals", Value: true}}
		set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "deny-trainer", TargetRuleID: "allow-internal", RelationType: "overrides"}}
		got, err := (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(req, set)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rationale == "Нельзя определить действие связи overrides: отсутствуют факты для потенциально конфликтующих правил." {
			t.Fatalf("irrelevant override relation made the decision indeterminate: %#v", got)
		}
	})
}

func TestAuthorizationRelationsRejectInvalidReferencesAndTypes(t *testing.T) {
	_, set := authorizationRegistryFixture()
	set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "missing", TargetRuleID: "allow-internal", RelationType: "overrides"}}
	if err := validateAuthorizationRelations(set); err == nil {
		t.Fatal("unknown endpoint must be rejected")
	}
	set.Relations = []AuthorizationRuleRelation{{SourceRuleID: "deny-trainer", TargetRuleID: "allow-internal", RelationType: "unknown"}}
	if err := validateAuthorizationRelations(set); err == nil {
		t.Fatal("unknown relation type must be rejected")
	}
}

func TestNormalizeLegacyRegistryEffectIsScopedToKnownDeadlineV6Row(t *testing.T) {
	t.Run("known v6 source effect is normalized at read time", func(t *testing.T) {
		got, err := normalizeLegacyRegistryEffect("sisflow-governance-access.default", 6,
			"governance-deadline-worker-can-escalate-overdue-request", "allow")
		if err != nil {
			t.Fatal(err)
		}
		if got != AuthorizationAllowed {
			t.Fatalf("got %q, want %q", got, AuthorizationAllowed)
		}
	})
	t.Run("same effect in another version remains invalid", func(t *testing.T) {
		if _, err := normalizeLegacyRegistryEffect("sisflow-governance-access.default", 7,
			"governance-deadline-worker-can-escalate-overdue-request", "allow"); err == nil {
			t.Fatal("unexpected legacy normalization outside exact pinned v6 row")
		}
	})
	t.Run("unrelated invalid effect remains fail closed", func(t *testing.T) {
		if _, err := normalizeLegacyRegistryEffect("sisflow-governance-access.default", 6,
			"unrelated-rule", "allow"); err == nil {
			t.Fatal("unexpected normalization of unrelated rule")
		}
	})
}
