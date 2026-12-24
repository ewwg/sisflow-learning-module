package policy

import (
	"strings"
	"testing"
)

func TestAuthorizationEngineRejectsCallerSuppliedServerResolvedFacts(t *testing.T) {
	reservedFacts := []string{
		"subject.id",
		"subject.role.owner",
		"resource.id",
		"resource.process.access",
		"operation.name",
		"scope",
	}

	for _, key := range reservedFacts {
		t.Run(key, func(t *testing.T) {
			req, rules := authorizationFixture()
			req.Facts = map[string]any{key: true}

			_, err := (AuthorizationEngine{}).Evaluate(req, rules)
			if err == nil {
				t.Fatalf("caller-supplied server-resolved fact %q must be rejected", key)
			}
			if !strings.Contains(err.Error(), "server-resolved") {
				t.Fatalf("expected server-resolved fact rejection for %q, got: %v", key, err)
			}
		})
	}
}

func TestAuthorizationEngineAcceptsNonReservedFactNamespace(t *testing.T) {
	req, rules := authorizationFixture()
	req.Facts = map[string]any{"facts.review_status": "approved"}
	rules.Rules = append(rules.Rules, Rule{
		ID: "allow-reviewed", Effect: AuthorizationAllowed, Priority: 20, Order: 2,
		When:      []Condition{{Path: "facts.review_status", Operator: "equals", Value: "approved"}},
		Rationale: "Review status is supplied as a domain fact.",
	})

	got, err := (AuthorizationEngine{}).Evaluate(req, rules)
	if err != nil {
		t.Fatalf("non-reserved fact should remain evaluable: %v", err)
	}
	if got.Outcome != AuthorizationAllowed {
		t.Fatalf("expected domain fact to participate in evaluation, got %#v", got)
	}
}
