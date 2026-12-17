
package notifications

import "strings"

// Canonical event names exchanged between Evgenia Core and SisFlow.
// These names describe business facts/requests, not authorization decisions.
const (
	EventLearningAssignmentCreated       = "learning_assignment_created"
	EventDialogueRequested               = "dialogue_requested"
	EventGovernanceUserAssignmentCreated = "governance_user_assignment_created"
)

// AssignmentCreatedEvent builds the stable notification-policy envelope after
// the source assignment has been committed by its owning service.
func AssignmentCreatedEvent(eventID, userKey, assignmentID, title, courseID string, initiatorID, initiatorType string) PolicyEvent {
	return PolicyEvent{ID: strings.TrimSpace(eventID), Type: EventLearningAssignmentCreated,
		UserKey: strings.TrimSpace(userKey), Payload: map[string]any{
			"assignment_id":  strings.TrimSpace(assignmentID),
			"title":          strings.TrimSpace(title),
			"course_id":      strings.TrimSpace(courseID),
			"initiator_id":   strings.TrimSpace(initiatorID),
			"initiator_type": strings.TrimSpace(initiatorType),
		}}
}

// DialogueRequestedEvent is deliberately separate from assignment creation.
// The event announces a request; it does not create or start a conversation.
func DialogueRequestedEvent(eventID, userKey, requestID, initiatorID, initiatorType, reason string) PolicyEvent {
	return PolicyEvent{ID: strings.TrimSpace(eventID), Type: EventDialogueRequested,
		UserKey: strings.TrimSpace(userKey), Payload: map[string]any{
			"request_id":     strings.TrimSpace(requestID),
			"initiator_id":   strings.TrimSpace(initiatorID),
			"initiator_type": strings.TrimSpace(initiatorType),
			"reason":         strings.TrimSpace(reason),
		}}
}

// GovernanceUserAssignmentCreatedEvent is emitted in the same transaction as a
// Governance assignment addressed to the single learner participant. The
// assignment ID is the stable idempotency key and the notification deep-link
// resource; delivery policy decides whether and how to notify the participant.
func GovernanceUserAssignmentCreatedEvent(eventID, assignmentID, title, instructions, executionMode string) PolicyEvent {
	assignmentID = strings.TrimSpace(assignmentID)

	return PolicyEvent{
		ID:      strings.TrimSpace(eventID),
		Type:    EventGovernanceUserAssignmentCreated,
		UserKey: "sissy",
		Payload: map[string]any{
			"assignment_id":  assignmentID,
			"title":          strings.TrimSpace(title),
			"instructions":   strings.TrimSpace(instructions),
			"execution_mode": strings.TrimSpace(executionMode),
			"assignee_type":  "user",
			"resource_type":  "governance_assignment",
			"resource_id":    assignmentID,
			"url":            "/assignments?assignment_id=" + assignmentID,
		},
	}
}
