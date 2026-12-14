package srs

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const HistorySRSReviewRecorded = "srs_review_recorded"

// HistoryRecord is the persistence-neutral subset needed to rebuild one
// Concept × Evidence review schedule from append-only History.
type HistoryRecord struct {
	Sequence   int64           `json:"sequence"`
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	OccurredAt string          `json:"occurred_at"`
	ConceptID  string          `json:"concept_id"`
	EvidenceID string          `json:"evidence_id"`
	Payload    json.RawMessage `json:"payload"`
}

// RebuildEvidenceReviewStateFromHistory deterministically replays SRS review
// events for one Evidence. Unrelated History event types are ignored.
func RebuildEvidenceReviewStateFromHistory(conceptID, evidenceID string, records []HistoryRecord, now string) (EvidenceReviewState, error) {
	if strings.TrimSpace(conceptID) == "" || strings.TrimSpace(evidenceID) == "" {
		return EvidenceReviewState{}, errors.New("concept_id and evidence_id are required")
	}
	nowTime, err := parseTime(now, "now")
	if err != nil {
		return EvidenceReviewState{}, err
	}
	var previousSequence int64
	seen := make(map[string]struct{})
	relevant := make([]HistoryRecord, 0, len(records))
	for i, record := range records {
		if record.Sequence <= 0 || (i > 0 && record.Sequence <= previousSequence) {
			return EvidenceReviewState{}, fmt.Errorf("History sequence must be strictly increasing at record %d", i)
		}
		previousSequence = record.Sequence
		if record.EventType != HistorySRSReviewRecorded {
			continue
		}
		if record.ConceptID != conceptID || record.EvidenceID != evidenceID {
			return EvidenceReviewState{}, fmt.Errorf("SRS History event %q belongs to another Concept or Evidence", record.EventID)
		}
		if strings.TrimSpace(record.EventID) == "" {
			return EvidenceReviewState{}, fmt.Errorf("SRS History event at record %d has an empty event_id", i)
		}
		if _, exists := seen[record.EventID]; exists {
			return EvidenceReviewState{}, fmt.Errorf("duplicate SRS History event_id: %s", record.EventID)
		}
		seen[record.EventID] = struct{}{}
		occurredAt, err := parseTime(record.OccurredAt, "History occurred_at")
		if err != nil {
			return EvidenceReviewState{}, fmt.Errorf("SRS History event %s: %w", record.EventID, err)
		}
		if occurredAt.After(nowTime) {
			return EvidenceReviewState{}, fmt.Errorf("SRS History event %s occurs after now", record.EventID)
		}
		relevant = append(relevant, record)
	}
	initialAt := now
	if len(relevant) > 0 {
		initialAt = relevant[0].OccurredAt
	}
	state, err := CreateInitialReviewState(conceptID, evidenceID, initialAt)
	if err != nil {
		return EvidenceReviewState{}, err
	}
	for _, record := range relevant {
		var payload struct {
			Grade ReviewGrade `json:"grade"`
		}
		if err := json.Unmarshal(record.Payload, &payload); err != nil {
			return EvidenceReviewState{}, fmt.Errorf("decode SRS History event %s: %w", record.EventID, err)
		}
		state, err = ReviewEvidence(state, payload.Grade, record.OccurredAt, nil)
		if err != nil {
			return EvidenceReviewState{}, fmt.Errorf("replay SRS History event %s: %w", record.EventID, err)
		}
	}
	return state, nil
}
