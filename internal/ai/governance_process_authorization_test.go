package ai

import "testing"

func TestGovernanceResourceMatches(t *testing.T) {
	tests := []struct {
		pattern  string
		resource string
		want     bool
	}{
		{pattern: "*", resource: "assignment.123", want: true},
		{pattern: "assignment.*", resource: "assignment.123", want: true},
		{pattern: "workflow.*", resource: "assignment.123", want: false},
		{pattern: "department.methodology", resource: "department.methodology", want: true},
		{pattern: "department.*", resource: "department.methodology", want: true},
		{pattern: "owner", resource: "owner", want: true},
		{pattern: "owner", resource: "workflow.owner", want: false},
	}
	for _, tt := range tests {
		if got := governanceResourceMatches(tt.pattern, tt.resource); got != tt.want {
			t.Errorf("governanceResourceMatches(%q, %q) = %v, want %v", tt.pattern, tt.resource, got, tt.want)
		}
	}
}

func TestGovernanceRegistryIdentityForPolicyGraphVersion(t *testing.T) {
	tests := []struct {
		version int
		policy  string
		ruleSet string
	}{
		{version: 7, policy: governanceAccessPolicyID, ruleSet: governanceAccessRuleSetID},
		{version: 23, policy: governanceAccessPolicyID, ruleSet: governanceAccessRuleSetID},
		{version: 24, policy: governanceAccessPolicyV24ID, ruleSet: governanceAccessRuleSetV24ID},
		{version: 25},
	}
	for _, tt := range tests {
		policyID, ruleSetID := governanceRegistryIdentityForPolicyGraphVersion(tt.version)
		if policyID != tt.policy || ruleSetID != tt.ruleSet {
			t.Errorf("version %d resolved Registry identity (%q, %q), want (%q, %q)",
				tt.version, policyID, ruleSetID, tt.policy, tt.ruleSet)
		}
	}
}
