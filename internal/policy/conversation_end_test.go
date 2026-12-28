package policy

import "testing"

func TestConversationEndRulesRequireExplicitServerFacts(t *testing.T) {
	allow := Rule{ID: "allow", Effect: "allowed", When: []Condition{
		{Path: "resident.exit_allowed", Operator: "equals", Value: true},
		{Path: "representative.can_end_contact", Operator: "equals", Value: true},
		{Path: "access.exit_allowed", Operator: "equals", Value: true},
		{Path: "procedures.blocking_contact", Operator: "equals", Value: false},
	}}
	facts := map[string]any{"resident.exit_allowed": true, "representative.can_end_contact": true, "access.exit_allowed": true, "procedures.blocking_contact": false}
	matched, missing := matchAuthorizationConditions(allow.When, facts)
	if !matched || len(missing) != 0 {
		t.Fatalf("expected allow match, got matched=%v missing=%v", matched, missing)
	}
	delete(facts, "access.exit_allowed")
	matched, missing = matchAuthorizationConditions(allow.When, facts)
	if matched || len(missing) != 1 || missing[0] != "access.exit_allowed" {
		t.Fatalf("missing authoritative fact must not allow: matched=%v missing=%v", matched, missing)
	}
}

func TestConversationEndExplicitDenialRule(t *testing.T) {
	deny := Rule{ID: "mode-deny", Effect: "not_allowed", When: []Condition{{Path: "resident.exit_allowed", Operator: "equals", Value: false}}}
	matched, missing := matchAuthorizationConditions(deny.When, map[string]any{"resident.exit_allowed": false})
	if !matched || len(missing) != 0 {
		t.Fatalf("expected explicit denial, got matched=%v missing=%v", matched, missing)
	}
}

func TestPolicyDocumentRejectsEmptyOrDuplicateRules(t *testing.T) {
	good := Document{PolicyID: ConversationEndPolicyID, Version: 1, Scope: "conversation.end", Rules: []Rule{{ID: "allow", Effect: "allowed", When: []Condition{{Path: "resident.exit_allowed", Operator: "equals", Value: true}}}}}
	if err := validateDocument(good); err != nil {
		t.Fatalf("valid document rejected: %v", err)
	}
	duplicate := good
	duplicate.Rules = append(duplicate.Rules, good.Rules[0])
	if err := validateDocument(duplicate); err == nil {
		t.Fatal("duplicate rule id accepted")
	}
	unsupported := good
	unsupported.Rules = []Rule{{ID: "bad", Effect: "deny", When: []Condition{{Path: "x", Operator: "equals", Value: true}}}}
	if err := validateDocument(unsupported); err == nil {
		t.Fatal("unsupported effect accepted")
	}
}
