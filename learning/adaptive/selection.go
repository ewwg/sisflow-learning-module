// Package adaptive orchestrates one adaptive Evidence selection inside the
// Go backend. It loads authoritative state from the existing PostgreSQL
// learning store, delegates the decision to Rotation, and appends audit History.
package adaptive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/rotation"
	"github.com/sisflow/learning-module/learning/srs"
)

const historyPageSize = 500

// Repository is implemented by the existing PostgreSQL learningstore. It is
// an interface only to keep orchestration tests independent from PostgreSQL.
type Repository interface {
	GetConceptState(ctx context.Context, sessionID, conceptID string) (json.RawMessage, error)
	GetReviewState(ctx context.Context, sessionID, conceptID, evidenceID string) (json.RawMessage, error)
	ListHistory(ctx context.Context, sessionID string, afterSequence int64, limit int) ([]learningstore.HistoryRecord, error)
	AppendHistory(ctx context.Context, sessionID string, event learningstore.HistoryEvent) (learningstore.HistoryRecord, error)
}

type SelectNextEvidenceRequest struct {
	Repository          Repository
	SessionID           string
	Bundle              rotation.ContentBundle
	ConceptID           string
	ProgressionMode     mastery.ProgressionMode
	Now                 string
	EventID             string
	StabilityWindowSize int
}

type SelectNextEvidenceResult struct {
	Selection     rotation.RotationResult      `json:"selection"`
	HistoryRecord *learningstore.HistoryRecord `json:"history_record,omitempty"`
}

