package main

import "testing"

func TestMatchesAssignedExerciseCompletion(t *testing.T) {
	valid := map[string]any{
		"exerciseId":        "ex-a-line",
		"lastAnswerCorrect": true,
		"skipped":           false,
	}
	tests := []struct {
		name         string
		itemID       string
		pinnedUnitID string
		eventType    string
		unitID       string
		payload      map[string]any
		want         bool
	}{
		{name: "legacy session resolves target from exact exercise event", itemID: "ex-a-line", eventType: "screen_completed", unitID: "u-q-a-line", payload: valid, want: true},
		{name: "pinned unit matches", itemID: "ex-a-line", pinnedUnitID: "u-q-a-line", eventType: "screen_completed", unitID: "u-q-a-line", payload: valid, want: true},
		{name: "different pinned unit rejected", itemID: "ex-a-line", pinnedUnitID: "u-other", eventType: "screen_completed", unitID: "u-q-a-line", payload: valid, want: false},
		{name: "different exercise rejected", itemID: "ex-other", eventType: "screen_completed", unitID: "u-q-a-line", payload: valid, want: false},
		{name: "wrong answer rejected", itemID: "ex-a-line", eventType: "screen_completed", unitID: "u-q-a-line", payload: map[string]any{"exerciseId": "ex-a-line", "lastAnswerCorrect": false}, want: false},
		{name: "skipped rejected", itemID: "ex-a-line", eventType: "screen_completed", unitID: "u-q-a-line", payload: map[string]any{"exerciseId": "ex-a-line", "lastAnswerCorrect": true, "skipped": true}, want: false},
		{name: "course completion is not item completion", itemID: "ex-a-line", eventType: "course_completed", unitID: "u-q-a-line", payload: valid, want: false},
		{name: "missing exercise identity rejected", itemID: "ex-a-line", eventType: "screen_completed", unitID: "u-q-a-line", payload: map[string]any{"lastAnswerCorrect": true}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchesAssignedExerciseCompletion(tt.itemID, tt.pinnedUnitID, tt.eventType, tt.unitID, tt.payload)
			if got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
