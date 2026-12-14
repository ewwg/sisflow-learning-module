package main

// matchesAssignedExerciseCompletion validates the Runtime event against the
// immutable exercise target. A pinned Unit, when available, must also match.
func matchesAssignedExerciseCompletion(assignmentItemID, pinnedUnitID, eventType, eventUnitID string, payload map[string]any) bool {
	if eventType != "screen_completed" || eventUnitID == "" {
		return false
	}
	if pinnedUnitID != "" && eventUnitID != pinnedUnitID {
		return false
	}
	exerciseID, ok := payload["exerciseId"].(string)
	if !ok || exerciseID != assignmentItemID {
		return false
	}
	correct, ok := payload["lastAnswerCorrect"].(bool)
	if !ok || !correct {
		return false
	}
	if skipped, _ := payload["skipped"].(bool); skipped {
		return false
	}
	return true
}
