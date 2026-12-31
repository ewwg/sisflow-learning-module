package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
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
	for _, required := range []string{"reauthorize_process_policy", "read_process", "read_process_events", "end_user_dialogue", "record_user_dialogue_end_request", "complete_user_dialogue", "send_message", "send_request", "send_recommendation", "open_consultation", "submit_report", "list_interactions", "read_interaction"} {
		if !operations[required] {
			t.Errorf("Governance tool does not expose %q", required)
		}
	}
	if operations["check_user_dialogue_end"] {
		t.Fatal("separate conversation-end preflight operation must not be exposed; end_user_dialogue performs the single final authorization")
	}
	for _, forbidden := range []string{"actor_id", "participant_id", "role", "user_id"} {
		if _, exists := properties[forbidden]; exists {
			t.Errorf("client-controlled identity field %q must not be exposed", forbidden)
		}
	}
	if !strings.Contains(tool.Function.Description, "текущей AI-роли") {
		t.Fatalf("tool description does not bind actor to active role: %s", tool.Function.Description)
	}
	for _, phrase := range []string{"end_user_dialogue", "record_user_dialogue_end_request", "resident-conversation-end", "not_allowed", "не меняет состояние Governance-поручения", "complete_user_dialogue только передаёт отчёт", "Policy Engine", "Не используй эти операции для оценки поведения"} {
		if !strings.Contains(tool.Function.Description, phrase) {
			t.Errorf("tool description must contain %q", phrase)
		}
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

func TestGovernanceToolExposesUserDialogueExecutionMode(t *testing.T) {
	tool := (&GovernanceRuntime{}).Tool()
	var schema map[string]any
	if err := json.Unmarshal(tool.Function.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	properties := schema["properties"].(map[string]any)
	execution := properties["execution"].(map[string]any)
	executionProperties := execution["properties"].(map[string]any)
	mode := executionProperties["mode"].(map[string]any)
	values := map[string]bool{}
	for _, value := range mode["enum"].([]any) {
		values[value.(string)] = true
	}
	if !values["user_dialogue"] || !values["learning"] {
		t.Fatalf("execution.mode must expose learning and user_dialogue: %#v", mode)
	}
	assignedTo := properties["assigned_to"].(map[string]any)
	if !strings.Contains(assignedTo["description"].(string), "исполняет поручение") {
		t.Fatalf("assigned_to semantics are not documented: %#v", assignedTo)
	}
	for _, phrase := range []string{`assigned_to="trainer"`, `execution.mode="user_dialogue"`, "directive → assignment"} {
		if !strings.Contains(tool.Function.Description, phrase) {
			t.Errorf("Governance tool description must explain %q", phrase)
		}
	}
}

func TestGovernanceToolExposesSingleCallDelegationOperation(t *testing.T) {
	tool := (&GovernanceRuntime{}).Tool()
	var schema map[string]any
	if err := json.Unmarshal(tool.Function.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	properties := schema["properties"].(map[string]any)
	operations := map[string]bool{}
	for _, value := range properties["operation"].(map[string]any)["enum"].([]any) {
		operations[value.(string)] = true
	}
	if !operations["delegate_task"] {
		t.Fatal("governance_execute must expose delegate_task")
	}
	for _, required := range []string{"process_id", "title", "body", "assigned_to", "instructions", "reason", "execution"} {
		if _, ok := properties[required]; !ok {
			t.Errorf("delegate_task requires schema field %q", required)
		}
	}
	priority, ok := properties["priority"].(map[string]any)
	if !ok {
		t.Fatal("delegate_task must expose priority")
	}
	values := map[string]bool{}
	for _, value := range priority["enum"].([]any) {
		values[value.(string)] = true
	}
	if !values["P1"] || !values["P2"] {
		t.Fatalf("priority must allow P1 and P2: %#v", priority)
	}
	for _, phrase := range []string{"одну операцию delegate_task", "Dispatch и проверка результата работают асинхронно"} {
		if !strings.Contains(tool.Function.Description, phrase) {
			t.Errorf("tool description must contain %q", phrase)
		}
	}
}

func TestManagementRequestFromArgsAcceptsUserDialogueWithoutCourseFields(t *testing.T) {
	request, err := managementRequestFromArgs(governanceToolArgs{
		Title:        "Вводная беседа с Тренером",
		Body:         "Провести беседу с пользователем.",
		AssignedTo:   "trainer",
		Instructions: "Начать разговор, объяснить цель и выслушать пользователя.",
		Reason:       "Пользователь поручил организовать беседу.",
		Execution:    &governance.ExecutionSpec{Mode: "user_dialogue"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if request.AssignedTo != "trainer" || request.Execution == nil || request.Execution.Mode != "user_dialogue" {
		t.Fatalf("unexpected management request: %#v", request)
	}
}

func TestManagementRequestFromArgsRejectsCourseFieldsForUserDialogue(t *testing.T) {
	_, err := managementRequestFromArgs(governanceToolArgs{
		Title:        "Вводная беседа",
		Body:         "Провести беседу.",
		AssignedTo:   "trainer",
		Instructions: "Поговорить с пользователем.",
		Reason:       "Поручение пользователя.",
		Execution:    &governance.ExecutionSpec{Mode: "user_dialogue", CourseID: "course-1"},
	})
	if err == nil || !strings.Contains(err.Error(), "must not specify course fields") {
		t.Fatalf("expected user_dialogue course-field validation error, got %v", err)
	}
}

func TestNormalizeManagementPriority(t *testing.T) {
	cases := []struct {
		input string
		want  string
		bad   bool
	}{
		{"", "P2", false},
		{"p2", "P2", false},
		{"P1", "P1", false},
		{" p1 ", "P1", false},
		{"P0", "", true},
		{"urgent", "", true},
	}
	for _, tc := range cases {
		got, err := normalizeManagementPriority(tc.input)
		if tc.bad {
			if err == nil {
				t.Errorf("normalizeManagementPriority(%q) unexpectedly succeeded with %q", tc.input, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("normalizeManagementPriority(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
		}
	}
}

func TestManagementRequestFromArgsDefaultsPriorityToP2(t *testing.T) {
	request, err := managementRequestFromArgs(governanceToolArgs{
		Title: "Обычное поручение", Body: "Описание", AssignedTo: "trainer",
		Instructions: "Выполнить", Reason: "Плановая задача",
		Execution: &governance.ExecutionSpec{Mode: "user_dialogue"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if request.Priority != "P2" {
		t.Fatalf("priority = %q, want P2", request.Priority)
	}
}

func TestManagementRequestFromArgsKeepsP1Priority(t *testing.T) {
	request, err := managementRequestFromArgs(governanceToolArgs{
		Title: "Срочное поручение", Body: "Описание", AssignedTo: "trainer",
		Instructions: "Выполнить", Reason: "Высокий приоритет", Priority: "p1",
		Execution: &governance.ExecutionSpec{Mode: "user_dialogue"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if request.Priority != "P1" {
		t.Fatalf("priority = %q, want P1", request.Priority)
	}
}

func TestManagementRequestFromArgsRejectsUnknownPriority(t *testing.T) {
	_, err := managementRequestFromArgs(governanceToolArgs{
		Title: "Поручение", Body: "Описание", AssignedTo: "trainer",
		Instructions: "Выполнить", Reason: "Причина", Priority: "P0",
		Execution: &governance.ExecutionSpec{Mode: "user_dialogue"},
	})
	if err == nil || !strings.Contains(err.Error(), "priority must be P1 or P2") {
		t.Fatalf("expected priority validation error, got %v", err)
	}
}

func TestManagementRequestFromProcessOrArgsDefaultsLegacyPriorityToP2(t *testing.T) {
	process := governance.Process{Context: map[string]any{"management_delegation": map[string]any{
		"title": "Старое поручение", "directive_body": "Описание", "assigned_to": "trainer",
		"instructions": "Выполнить", "reason": "Причина",
		"execution": map[string]any{"mode": "user_dialogue"},
	}}}
	request, err := managementRequestFromProcessOrArgs(process, governanceToolArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if request.Priority != "P2" {
		t.Fatalf("legacy priority = %q, want P2", request.Priority)
	}
}

func TestEndUserDialogueRequiresConfiguredAuthorizationService(t *testing.T) {
	runtime := &GovernanceRuntime{Store: &governance.GraphStore{}}
	ctx := WithGovernanceExecutionConversation(context.Background(), "conversation-1")
	ctx = WithGovernanceExecutionMessage(ctx, 42)
	_, err := runtime.Execute(ctx, Role("trainer"), `{"operation":"end_user_dialogue","reason":"test"}`)
	if err == nil || !strings.Contains(err.Error(), "shared AuthorizationService is not configured") {
		t.Fatalf("expected missing policy engine error, got %v", err)
	}
}

func TestEndUserDialogueRequiresServerBoundConversation(t *testing.T) {
	runtime := &GovernanceRuntime{Store: &governance.GraphStore{}}
	_, err := runtime.Execute(context.Background(), Role("trainer"), `{"operation":"end_user_dialogue","reason":"test"}`)
	if err == nil || !strings.Contains(err.Error(), "server-bound user conversation") {
		t.Fatalf("expected server-bound conversation error, got %v", err)
	}
}

func TestGovernanceToolExposesRestrictionLifecycleOperations(t *testing.T) {
	tool := (&GovernanceRuntime{}).Tool()
	var schema map[string]any
	if err := json.Unmarshal(tool.Function.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	properties := schema["properties"].(map[string]any)
	operations := map[string]bool{}
	for _, value := range properties["operation"].(map[string]any)["enum"].([]any) {
		operations[value.(string)] = true
	}
	for _, operation := range []string{"apply_restriction", "revoke_restriction"} {
		if !operations[operation] {
			t.Errorf("Governance tool does not expose %q", operation)
		}
	}
	if !strings.Contains(tool.Function.Description, `target_subject_id="sissy"`) ||
		!strings.Contains(tool.Function.Description, "valid_until") ||
		!strings.Contains(tool.Function.Description, "selector_type") {
		t.Fatalf("restriction payload contract is not documented: %s", tool.Function.Description)
	}
}
