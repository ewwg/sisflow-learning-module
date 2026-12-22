package governance

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPolicyV15DepartmentHeadsCanReplyToOwnerOnly(t *testing.T) {
	orgRaw, err := os.ReadFile("../../governance/examples/v1/organization-v7.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var org OrganizationGraph
	if err := json.Unmarshal(orgRaw, &org); err != nil {
		t.Fatal(err)
	}

	policyRaw, err := os.ReadFile("../../governance/examples/v1/policy-v15.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var policy PolicyGraph
	if err := json.Unmarshal(policyRaw, &policy); err != nil {
		t.Fatal(err)
	}
	if err := validatePolicy(policy, DefaultCommands()); err != nil {
		t.Fatalf("Policy v15 invalid: %v", err)
	}

	heads := map[string]string{
		"methodology-head":              "methodology_head",
		"regime-control-head":           "regime_control_head",
		"profile-block-head":            "profile_block_head",
		"administrative-apparatus-head": "administrative_apparatus_head",
	}
	engine := AuthorityEngine{}
	for participantID, roleID := range heads {
		request := engine.AuthorizeForRecipient(org, policy, "owner", participantID, "governance.request.send", "interaction.*", map[string]any{
			"interaction_type": "request", "recipient_id": participantID,
		})
		if !request.Decision.Allowed {
			t.Errorf("Owner must be able to send a request to %s: %+v", participantID, request.Decision)
		}

		result := engine.AuthorizeForRecipient(org, policy, participantID, "owner", "governance.report.submit", "interaction.*", map[string]any{
			"interaction_type": "report", "recipient_id": "owner", "related_id": "request-id",
		})
		if !result.Decision.Allowed {
			t.Errorf("%s (%s) must be able to reply to Owner: %+v", participantID, roleID, result.Decision)
		}
	}

	denied := engine.AuthorizeForRecipient(org, policy, "profile-block-head", "trainer", "governance.report.submit", "interaction.*", map[string]any{
		"interaction_type": "report", "recipient_id": "trainer", "related_id": "request-id",
	})
	if denied.Decision.Allowed {
		t.Fatalf("department head unexpectedly gained report permission to trainer: %+v", denied.Decision)
	}
}
