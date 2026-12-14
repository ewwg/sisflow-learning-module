package learningstore

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSameHistoryEventRequiresIdenticalContent(t *testing.T) {
	at := time.Date(2026, 11, 27, 12, 30, 0, 123456000, time.UTC)
	base := HistoryEvent{
		EventID: "event-1", EventType: "evidence_observation_recorded", OccurredAt: at,
		ConceptID: "concept-1", EvidenceID: "evidence-1",
		Payload: json.RawMessage(`{"observation":{"id":"obs-1","level":2}}`),
	}
	identicalJSONDifferentKeyOrder := base
	identicalJSONDifferentKeyOrder.Payload = json.RawMessage(`{"observation":{"level":2,"id":"obs-1"}}`)
	if !sameHistoryEvent(base, identicalJSONDifferentKeyOrder) {
		t.Fatal("semantically identical JSON payloads should be idempotent")
	}

	cases := map[string]func(*HistoryEvent){
		"event type": func(e *HistoryEvent) { e.EventType = "evidence_reopened" },
		"timestamp":  func(e *HistoryEvent) { e.OccurredAt = at.Add(time.Second) },
		"concept":    func(e *HistoryEvent) { e.ConceptID = "another-concept" },
		"evidence":   func(e *HistoryEvent) { e.EvidenceID = "another-evidence" },
		"payload":    func(e *HistoryEvent) { e.Payload = json.RawMessage(`{"observation":{"id":"forged"}}`) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			changed := base
			mutate(&changed)
			if sameHistoryEvent(base, changed) {
				t.Fatalf("changed %s was incorrectly treated as an idempotent retry", name)
			}
		})
	}
}
