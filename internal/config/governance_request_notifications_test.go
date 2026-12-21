package config

import (
	"testing"

	"github.com/sisflow/learning-module/notifications"
)

func TestEnsureGovernanceRequestNotificationRulesMergesWithoutOverriding(t *testing.T) {
	custom := notifications.PolicyConfig{Rules: []notifications.NotificationRule{{
		ID: "governance-request-received", Enabled: false, EventTypes: []string{"custom"}, Title: "Custom override",
	}}}
	ensureGovernanceRequestNotificationRules(&custom)
	if len(custom.Rules) != 7 {
		t.Fatalf("expected seven lifecycle rules, got %d", len(custom.Rules))
	}
	if custom.Rules[0].Enabled || custom.Rules[0].Title != "Custom override" {
		t.Fatal("explicitly configured rule must not be overwritten")
	}
	seen := map[string]bool{}
	for _, rule := range custom.Rules {
		if seen[rule.ID] {
			t.Fatalf("duplicate rule id %q", rule.ID)
		}
		seen[rule.ID] = true
	}
}
