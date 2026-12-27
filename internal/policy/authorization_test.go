package policy

import "testing"

func authorizationFixture() (AuthorizationRequest, RuleSet) {
	req := AuthorizationRequest{
		DecisionTypeID: "authorization.operation",
		Operation:      "kb.document.read",
		Scope:          "kb.document",
		Subject:        AuthorizationSubject{Kind: "ai_role", ID: "trainer"},
		Resource: AuthorizationResource{
			Type: "kb_document", ID: "curriculum",
			Attributes: map[string]any{"resource.visibility": "internal"},
		},
	}
	rules := RuleSet{
		RuleSetID: "authorization.default", Version: 1,
		DecisionTypeID: "authorization.operation", Scope: "kb.document",
		Outcomes: []string{"allowed", "not_allowed", "indeterminate"},
		Rules: []Rule{
			{ID: "deny-private", Effect: "not_allowed", Priority: 100, Order: 0,
				When:      []Condition{{Path: "resource.visibility", Operator: "equals", Value: "private"}},
				Rationale: "Private resource is denied."},
			{ID: "allow-internal", Effect: "allowed", Priority: 10, Order: 1,
				When:      []Condition{{Path: "resource.visibility", Operator: "equals", Value: "internal"}},
				Rationale: "Internal resource is allowed."},
		},
	}
	return req, rules
}

func TestAuthorizationEngineAllowsWhenNoDenyCanMatch(t *testing.T) {
	req, rules := authorizationFixture()
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationAllowed || len(got.MatchedRuleIDs) != 1 || got.MatchedRuleIDs[0] != "allow-internal" {
		t.Fatalf("unexpected decision: %#v", got)
	}
}

func TestAuthorizationEngineDenyOverridesAllow(t *testing.T) {
	req, rules := authorizationFixture()
	rules.Rules = append(rules.Rules, Rule{
		ID: "deny-trainer", Effect: "not_allowed", Priority: 1, Order: 2,
		When:      []Condition{{Path: "subject.id", Operator: "equals", Value: "trainer"}},
		Rationale: "This subject is denied.",
	})
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationNotAllowed || len(got.MatchedRuleIDs) != 1 || got.MatchedRuleIDs[0] != "deny-trainer" {
		t.Fatalf("deny must override allow regardless of priority: %#v", got)
	}
}

func TestAuthorizationEngineMissingPotentialDenyIsIndeterminate(t *testing.T) {
	req, rules := authorizationFixture()
	rules.Rules = append(rules.Rules, Rule{
		ID: "deny-unconfirmed", Effect: "not_allowed", Priority: 1000, Order: 2,
		When:      []Condition{{Path: "facts.review_status", Operator: "equals", Value: "blocked"}},
		Rationale: "Blocked review.",
	})
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationIndeterminate || len(got.MissingContext) != 1 || got.MissingContext[0] != "facts.review_status" {
		t.Fatalf("missing deny fact must not be treated as false: %#v", got)
	}
}

func TestAuthorizationEngineKnownMismatchMakesDenyInapplicable(t *testing.T) {
	req, rules := authorizationFixture()
	rules.Rules = append(rules.Rules, Rule{
		ID: "deny-unconfirmed", Effect: "not_allowed", Priority: 1000, Order: 2,
		When: []Condition{
			{Path: "resource.visibility", Operator: "equals", Value: "private"},
			{Path: "facts.review_status", Operator: "equals", Value: "blocked"},
		},
		Rationale: "Blocked private review.",
	})
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationAllowed {
		t.Fatalf("a known mismatch should make the deny rule inapplicable: %#v", got)
	}
}

func TestAuthorizationEngineMissingPotentialAllowIsIndeterminate(t *testing.T) {
	req, rules := authorizationFixture()
	rules.Rules = []Rule{{
		ID: "allow-after-process-access", Effect: AuthorizationAllowed, Priority: 10, Order: 0,
		When:      []Condition{{Path: "resource.process.access", Operator: "equals", Value: true}},
		Rationale: "Process access is confirmed.",
	}}
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationIndeterminate || len(got.MissingContext) != 1 || got.MissingContext[0] != "resource.process.access" {
		t.Fatalf("missing allow fact must remain indeterminate, not default-deny: %#v", got)
	}
}

func TestAuthorizationEngineKnownAllowRemainsAllowedWithOtherUnknownAllow(t *testing.T) {
	req, rules := authorizationFixture()
	rules.Rules = append(rules.Rules, Rule{
		ID: "allow-needs-extra-fact", Effect: AuthorizationAllowed, Priority: 20, Order: 2,
		When:      []Condition{{Path: "facts.extra_approval", Operator: "equals", Value: true}},
		Rationale: "Extra approval is present.",
	})
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationAllowed {
		t.Fatalf("a separately matched allow must remain sufficient: %#v", got)
	}
}

func TestAuthorizationEngineDefaultsToDeny(t *testing.T) {
	req, rules := authorizationFixture()
	req.Resource.Attributes["resource.visibility"] = "restricted"
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationNotAllowed || len(got.MatchedRuleIDs) != 0 {
		t.Fatalf("unmatched request must be denied: %#v", got)
	}
}

func TestAuthorizationEngineRejectsCallerOverrideOfIdentityFacts(t *testing.T) {
	for _, key := range []string{"subject.id", "access_control.explicit_deny"} {
		req, rules := authorizationFixture()
		req.Facts = map[string]any{key: true}
		if _, err := (AuthorizationEngine{}).Evaluate(req, rules); err == nil {
			t.Fatalf("caller must not override server-resolved fact %q", key)
		}
	}
}

func TestAuthorizationEngineRejectsDecisionTypeOrScopeMismatch(t *testing.T) {
	req, rules := authorizationFixture()
	req.DecisionTypeID = "conversation.end"
	if _, err := (AuthorizationEngine{}).Evaluate(req, rules); err == nil {
		t.Fatal("decision type mismatch must fail")
	}
	req.DecisionTypeID = rules.DecisionTypeID
	req.Scope = "kb.note"
	if _, err := (AuthorizationEngine{}).Evaluate(req, rules); err == nil {
		t.Fatal("scope mismatch must fail")
	}
}

func TestAuthorizationEngineRejectsInvalidRuleSet(t *testing.T) {
	req, rules := authorizationFixture()
	rules.Outcomes = []string{"allowed", "not_allowed"}
	if _, err := (AuthorizationEngine{}).Evaluate(req, rules); err == nil {
		t.Fatal("Rule Set without indeterminate outcome must fail validation")
	}
}

func TestAuthorizationEnginePreservesExplicitFalseFact(t *testing.T) {
	req, rules := authorizationFixture()
	req.Subject.Attributes = map[string]any{"subject.suspended": false}
	rules.Rules = []Rule{{
		ID: "deny-suspended", Effect: "not_allowed", Priority: 1,
		When:      []Condition{{Path: "subject.suspended", Operator: "equals", Value: false}},
		Rationale: "Explicit false condition.",
	}}
	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != AuthorizationNotAllowed {
		t.Fatalf("explicit false is a present fact, not missing: %#v", got)
	}
}

func TestAccessControlFactsAreServerResolved(t *testing.T) {
	for _, key := range []string{
		"access_control.explicit_deny",
		"access_control.allowlist_applies",
		"access_control.in_allowlist",
	} {
		if !isServerResolvedAuthorizationFact(key) {
			t.Errorf("%q must be server-resolved", key)
		}
	}
}
