package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/learningprojection"
	"github.com/sisflow/learning-module/internal/learningstore"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

type evidenceHistoryAppender interface {
	AppendHistory(ctx context.Context, sessionID string, event learningstore.HistoryEvent) (learningstore.HistoryRecord, error)
}

type evidencePerformanceSnapshot struct {
	AttemptsOnScreen int `json:"attemptsOnScreen"`
	ConsecutiveWrong int `json:"consecutiveWrong"`
	HintsUsed        int `json:"hintsUsed"`
	SkipsUsed        int `json:"skipsUsed"`
}

type candidateObservation struct {
	ID            string    `json:"id"`
	ConceptID     string    `json:"concept_id"`
	EvidenceID    string    `json:"evidence_id"`
	VariantID     string    `json:"variant_id"`
	AttemptID     string    `json:"attempt_id"`
	TargetLevel   int       `json:"target_level"`
	ObservedLevel int       `json:"observed_level"`
	Success       bool      `json:"success"`
	CreatedAt     time.Time `json:"created_at"`
}

// persistEvidenceObservationCandidates projects authoritative backend evaluation
// candidates from the replayable runtime journal into the separate learning
// History store. AppendHistory is idempotent by event_id, so replay and retries
// cannot create duplicate observations.
func persistEvidenceObservationCandidates(
	ctx context.Context,
	repo evidenceHistoryAppender,
	sessionID string,
	events []learningruntime.Event,
) error {
	if repo == nil {
		return errors.New("evidence history repository is required")
	}
	if strings.TrimSpace(sessionID) == "" || sessionID == "anonymous" {
		return errors.New("valid activity session id is required")
	}

	for index, event := range events {
		if event.Type != "evidence_observation_candidate" {
			continue
		}
		if valid, _ := event.Payload["valid"].(bool); !valid {
			continue
		}
		// Client/hybrid authority is not implemented in this runtime slice.
		// Do not promote those candidates to authoritative EvidenceObservation.
		mode, _ := event.Payload["evaluation_mode"].(string)
		if mode != "backend" {
			continue
		}
		reviewGrade := 0
		switch value := event.Payload["review_grade"].(type) {
		case int:
			reviewGrade = value
		case int64:
			reviewGrade = int(value)
		case float64:
			reviewGrade = int(value)
		}
		observationRaw, err := json.Marshal(event.Payload["observation"])
		if err != nil {
			return fmt.Errorf("encode candidate observation at event %d: %w", index, err)
		}
		var observation candidateObservation
		if err := json.Unmarshal(observationRaw, &observation); err != nil {
			return fmt.Errorf("decode candidate observation at event %d: %w", index, err)
		}
		if strings.TrimSpace(observation.ID) == "" || strings.TrimSpace(observation.ConceptID) == "" ||
			strings.TrimSpace(observation.EvidenceID) == "" || strings.TrimSpace(observation.VariantID) == "" ||
			strings.TrimSpace(observation.AttemptID) == "" {
			return fmt.Errorf("candidate observation at event %d is missing a required identity", index)
		}
		if observation.TargetLevel < 1 || observation.TargetLevel > 5 ||
			observation.ObservedLevel < 0 || observation.ObservedLevel > 5 {
			return fmt.Errorf("candidate observation at event %d has an invalid level", index)
		}
		if (observation.Success && observation.ObservedLevel != observation.TargetLevel) ||
			(!observation.Success && observation.ObservedLevel != 0) {
			return fmt.Errorf("candidate observation at event %d has inconsistent success and observed_level", index)
		}
		if observation.CreatedAt.IsZero() {
			return fmt.Errorf("candidate observation at event %d has no created_at", index)
		}
		// PostgreSQL timestamptz stores microsecond precision. Normalize once
		// before encoding both the JSON observation and History occurred_at so
		// the immutable payload and indexed timestamp remain exactly consistent.
		observation.CreatedAt = observation.CreatedAt.UTC().Truncate(time.Microsecond)
		// Older journal entries predate review_grade. Preserve replay compatibility
		// with a conservative binary mapping; current Runtime events include the
		// partial-credit-aware grade explicitly.
		if reviewGrade == 0 {
			if observation.Success {
				reviewGrade = 3
			} else {
				reviewGrade = 1
			}
		}
		if reviewGrade < 1 || reviewGrade > 4 {
			return fmt.Errorf("candidate observation at event %d has an invalid SRS review grade", index)
		}

		payload, err := json.Marshal(map[string]any{"observation": observation})
		if err != nil {
			return fmt.Errorf("encode History event at event %d: %w", index, err)
		}
		eventID := observation.ID
		observationRecord, err := repo.AppendHistory(ctx, sessionID, learningstore.HistoryEvent{
			EventID: eventID, EventType: "evidence_observation_recorded",
			OccurredAt: observation.CreatedAt.UTC(), ConceptID: observation.ConceptID,
			EvidenceID: observation.EvidenceID, Payload: payload,
		})
		if err != nil {
			return fmt.Errorf("append EvidenceObservation %q: %w", eventID, err)
		}
		var persistedPayload struct {
			Observation candidateObservation `json:"observation"`
		}
		payloadMatches := json.Unmarshal(observationRecord.Payload, &persistedPayload) == nil &&
			equivalentCandidateObservation(persistedPayload.Observation, observation)
		if observationRecord.EventID != eventID || observationRecord.EventType != "evidence_observation_recorded" ||
			observationRecord.ConceptID != observation.ConceptID || observationRecord.EvidenceID != observation.EvidenceID ||
			!observationRecord.OccurredAt.Equal(observation.CreatedAt) || !payloadMatches {
			var differences []string
			if observationRecord.EventType != "evidence_observation_recorded" {
				differences = append(differences, "event_type")
			}
			if observationRecord.ConceptID != observation.ConceptID {
				differences = append(differences, "concept_id")
			}
			if observationRecord.EvidenceID != observation.EvidenceID {
				differences = append(differences, "evidence_id")
			}
			if !observationRecord.OccurredAt.Equal(observation.CreatedAt) {
				differences = append(differences, "occurred_at")
			}
			if !payloadMatches {
				if persistedPayload.Observation.AttemptID != observation.AttemptID {
					differences = append(differences, "attempt_id")
				}
				if persistedPayload.Observation.ObservedLevel != observation.ObservedLevel {
					differences = append(differences, "observed_level")
				}
				if persistedPayload.Observation.Success != observation.Success {
					differences = append(differences, "success")
				}
				if persistedPayload.Observation.TargetLevel != observation.TargetLevel {
					differences = append(differences, "target_level")
				}
				if persistedPayload.Observation.VariantID != observation.VariantID {
					differences = append(differences, "variant_id")
				}
				if persistedPayload.Observation.CreatedAt != observation.CreatedAt {
					differences = append(differences, "created_at")
				}
			}
			return fmt.Errorf("History event_id %q already exists with a different EvidenceObservation (fields: %s)", eventID, strings.Join(differences, ", "))
		}
		gradePayload, err := json.Marshal(map[string]any{"grade": reviewGrade})
		if err != nil {
			return fmt.Errorf("encode SRS review event for observation %q: %w", eventID, err)
		}
		srsEventID := "srs-review:" + observation.AttemptID
		srsRecord, err := repo.AppendHistory(ctx, sessionID, learningstore.HistoryEvent{
			EventID: srsEventID, EventType: "srs_review_recorded", OccurredAt: observation.CreatedAt.UTC(),
			ConceptID: observation.ConceptID, EvidenceID: observation.EvidenceID, Payload: gradePayload,
		})
		if err != nil {
			return fmt.Errorf("append SRS review for observation %q: %w", eventID, err)
		}
		var persistedReview struct {
			Grade int `json:"grade"`
		}
		if srsRecord.EventID != srsEventID || srsRecord.EventType != "srs_review_recorded" ||
			srsRecord.ConceptID != observation.ConceptID || srsRecord.EvidenceID != observation.EvidenceID ||
			!srsRecord.OccurredAt.Equal(observation.CreatedAt) || json.Unmarshal(srsRecord.Payload, &persistedReview) != nil || persistedReview.Grade != reviewGrade {
			return fmt.Errorf("History event_id %q already exists with a different SRS review", srsEventID)
		}
		// Persist only deterministic, server-observed performance dimensions.
		// TimeOnScreenMS is measured with time.Since during runtime replay and
		// therefore changes when the same journal action is replayed. It is not
		// currently consumed by rotation, so it must not participate in the
		// immutable History event payload.
		if rawPerformance, exists := event.Payload["performance"]; exists && rawPerformance != nil {
			var performance evidencePerformanceSnapshot
			performanceRaw, marshalErr := json.Marshal(rawPerformance)
			if marshalErr != nil {
				return fmt.Errorf("encode performance snapshot for observation %q: %w", eventID, marshalErr)
			}
			if unmarshalErr := json.Unmarshal(performanceRaw, &performance); unmarshalErr != nil {
				return fmt.Errorf("decode performance snapshot for observation %q: %w", eventID, unmarshalErr)
			}
			performancePayload, marshalErr := json.Marshal(map[string]any{
				"attempt_id": observation.AttemptID, "variant_id": observation.VariantID, "performance": performance,
			})
			if marshalErr != nil {
				return fmt.Errorf("encode performance event for observation %q: %w", eventID, marshalErr)
			}
			performanceEventID := "evidence-performance:" + observation.AttemptID
			performanceRecord, appendErr := repo.AppendHistory(ctx, sessionID, learningstore.HistoryEvent{
				EventID: performanceEventID, EventType: "evidence_performance_recorded",
				OccurredAt: observation.CreatedAt.UTC(), ConceptID: observation.ConceptID,
				EvidenceID: observation.EvidenceID, Payload: performancePayload,
			})
			if appendErr != nil {
				return fmt.Errorf("append Evidence performance %q: %w", eventID, appendErr)
			}
			var persistedPerformance struct {
				AttemptID   string                      `json:"attempt_id"`
				VariantID   string                      `json:"variant_id"`
				Performance evidencePerformanceSnapshot `json:"performance"`
			}
			performanceDecoded := json.Unmarshal(performanceRecord.Payload, &persistedPerformance) == nil
			performanceMatches := performanceDecoded &&
				persistedPerformance.AttemptID == observation.AttemptID &&
				persistedPerformance.VariantID == observation.VariantID &&
				persistedPerformance.Performance.AttemptsOnScreen == performance.AttemptsOnScreen &&
				persistedPerformance.Performance.ConsecutiveWrong == performance.ConsecutiveWrong &&
				persistedPerformance.Performance.HintsUsed == performance.HintsUsed &&
			persistedPerformance.Performance.SkipsUsed == performance.SkipsUsed
			
			if performanceRecord.EventID != performanceEventID || performanceRecord.EventType != "evidence_performance_recorded" ||
				performanceRecord.ConceptID != observation.ConceptID || performanceRecord.EvidenceID != observation.EvidenceID ||
				!performanceRecord.OccurredAt.Equal(observation.CreatedAt) || !performanceMatches {
				return fmt.Errorf("History event_id %q already exists with different Evidence performance (expected=%+v persisted=%+v)",
					performanceEventID, performance, persistedPerformance.Performance)
			}
		}
	}
	return nil
}

