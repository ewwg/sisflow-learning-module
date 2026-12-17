
package notifications

import "testing"

func TestAssignmentCreatedEventContract(t *testing.T) {
	e := AssignmentCreatedEvent("evt-1", "local-user", "a-1", "Course title", "course-1", "host-1", "host")
	if e.Type != EventLearningAssignmentCreated || e.ID != "evt-1" || e.UserKey != "local-user" {
		t.Fatalf("unexpected event envelope: %#v", e)
	}
	if e.Payload["assignment_id"] != "a-1" || e.Payload["initiator_type"] != "host" {
		t.Fatalf("unexpected payload: %#v", e.Payload)
	}
}

func TestDialogueRequestedEventIsDistinct(t *testing.T) {
	e := DialogueRequestedEvent("evt-2", "local-user", "d-1", "trainer-1", "trainer", "Need clarification")
	if e.Type != EventDialogueRequested || e.Type == EventLearningAssignmentCreated {
		t.Fatalf("wrong event type: %q", e.Type)
	}
	if e.Payload["request_id"] != "d-1" || e.Payload["reason"] != "Need clarification" {
		t.Fatalf("unexpected payload: %#v", e.Payload)
	}
}

func TestGovernanceUserAssignmentCreatedEventContract(t *testing.T) {
	e := GovernanceUserAssignmentCreatedEvent(
		"governance-assignment-created:a-1",
		"a-1",
		"Беседа с Тренером",
		"Обсудить тему",
		"user_dialogue",
	)

	if e.ID != "governance-assignment-created:a-1" ||
		e.Type != EventGovernanceUserAssignmentCreated ||
		e.UserKey != "sissy" {
		t.Fatalf("unexpected event envelope: %#v", e)
	}

	if e.Payload["assignment_id"] != "a-1" ||
		e.Payload["assignee_type"] != "user" ||
		e.Payload["resource_type"] != "governance_assignment" ||
		e.Payload["resource_id"] != "a-1" ||
		e.Payload["execution_mode"] != "user_dialogue" ||
		e.Payload["url"] != "/assignments?assignment_id=a-1" {
		t.Fatalf("unexpected event payload: %#v", e.Payload)
	}
}
