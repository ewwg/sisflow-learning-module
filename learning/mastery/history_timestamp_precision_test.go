package mastery

import (
	"encoding/json"
	"testing"
)

func TestRebuildConceptStateFromHistoryComparesTimestampsAtPostgresPrecision(t *testing.T) {
	concept := testConcept()
	observation := obs("precision", "evidence-a", "variant-a", "2026-11-19T10:00:00.123456789Z", 1, true)
	payload, err := json.Marshal(map[string]any{"observation": observation})
	if err != nil {
		t.Fatal(err)
	}
	base := HistoryRecord{
		Sequence: 1, EventID: "observation-event", EventType: HistoryEvidenceObservationRecorded,
		OccurredAt: "2026-11-19T12:00:00.123456+02:00", ConceptID: concept.ID,
		EvidenceID: observation.EvidenceID, Payload: payload,
	}
	if _, err := RebuildConceptStateFromHistory(concept, []HistoryRecord{base}, "2026-11-19T11:00:00Z", 2); err != nil {
		t.Fatalf("sub-microsecond precision and timezone representation should replay: %v", err)
	}
	base.OccurredAt = "2026-11-19T12:00:00.123458+02:00"
	if _, err := RebuildConceptStateFromHistory(concept, []HistoryRecord{base}, "2026-11-19T11:00:00Z", 2); err == nil {
		t.Fatal("expected a timestamp mismatch larger than PostgreSQL precision to be rejected")
	}
}