func SelectNextEvidenceForTraining(ctx context.Context, request SelectNextEvidenceRequest) (SelectNextEvidenceResult, error) {
	if request.Repository == nil {
		return SelectNextEvidenceResult{}, errors.New("repository is required")
	}
	if request.SessionID == "" {
		return SelectNextEvidenceResult{}, errors.New("session_id is required")
	}
	if request.ConceptID == "" {
		return SelectNextEvidenceResult{}, errors.New("concept_id is required")
	}
	if request.EventID == "" {
		return SelectNextEvidenceResult{}, errors.New("event_id is required")
	}
	var concept *mastery.Concept
	for i := range request.Bundle.Concepts {
		if request.Bundle.Concepts[i].ID == request.ConceptID {
			concept = &request.Bundle.Concepts[i]
			break
		}
	}
	if concept == nil {
		return SelectNextEvidenceResult{}, fmt.Errorf("unknown Concept in ContentBundle: %s", request.ConceptID)
	}

	storedJSON, err := request.Repository.GetConceptState(ctx, request.SessionID, request.ConceptID)
	if err != nil {
		return SelectNextEvidenceResult{}, fmt.Errorf("load ConceptState: %w", err)
	}
	var conceptState mastery.ConceptState
	if err := json.Unmarshal(storedJSON, &conceptState); err != nil {
		return SelectNextEvidenceResult{}, fmt.Errorf("decode persisted ConceptState: %w", err)
	}
	if conceptState.ConceptID != request.ConceptID {
		return SelectNextEvidenceResult{}, errors.New("persisted ConceptState belongs to another Concept")
	}

	reviewStates := make([]srs.EvidenceReviewState, 0, len(concept.Definition.Evidence))
	for _, definition := range concept.Definition.Evidence {
		stored, getErr := request.Repository.GetReviewState(ctx, request.SessionID, request.ConceptID, definition.ID)
		if errors.Is(getErr, learningstore.ErrNotFound) {
			continue
		}
		if getErr != nil {
			return SelectNextEvidenceResult{}, fmt.Errorf("load SRS state for Evidence %s: %w", definition.ID, getErr)
		}
		var review srs.EvidenceReviewState
		if err := json.Unmarshal(stored, &review); err != nil {
			return SelectNextEvidenceResult{}, fmt.Errorf("decode SRS state for Evidence %s: %w", definition.ID, err)
		}
		if review.ConceptID != request.ConceptID || review.EvidenceID != definition.ID {
			return SelectNextEvidenceResult{}, fmt.Errorf("persisted SRS state does not match %s/%s", request.ConceptID, definition.ID)
		}
		reviewStates = append(reviewStates, review)
	}

	history := make([]rotation.EvidenceSelectionRecord, 0)
	performance := make([]rotation.EvidencePerformanceRecord, 0)
	var existingEvent *learningstore.HistoryRecord
	var after int64
	for {
		page, listErr := request.Repository.ListHistory(ctx, request.SessionID, after, historyPageSize)
		if listErr != nil {
			return SelectNextEvidenceResult{}, fmt.Errorf("load selection History: %w", listErr)
		}
		for _, record := range page {
			if record.Sequence > after {
				after = record.Sequence
			}
			if record.EventID == request.EventID {
				copy := record
				existingEvent = &copy
				continue
			}
			if record.EventType == "evidence_selected" && record.ConceptID == request.ConceptID {
				history = append(history, rotation.EvidenceSelectionRecord{EvidenceID: record.EvidenceID, SelectedAt: record.OccurredAt.UTC().Format("2006-01-02T15:04:05.000Z")})
			}
			if record.EventType == "evidence_performance_recorded" && record.ConceptID == request.ConceptID {
				var payload struct {
					Performance struct {
						AttemptsOnScreen int `json:"attemptsOnScreen"`
						ConsecutiveWrong int `json:"consecutiveWrong"`
						HintsUsed        int `json:"hintsUsed"`
						SkipsUsed        int `json:"skipsUsed"`
					} `json:"performance"`
				}
				if decodeErr := json.Unmarshal(record.Payload, &payload); decodeErr != nil {
					return SelectNextEvidenceResult{}, fmt.Errorf("decode Evidence performance %s: %w", record.EvidenceID, decodeErr)
				}
				performance = append(performance, rotation.EvidencePerformanceRecord{EvidenceID: record.EvidenceID, OccurredAt: record.OccurredAt.UTC().Format(time.RFC3339Nano), AttemptsOnScreen: payload.Performance.AttemptsOnScreen, ConsecutiveWrong: payload.Performance.ConsecutiveWrong, HintsUsed: payload.Performance.HintsUsed, SkipsUsed: payload.Performance.SkipsUsed})
			}
		}
		if len(page) < historyPageSize {
			break
		}
	}

	selection, err := rotation.SelectEvidenceForTraining(rotation.RotationRequest{
		Bundle: request.Bundle, ConceptState: conceptState, ReviewStates: reviewStates,
		ProgressionMode: request.ProgressionMode, Now: request.Now, History: history, Performance: performance,
		StabilityWindowSize: request.StabilityWindowSize,
	})
	if err != nil {
		return SelectNextEvidenceResult{}, err
	}
	if selection.Status != "selected" {
		if existingEvent != nil {
			return SelectNextEvidenceResult{}, errors.New("History event_id already exists but the original selection can no longer be reproduced")
		}
		return SelectNextEvidenceResult{Selection: selection}, nil
	}
	candidate := selection.Candidate
	if existingEvent != nil {
		if err := validateSelectionRecord(*existingEvent, request, candidate); err != nil {
			return SelectNextEvidenceResult{}, err
		}
		return SelectNextEvidenceResult{Selection: selection, HistoryRecord: existingEvent}, nil
	}

	occurredAt, err := time.Parse(time.RFC3339Nano, request.Now)
	if err != nil {
		return SelectNextEvidenceResult{}, fmt.Errorf("now must be a valid RFC3339 date-time: %w", err)
	}
	payload, err := json.Marshal(map[string]any{
		"requested_mode": request.ProgressionMode,
		"target_level":   candidate.TargetLevel,
		"bootstrap":      candidate.Bootstrap,
	})
	if err != nil {
		return SelectNextEvidenceResult{}, fmt.Errorf("encode selection History payload: %w", err)
	}
	record, err := request.Repository.AppendHistory(ctx, request.SessionID, learningstore.HistoryEvent{
		EventID: request.EventID, EventType: "evidence_selected", OccurredAt: occurredAt,
		ConceptID: request.ConceptID, EvidenceID: candidate.EvidenceID, Payload: payload,
	})
	if err != nil {
		return SelectNextEvidenceResult{}, fmt.Errorf("append selection History: %w", err)
	}
	if err := validateSelectionRecord(record, request, candidate); err != nil {
		return SelectNextEvidenceResult{}, err
	}
	return SelectNextEvidenceResult{Selection: selection, HistoryRecord: &record}, nil
}

func validateSelectionRecord(record learningstore.HistoryRecord, request SelectNextEvidenceRequest, candidate *rotation.RotationCandidate) error {
	if record.EventID != request.EventID || record.EventType != "evidence_selected" || record.ConceptID != request.ConceptID || record.EvidenceID != candidate.EvidenceID {
		return errors.New("History event_id already exists with a different selection")
	}
	var persistedPayload struct {
		RequestedMode mastery.ProgressionMode `json:"requested_mode"`
		TargetLevel   int                     `json:"target_level"`
		Bootstrap     bool                    `json:"bootstrap"`
	}
	if err := json.Unmarshal(record.Payload, &persistedPayload); err != nil || persistedPayload.RequestedMode != request.ProgressionMode || persistedPayload.TargetLevel != candidate.TargetLevel || persistedPayload.Bootstrap != candidate.Bootstrap {
		return errors.New("History event_id already exists with a different selection payload")
	}
	return nil
}
