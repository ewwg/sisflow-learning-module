package ai

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGovernanceToolDoesNotAcceptClientActorIdentity(t *testing.T) {
	tool := (&GovernanceRuntime{}).Tool()
	if tool.Function.Name != "governance_execute" {
		t.Fatalf("tool name=%q", tool.Function.Name)
	}
	var schema map[string]any
	if err := json.Unmarshal(tool.Function.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	if schema["additionalProperties"] != false {
		t.Fatalf("Governance tool must reject unknown fields: %#v", schema)
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("missing tool properties: %#v", schema)
	}
	operations := map[string]bool{}
	for _, op := range properties["operation"].(map[string]any)["enum"].([]any) {
		operations[op.(string)] = true
	}
	for _, required := range []string{"reauthorize_process_policy", "read_process", "read_process_events", "send_message", "send_request", "send_recommendation", "open_consultation", "submit_report", "list_interactions", "read_interaction"} {
		if !operations[required] {
			t.Errorf("Governance tool does not expose %q", required)
		}
	}
	for _, forbidden := range []string{"actor_id", "participant_id", "role", "user_id"} {
		if _, exists := properties[forbidden]; exists {
			t.Errorf("client-controlled identity field %q must not be exposed", forbidden)
		}
	}
	if !strings.Contains(tool.Function.Description, "текущей AI-роли") {
		t.Fatalf("tool description does not bind actor to active role: %s", tool.Function.Description)
	}
}

func TestGovernanceRoleMapping(t *testing.T) {
	cases := map[Role]string{
		RoleOwner:           "owner",
		RoleCurator:         "curator",
		RoleTrainer:         "trainer",
		RolePsychologist:    "psychologist",
		RoleContentProvider: "content-provider",
	}
	for role, want := range cases {
		if got := governanceParticipantForRole(role); got != want {
			t.Errorf("role %q maps to %q, want %q", role, got, want)
		}
	}
	if got := governanceParticipantForRole(Role("custom_role")); got != "custom-role" {
		t.Fatalf("dynamic role mapped to %q, want custom-role", got)
	}
}

func TestBindGovernanceInteractionProcessUsesPinnedAssignmentProcess(t *testing.T) {
	args := governanceToolArgs{Operation: "send_request"}
	if err := bindGovernanceInteractionProcess(&args, "process-pinned"); err != nil {
		t.Fatal(err)
	}
	if args.ProcessID != "process-pinned" {
		t.Fatalf("process_id = %q, want pinned process", args.ProcessID)
	}

	args.ProcessID = "another-process"
	if err := bindGovernanceInteractionProcess(&args, "process-pinned"); err == nil {
		t.Fatal("interaction must not escape the assignment's pinned process")
	}
}

func TestBindGovernanceInteractionProcessLeavesNonInteractionCommandsAlone(t *testing.T) {
	args := governanceToolArgs{Operation: "read_process"}
	if err := bindGovernanceInteractionProcess(&args, "process-pinned"); err != nil {
		t.Fatal(err)
	}
	if args.ProcessID != "" {
		t.Fatalf("non-interaction command process_id unexpectedly changed to %q", args.ProcessID)
	}
}