func equivalentCandidateObservation(a, b candidateObservation) bool {
	return a.ID == b.ID && a.ConceptID == b.ConceptID && a.EvidenceID == b.EvidenceID &&
		a.VariantID == b.VariantID && a.AttemptID == b.AttemptID &&
		a.TargetLevel == b.TargetLevel && a.ObservedLevel == b.ObservedLevel &&
		a.Success == b.Success && a.CreatedAt.Equal(b.CreatedAt)
}

func (a *learningApp) syncLearningEvidenceObservations(ctx context.Context, sessionID string, rt *learningruntime.LearningRuntime) error {
	if a == nil || a.db == nil || rt == nil {
		return nil
	}
	repo, err := learningstore.NewPostgres(a.db)
	if err != nil {
		return err
	}
	if rt.Metrics != nil {
		if err := persistEvidenceObservationCandidates(ctx, repo, sessionID, rt.Metrics.Events()); err != nil {
			return err
		}
	}
	for _, concept := range a.concepts {
		now := time.Now().UTC()
		if _, err := learningprojection.RebuildConceptStateFromHistory(
			ctx, repo, sessionID, concept, now, a.stabilityWindowSize,
		); err != nil {
			return fmt.Errorf("rebuild ConceptState %q from History: %w", concept.ID, err)
		}
		for _, evidence := range concept.Definition.Evidence {
			if _, err := learningprojection.RebuildEvidenceReviewStateFromHistory(
				ctx, repo, sessionID, concept.ID, evidence.ID, now,
			); err != nil {
				return fmt.Errorf("rebuild EvidenceReviewState %q/%q from History: %w", concept.ID, evidence.ID, err)
			}
		}
	}
	return nil
}
