package policy

import (
	"reflect"
	"testing"
)

// TestResidentConversationEndPolicyCase is the large, deterministic policy
// case for a resident who asks the Trainer to end an active conversation.
// It exercises the exact rules projected by
// db/migrations/20261219_02_conversation_policy_registry.sql.
func TestResidentConversationEndPolicyCase(t *testing.T) {
	rules := []Rule{
		{
			ID: "end-denied-resident-mode", Effect: "not_allowed", Priority: 100, Order: 0,
			When:      []Condition{{Path: "resident.exit_allowed", Operator: "equals", Value: false}},
			Rationale: "Текущий режим резидента не допускает выход из контакта.",
		},
		{
			ID: "end-denied-representative-authority", Effect: "not_allowed", Priority: 100, Order: 1,
			When:      []Condition{{Path: "representative.can_end_contact", Operator: "equals", Value: false}},
			Rationale: "У представителя нет полномочия завершить этот контакт.",
		},
		{
			ID: "end-denied-access-order", Effect: "not_allowed", Priority: 100, Order: 2,
			When:      []Condition{{Path: "access.exit_allowed", Operator: "equals", Value: false}},
			Rationale: "Применимый порядок доступа не допускает завершение контакта сейчас.",
		},
		{
			ID: "end-denied-blocking-procedure", Effect: "not_allowed", Priority: 100, Order: 3,
			When:      []Condition{{Path: "procedures.blocking_contact", Operator: "equals", Value: true}},
			Rationale: "Есть незавершённая процедура, препятствующая завершению контакта.",
		},
		{
			ID: "end-allowed", Effect: "allowed", Priority: 10, Order: 4,
			When: []Condition{
				{Path: "resident.exit_allowed", Operator: "equals", Value: true},
				{Path: "representative.can_end_contact", Operator: "equals", Value: true},
				{Path: "access.exit_allowed", Operator: "equals", Value: true},
				{Path: "procedures.blocking_contact", Operator: "equals", Value: false},
			},
			Rationale: "Все необходимые условия завершения подтверждены серверным контекстом.",
		},
	}

	allClear := map[string]any{
		"resident.exit_allowed":          true,
		"representative.can_end_contact": true,
		"access.exit_allowed":            true,
		"procedures.blocking_contact":    false,
	}

	tests := []struct {
		name          string
		facts         map[string]any
		wantDecision  string
		wantRule      []string
		wantMissing   []string
		wantRationale string
	}{
		{
			name: "resident asks to end but current mode forbids it",
			facts: map[string]any{
				"resident.exit_allowed":          false,
				"representative.can_end_contact": true,
				"access.exit_allowed":            true,
				"procedures.blocking_contact":    false,
			},
			wantDecision:  "not_allowed",
			wantRule:      []string{"end-denied-resident-mode"},
			wantRationale: "Текущий режим резидента не допускает выход из контакта.",
		},
		{
			name:          "all conditions allow completion",
			facts:         allClear,
			wantDecision:  "allowed",
			wantRule:      []string{"end-allowed"},
			wantRationale: "Все необходимые условия завершения подтверждены серверным контекстом.",
		},
		{
			name: "representative lacks authority",
			facts: map[string]any{
				"resident.exit_allowed":          true,
				"representative.can_end_contact": false,
				"access.exit_allowed":            true,
				"procedures.blocking_contact":    false,
			},
			wantDecision:  "not_allowed",
			wantRule:      []string{"end-denied-representative-authority"},
			wantRationale: "У представителя нет полномочия завершить этот контакт.",
		},
		{
			name: "access order forbids exit",
			facts: map[string]any{
				"resident.exit_allowed":          true,
				"representative.can_end_contact": true,
				"access.exit_allowed":            false,
				"procedures.blocking_contact":    false,
			},
			wantDecision:  "not_allowed",
			wantRule:      []string{"end-denied-access-order"},
			wantRationale: "Применимый порядок доступа не допускает завершение контакта сейчас.",
		},
		{
			name: "blocking procedure exists",
			facts: map[string]any{
				"resident.exit_allowed":          true,
				"representative.can_end_contact": true,
				"access.exit_allowed":            true,
				"procedures.blocking_contact":    true,
			},
			wantDecision:  "not_allowed",
			wantRule:      []string{"end-denied-blocking-procedure"},
			wantRationale: "Есть незавершённая процедура, препятствующая завершению контакта.",
		},
		{
			name: "missing resident mode is not an implicit denial or allow",
			facts: map[string]any{
				"representative.can_end_contact": true,
				"access.exit_allowed":            true,
				"procedures.blocking_contact":    false,
			},
			wantDecision:  "indeterminate",
			wantRule:      []string{},
			wantMissing:   []string{"resident.exit_allowed"},
			wantRationale: "Нельзя подтвердить отсутствие запрещающего правила: отсутствуют необходимые факты.",
		},
		{
			name:         "empty context is indeterminate",
			facts:        map[string]any{},
			wantDecision: "indeterminate",
			wantRule:     []string{},
			wantMissing: []string{
				"access.exit_allowed",
				"procedures.blocking_contact",
				"representative.can_end_contact",
				"resident.exit_allowed",
			},
			wantRationale: "Нельзя подтвердить отсутствие запрещающего правила: отсутствуют необходимые факты.",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			decision, matched, rationale, missing := evaluateRules(rules, tc.facts)
			if decision != tc.wantDecision {
				t.Fatalf("decision=%q, want %q; matched=%v missing=%v", decision, tc.wantDecision, matched, missing)
			}
			if !reflect.DeepEqual(matched, tc.wantRule) {
				t.Fatalf("matched rules=%v, want %v", matched, tc.wantRule)
			}
			if !equalPolicyCaseStrings(missing, tc.wantMissing) {
				t.Fatalf("missing facts=%v, want %v", missing, tc.wantMissing)
			}
			if rationale != tc.wantRationale {
				t.Fatalf("rationale=%q, want %q", rationale, tc.wantRationale)
			}
		})
	}
}

