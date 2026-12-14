package mastery

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	HistoryEvidenceObservationRecorded = "evidence_observation_recorded"
	HistoryEvidenceReopened            = "evidence_reopened"
)

// HistoryRecord is the persistence-neutral subset of the append-only History
// contract required to rebuild a ConceptState. Payload contains the event body
// stored in learning_history_events.payload; observation events use
// {"observation": EvidenceObservation}.
type HistoryRecord struct {
	Sequence   int64           `json:"sequence"`
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	OccurredAt string          `json:"occurred_at"`
	ConceptID  string          `json:"concept_id,omitempty"`
	EvidenceID string          `json:"evidence_id,omitempty"`
	Payload    json.RawMessage `json:"payload"`
}

// RebuildConceptStateFromHistory reconstructs one ConceptState from immutable
// History records. History sequence, rather than occurred_at, defines event
// order. Unrelated event types are ignored. The function is deterministic and
// does not mutate its inputs.
func RebuildConceptStateFromHistory(
	concept Concept,
	records []HistoryRecord,
	now string,
	stabilityWindowSize int,
) (ConceptState, error) {
	if stabilityWindowSize < 1 {
		return ConceptState{}, errors.New("stabilityWindowSize must be a positive integer")
	}
	if _, err := parseDateTime(now, "now"); err != nil {
		return ConceptState{}, err
	}

	// Validate sequence monotonicity across the supplied page stream, while
	// retaining only events that participate in this Concept's projection.
	relevant := make([]HistoryRecord, 0, len(records))
	var previousSequence int64
	for i, record := range records {
		if record.Sequence <= 0 || (i > 0 && record.Sequence <= previousSequence) {
			return ConceptState{}, fmt.Errorf("History sequence must be strictly increasing at record %d", i)
		}
		previousSequence = record.Sequence
		if record.EventType != HistoryEvidenceObservationRecorded && record.EventType != HistoryEvidenceReopened {
			continue
		}
		relevant = append(relevant, record)
	}

	seenEvents := make(map[string]struct{}, len(relevant))
	seenObservations := make(map[string]struct{}, len(relevant))
	for i, record := range relevant {
		if strings.TrimSpace(record.EventID) == "" {
			return ConceptState{}, fmt.Errorf("History event at record %d has an empty event_id", i)
		}
		if _, exists := seenEvents[record.EventID]; exists {
			return ConceptState{}, fmt.Errorf("duplicate History event_id: %s", record.EventID)
		}
		seenEvents[record.EventID] = struct{}{}
		if _, err := parseDateTime(record.OccurredAt, "History occurred_at"); err != nil {
			return ConceptState{}, fmt.Errorf("History event %s: %w", record.EventID, err)
		}
		switch record.EventType {
		case HistoryEvidenceObservationRecorded:
			var payload struct {
				Observation EvidenceObservation `json:"observation"`
			}
			if err := json.Unmarshal(record.Payload, &payload); err != nil {
				return ConceptState{}, fmt.Errorf("decode observation event %s: %w", record.EventID, err)
			}
			observation := payload.Observation
			if observation.ID == "" {
				return ConceptState{}, fmt.Errorf("History event %s has no observation", record.EventID)
			}
			if observation.ConceptID != concept.ID || (record.ConceptID != "" && record.ConceptID != observation.ConceptID) {
				return ConceptState{}, fmt.Errorf("History observation %s belongs to another Concept", observation.ID)
			}
			if record.EvidenceID != "" && record.EvidenceID != observation.EvidenceID {
				return ConceptState{}, fmt.Errorf("History observation %s has mismatched evidence_id", observation.ID)
			}
			// PostgreSQL timestamptz has microsecond precision. Older journal
			// entries may contain nanoseconds in the JSON observation while the
			// indexed occurred_at column has already been rounded to microseconds.
			// Compare instants within the database quantization error (<1µs), not
			// their textual RFC3339 representation.
			observationAt, observationTimeErr := parseDateTime(observation.CreatedAt, "observation.created_at")
			occurredAt, occurredTimeErr := parseDateTime(record.OccurredAt, "History occurred_at")
			timestampsMatch := false
			if observationTimeErr == nil && occurredTimeErr == nil {
				delta := observationAt.Sub(occurredAt)
				if delta < 0 {
					delta = -delta
				}
				timestampsMatch = delta < time.Microsecond
			}
			if !timestampsMatch {
				return ConceptState{}, fmt.Errorf("History observation %s created_at must equal occurred_at within PostgreSQL microsecond precision (created_at=%q occurred_at=%q)", observation.ID, observation.CreatedAt, record.OccurredAt)
			}
			if _, exists := seenObservations[observation.ID]; exists {
				return ConceptState{}, fmt.Errorf("duplicate EvidenceObservation id: %s", observation.ID)
			}
			seenObservations[observation.ID] = struct{}{}
		case HistoryEvidenceReopened:
			if record.ConceptID != concept.ID {
				return ConceptState{}, fmt.Errorf("History reopen event %s belongs to another Concept", record.EventID)
			}
			if strings.TrimSpace(record.EvidenceID) == "" {
				return ConceptState{}, fmt.Errorf("History reopen event %s has no evidence_id", record.EventID)
			}
		}
	}

	initialAt := now
	if len(relevant) > 0 {
		initialAt = relevant[0].OccurredAt
	}
	state, err := CreateInitialConceptState(concept, initialAt)
	if err != nil {
		return ConceptState{}, err
	}
	for _, record := range relevant {
		switch record.EventType {
		case HistoryEvidenceObservationRecorded:
			var payload struct {
				Observation EvidenceObservation `json:"observation"`
			}
			if err := json.Unmarshal(record.Payload, &payload); err != nil {
				return ConceptState{}, fmt.Errorf("decode observation event %s: %w", record.EventID, err)
			}
			state, err = ApplyConceptEvidenceObservation(concept, state, payload.Observation, stabilityWindowSize)
		case HistoryEvidenceReopened:
			state, err = ReopenConceptEvidence(concept, state, record.EvidenceID, record.OccurredAt)
		}
		if err != nil {
			return ConceptState{}, fmt.Errorf("replay History event %s (sequence %d): %w", record.EventID, record.Sequence, err)
		}
	}
	return state, nil
}
