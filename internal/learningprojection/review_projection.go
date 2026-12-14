package learningprojection

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/srs"
)

type reviewRepository interface {
	ProjectEvidenceReviewState(ctx context.Context, sessionID, conceptID, evidenceID string, project func([]learningstore.HistoryRecord) (json.RawMessage, time.Time, error)) error
}

// RebuildEvidenceReviewStateFromHistory projects the FSRS schedule from the
// same append-only History used by the mastery projection.
func RebuildEvidenceReviewStateFromHistory(ctx context.Context, repo reviewRepository, sessionID, conceptID, evidenceID string, now time.Time) (srs.EvidenceReviewState, error) {
	if repo == nil {
		return srs.EvidenceReviewState{}, fmt.Errorf("review projection: repository is required")
	}
	if now.IsZero() {
		return srs.EvidenceReviewState{}, fmt.Errorf("review projection: now is required")
	}
	var projected srs.EvidenceReviewState
	err := repo.ProjectEvidenceReviewState(ctx, sessionID, conceptID, evidenceID,
		func(stored []learningstore.HistoryRecord) (json.RawMessage, time.Time, error) {
			records := make([]srs.HistoryRecord, len(stored))
			for i, record := range stored {
				records[i] = srs.HistoryRecord{Sequence: record.Sequence, EventID: record.EventID, EventType: record.EventType,
					OccurredAt: record.OccurredAt.UTC().Format(time.RFC3339Nano), ConceptID: record.ConceptID,
					EvidenceID: record.EvidenceID, Payload: record.Payload}
			}
			state, err := srs.RebuildEvidenceReviewStateFromHistory(conceptID, evidenceID, records, now.UTC().Format(time.RFC3339Nano))
			if err != nil {
				return nil, time.Time{}, err
			}
			encoded, err := json.Marshal(state)
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("encode EvidenceReviewState: %w", err)
			}
			updatedAt, err := time.Parse(time.RFC3339Nano, state.UpdatedAt)
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("parse EvidenceReviewState updated_at: %w", err)
			}
			projected = state
			return encoded, updatedAt, nil
		})
	if err != nil {
		return srs.EvidenceReviewState{}, err
	}
	return projected, nil
}