// A known denial must win even when other, unrelated facts are absent. This
// is the critical behavior for the Trainer refusal: one authoritative false
// fact is sufficient to match the high-priority denial rule.
func TestResidentModeDenialWinsWithOtherFactsMissing(t *testing.T) {
	rules := []Rule{
		{ID: "end-denied-resident-mode", Effect: "not_allowed", Priority: 100,
			When:      []Condition{{Path: "resident.exit_allowed", Operator: "equals", Value: false}},
			Rationale: "Текущий режим резидента не допускает выход из контакта."},
		{ID: "end-allowed", Effect: "allowed", Priority: 10,
			When:      []Condition{{Path: "resident.exit_allowed", Operator: "equals", Value: true}},
			Rationale: "Разрешено."},
	}
	decision, matched, rationale, _ := evaluateRules(rules, map[string]any{"resident.exit_allowed": false})
	if decision != "not_allowed" || !reflect.DeepEqual(matched, []string{"end-denied-resident-mode"}) {
		t.Fatalf("expected resident-mode denial, got decision=%q matched=%v", decision, matched)
	}
	if rationale != "Текущий режим резидента не допускает выход из контакта." {
		t.Fatalf("unexpected refusal rationale %q", rationale)
	}
}

func equalPolicyCaseStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// evaluateRules is a test adapter only. Production conversation-end decisions
// are evaluated by AuthorizationEngine through AuthorizationService.
func evaluateRules(rules []Rule, facts map[string]any) (string, []string, string, []string) {
	request := AuthorizationRequest{
		DecisionTypeID: "conversation.end", Operation: "conversation.end", Scope: "conversation.end",
		Subject:      AuthorizationSubject{Kind: "participant", ID: "test-participant"},
		Resource:     AuthorizationResource{Type: "conversation", ID: "test-conversation"},
		trustedFacts: facts,
	}
	ruleSet := RuleSet{RuleSetID: ConversationEndPolicyID + ".default", Version: 1,
		PolicyID: ConversationEndPolicyID, PolicyVersion: 1, DecisionTypeID: "conversation.end",
		Scope: "conversation.end", Outcomes: []string{AuthorizationAllowed, AuthorizationNotAllowed, AuthorizationIndeterminate}, Rules: rules}
	decision, err := (AuthorizationEngine{}).Evaluate(request, ruleSet)
	if err != nil {
		panic(err)
	}
	return decision.Outcome, decision.MatchedRuleIDs, decision.Rationale, decision.MissingContext
}
