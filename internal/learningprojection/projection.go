// Package learningprojection connects immutable learning History to the pure
// Mastery domain and persists a complete ConceptState snapshot.
package learningprojection

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
)

const DefaultStabilityWindowSize = 3

type repository interface {
	ProjectConceptState(
		ctx context.Context,
		sessionID string,
		conceptID string,
		project func([]learningstore.HistoryRecord) (json.RawMessage, time.Time, error),
	) error
}

// RebuildConceptStateFromHistory performs a full deterministic replay and
// stores the resulting snapshot atomically with its History read. The store's
// transaction uses the same per-user advisory lock as AppendHistory.
func RebuildConceptStateFromHistory(
	ctx context.Context,
	repo repository,
	sessionID string,
	concept mastery.Concept,
	now time.Time,
	stabilityWindowSize int,
) (mastery.ConceptState, error) {
	if repo == nil {
		return mastery.ConceptState{}, fmt.Errorf("learningprojection: repository is required")
	}
	if concept.ID == "" {
		return mastery.ConceptState{}, fmt.Errorf("learningprojection: Concept ID is required")
	}
	if now.IsZero() {
		return mastery.ConceptState{}, fmt.Errorf("learningprojection: now is required")
	}
	var projected mastery.ConceptState
	err := repo.ProjectConceptState(ctx, sessionID, concept.ID,
		func(stored []learningstore.HistoryRecord) (json.RawMessage, time.Time, error) {
			records := make([]mastery.HistoryRecord, len(stored))
			for i, record := range stored {
				records[i] = mastery.HistoryRecord{
					Sequence: record.Sequence, EventID: record.EventID, EventType: record.EventType,
					OccurredAt: record.OccurredAt.UTC().Format(time.RFC3339Nano),
					ConceptID:  record.ConceptID, EvidenceID: record.EvidenceID, Payload: record.Payload,
				}
			}
			state, err := mastery.RebuildConceptStateFromHistory(
				concept, records, now.UTC().Format(time.RFC3339Nano), stabilityWindowSize,
			)
			if err != nil {
				return nil, time.Time{}, err
			}
			encoded, err := json.Marshal(state)
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("encode ConceptState: %w", err)
			}
			updatedAt, err := time.Parse(time.RFC3339Nano, state.UpdatedAt)
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("parse projected ConceptState updated_at: %w", err)
			}
			projected = state
			return encoded, updatedAt, nil
		})
	if err != nil {
		return mastery.ConceptState{}, err
	}
	return projected, nil
}
