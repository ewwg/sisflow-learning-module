package policy

import (
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func normalizedRuleSetRows(relationCount int64) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"rule_set_id", "version", "policy_id", "policy_version",
		"decision_type_id", "scope", "outcomes", "rule_id", "effect",
		"priority", "rule_order", "conditions", "rationale", "relation_count",
	}).AddRow(
		"resident-conversation-end.default", 1,
		ConversationEndPolicyID, 1, "conversation.end", "conversation.end",
		[]byte(`["allowed","not_allowed","indeterminate"]`),
		"end-denied-resident-mode", "not_allowed", 100, 0,
		[]byte(`[{"path":"resident.exit_allowed","operator":"equals","value":false}]`),
		"Режим не допускает выход.", relationCount,
	).AddRow(
		"resident-conversation-end.default", 1,
		ConversationEndPolicyID, 1, "conversation.end", "conversation.end",
		[]byte(`["allowed","not_allowed","indeterminate"]`),
		"end-allowed", "allowed", 10, 4,
		[]byte(`[{"path":"resident.exit_allowed","operator":"equals","value":true}]`),
		"Условия подтверждены.", relationCount,
	)
}

func TestActiveRuleSetLoadsNormalizedRules(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery(`(?s)SELECT\s+rs\.rule_set_id.*ORDER BY r\.priority DESC, r\.rule_order ASC, r\.rule_id ASC`).
		WithArgs(ConversationEndPolicyID, ConversationEndPolicyID+".default").
		WillReturnRows(normalizedRuleSetRows(0))

	got, err := (&Engine{DB: db}).ActiveRuleSet(t.Context(), ConversationEndPolicyID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RuleSetID != ConversationEndPolicyID+".default" ||
		got.PolicyVersion != 1 || got.DecisionTypeID != "conversation.end" {
		t.Fatalf("unexpected Rule Set metadata: %#v", got)
	}
	if len(got.Rules) != 2 || got.Rules[0].ID != "end-denied-resident-mode" ||
		got.Rules[1].ID != "end-allowed" {
		t.Fatalf("normalized rules not loaded in deterministic order: %#v", got.Rules)
	}
	if got.Rules[0].Order != 0 || got.Rules[1].Order != 4 {
		t.Fatalf("source order was not preserved: %#v", got.Rules)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActiveRuleSetRejectsUnimplementedRelations(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery(`(?s)SELECT\s+rs\.rule_set_id.*ORDER BY r\.priority DESC, r\.rule_order ASC, r\.rule_id ASC`).
		WithArgs(ConversationEndPolicyID, ConversationEndPolicyID+".default").
		WillReturnRows(normalizedRuleSetRows(1))

	if _, err := (&Engine{DB: db}).ActiveRuleSet(t.Context(), ConversationEndPolicyID); err == nil {
		t.Fatal("Rule Set with unsupported relations must not be evaluated")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestConversationEndUsesSharedAuthorizationEngineDenyOverrides(t *testing.T) {
	rules := []Rule{
		{
			ID: "first-denial", Effect: "not_allowed", Priority: 100, Order: 0,
			When:      []Condition{{Path: "resident.exit_allowed", Operator: "equals", Value: false}},
			Rationale: "Первое правило.",
		},
		{
			ID: "second-denial", Effect: "not_allowed", Priority: 100, Order: 1,
			When:      []Condition{{Path: "representative.can_end_contact", Operator: "equals", Value: false}},
			Rationale: "Второе правило.",
		},
	}
	decision, matched, rationale, missing := evaluateRules(rules, map[string]any{
		"resident.exit_allowed":          false,
		"representative.can_end_contact": false,
	})
	if decision != "not_allowed" || len(matched) != 2 || matched[0] != "first-denial" || matched[1] != "second-denial" ||
		rationale != "Первое правило." || len(missing) != 0 {
		t.Fatalf("shared AuthorizationEngine deny-overrides evaluation changed: decision=%s matched=%v rationale=%q missing=%v",
			decision, matched, rationale, missing)
	}
}

func TestActiveRuleSetRejectsMissingNormalizedProjection(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery(`(?s)SELECT\s+rs\.rule_set_id.*ORDER BY r\.priority DESC, r\.rule_order ASC, r\.rule_id ASC`).
		WithArgs(ConversationEndPolicyID, ConversationEndPolicyID+".default").
		WillReturnRows(sqlmock.NewRows([]string{
			"rule_set_id", "version", "policy_id", "policy_version",
			"decision_type_id", "scope", "outcomes", "rule_id", "effect",
			"priority", "rule_order", "conditions", "rationale", "relation_count",
		}))

	if _, err := (&Engine{DB: db}).ActiveRuleSet(t.Context(), ConversationEndPolicyID); err == nil {
		t.Fatal("missing normalized Rule Set must fail closed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
