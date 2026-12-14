package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const (
	maxContextHistoryEvents = 40
	maxContextStateRecords  = 30
	maxContextExerciseData  = 40
)

type contextLearningHistory struct {
	TotalEvents int                  `json:"total_events"`
	ByType      []eventCount         `json:"events_by_type,omitempty"`
	Recent      []contextHistoryItem `json:"recent_events,omitempty"`
}

type contextHistoryItem struct {
	Sequence   int64           `json:"sequence"`
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	OccurredAt time.Time       `json:"occurred_at"`
	ConceptID  string          `json:"concept_id,omitempty"`
	EvidenceID string          `json:"evidence_id,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
}

type contextLearningState struct {
	ConceptID string          `json:"concept_id"`
	State     json.RawMessage `json:"state"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type contextMechanicState struct {
	ConceptID  string          `json:"concept_id"`
	MechanicID string          `json:"mechanic_id"`
	State      json.RawMessage `json:"state"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type contextReviewState struct {
	ConceptID  string          `json:"concept_id"`
	EvidenceID string          `json:"evidence_id"`
	State      json.RawMessage `json:"state"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type ExerciseEvidenceRecord struct {
	SessionID string          `json:"session_id"`
	EventType string          `json:"event_type"`
	CreatedAt time.Time       `json:"created_at"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type ExerciseEvidenceQuery struct {
	SessionID  string
	CourseID   string
	ExerciseID string
	Limit      int
}

// loadLearningHistory reads the immutable Learning History stream for the one
// configured SisFlow user. Sequence is the authoritative ordering key here.
func (b *ContextBuilder) loadLearningHistory(ctx context.Context, userID string, snapshot *contextSnapshot) error {
	var total int
	if err := b.DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public.learning_history_events WHERE user_id = $1`, userID).Scan(&total); err != nil {
		return err
	}
	history := contextLearningHistory{TotalEvents: total, ByType: []eventCount{}, Recent: []contextHistoryItem{}}
	rows, err := b.DB.QueryContext(ctx, `
		SELECT event_type, COUNT(*)
		FROM public.learning_history_events
		WHERE user_id = $1
		GROUP BY event_type
		ORDER BY COUNT(*) DESC, event_type
		LIMIT 20`, userID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var item eventCount
		if err := rows.Scan(&item.Type, &item.Count); err != nil {
			rows.Close()
			return err
		}
		history.ByType = append(history.ByType, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	recent, err := b.DB.QueryContext(ctx, `
		SELECT sequence, event_id, event_type, occurred_at,
		       COALESCE(concept_id, ''), COALESCE(evidence_id, ''), payload
		FROM public.learning_history_events
		WHERE user_id = $1
		ORDER BY sequence DESC
		LIMIT $2`, userID, maxContextHistoryEvents)
	if err != nil {
		return err
	}
	defer recent.Close()
	for recent.Next() {
		var item contextHistoryItem
		var payload []byte
		if err := recent.Scan(&item.Sequence, &item.EventID, &item.EventType, &item.OccurredAt,
			&item.ConceptID, &item.EvidenceID, &payload); err != nil {
			return err
		}
		item.Payload = compactHistoryPayload(payload)
		history.Recent = append(history.Recent, item)
	}
	if err := recent.Err(); err != nil {
		return err
	}
	snapshot.LearningHistory = history
	return nil
}

func (b *ContextBuilder) loadConceptStates(ctx context.Context, userID string, snapshot *contextSnapshot) error {
	rows, err := b.DB.QueryContext(ctx, `
		SELECT concept_id, state, updated_at
		FROM public.learning_concept_states
		WHERE user_id = $1
		ORDER BY updated_at DESC NULLS LAST, concept_id
		LIMIT $2`, userID, maxContextStateRecords)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item contextLearningState
		var state []byte
		if err := rows.Scan(&item.ConceptID, &state, &item.UpdatedAt); err != nil {
			return err
		}
		item.State = compactStateJSON(state)
		snapshot.ConceptStates = append(snapshot.ConceptStates, item)
	}
	return rows.Err()
}

func (b *ContextBuilder) loadMechanicStates(ctx context.Context, userID string, snapshot *contextSnapshot) error {
	rows, err := b.DB.QueryContext(ctx, `
		SELECT concept_id, mechanic_id, state, updated_at
		FROM public.learning_concept_mechanic_states
		WHERE user_id = $1
		ORDER BY updated_at DESC NULLS LAST, concept_id, mechanic_id
		LIMIT $2`, userID, maxContextStateRecords)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item contextMechanicState
		var state []byte
		if err := rows.Scan(&item.ConceptID, &item.MechanicID, &state, &item.UpdatedAt); err != nil {
			return err
		}
		item.State = compactStateJSON(state)
		snapshot.MechanicStates = append(snapshot.MechanicStates, item)
	}
	return rows.Err()
}

func (b *ContextBuilder) loadReviewStates(ctx context.Context, userID string, snapshot *contextSnapshot) error {
	rows, err := b.DB.QueryContext(ctx, `
		SELECT concept_id, evidence_id, state, updated_at
		FROM public.learning_evidence_review_states
		WHERE user_id = $1
		ORDER BY updated_at DESC NULLS LAST, concept_id, evidence_id
		LIMIT $2`, userID, maxContextStateRecords)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item contextReviewState
		var state []byte
		if err := rows.Scan(&item.ConceptID, &item.EvidenceID, &state, &item.UpdatedAt); err != nil {
			return err
		}
		item.State = compactStateJSON(state)
		snapshot.ReviewStates = append(snapshot.ReviewStates, item)
	}
	return rows.Err()
}

// loadExerciseEvidence fetches detailed answer/edit/interaction payloads only
// for the active user's own activity sessions. This is intentionally a small
// recent window; older evidence remains in PostgreSQL for future on-demand APIs.
func (b *ContextBuilder) loadExerciseEvidence(ctx context.Context, userID string, snapshot *contextSnapshot) error {
	rows, err := b.DB.QueryContext(ctx, `
		SELECT te.session_id::text, te.event_type, te.created_at, te.payload
		FROM public.telemetry_events te
		JOIN public.sessions s ON s.id = te.session_id
		WHERE s.session_type = 'activity' AND s.user_id = $1
		  AND te.event_type IN (
		    'learning_answer_submitted', 'learning_answer_evaluated',
		    'exercise_answer_changed', 'exercise_interaction',
		    'exercise_response_submitted', 'photo_choice_response_submitted'
		  )
		ORDER BY te.created_at DESC
		LIMIT $2`, userID, maxContextExerciseData)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item ExerciseEvidenceRecord
		var payload []byte
		if err := rows.Scan(&item.SessionID, &item.EventType, &item.CreatedAt, &payload); err != nil {
			return err
		}
		item.Payload = compactTelemetryPayload(payload)
		snapshot.ExerciseEvidence = append(snapshot.ExerciseEvidence, item)
	}
	return rows.Err()
}

func compactHistoryPayload(raw []byte) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return nil
	}
	// Learning History payloads are authored by trusted server workflows.
	// Keep the full structured payload, but bound its serialized size.
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	if len(encoded) > 6000 {
		return json.RawMessage(fmt.Sprintf(`{"truncated":true,"original_bytes":%d}`, len(encoded)))
	}
	return encoded
}

func compactStateJSON(raw []byte) json.RawMessage {
	if len(raw) == 0 || !json.Valid(raw) {
		return nil
	}
	if len(raw) > 8000 {
		return json.RawMessage(`{"truncated":true}`)
	}
	return append(json.RawMessage(nil), raw...)
}

// QueryExerciseEvidence returns detailed answer and interaction events for the
// single configured user. Filters are optional; the result is always bounded.
func (b *ContextBuilder) QueryExerciseEvidence(ctx context.Context, userID string, query ExerciseEvidenceQuery) ([]ExerciseEvidenceRecord, error) {
	if b == nil || b.DB == nil {
		return nil, fmt.Errorf("AI context database is not configured")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		return nil, fmt.Errorf("limit must be between 1 and 200")
	}
	rows, err := b.DB.QueryContext(ctx, `
		SELECT te.session_id::text, te.event_type, te.created_at, te.payload
		FROM public.telemetry_events te
		JOIN public.sessions s ON s.id = te.session_id
		WHERE s.session_type = 'activity' AND s.user_id = $1
		  AND te.event_type IN (
		    'learning_answer_submitted', 'learning_answer_evaluated',
		    'exercise_answer_changed', 'exercise_interaction',
		    'exercise_response_submitted', 'photo_choice_response_submitted'
		  )
		  AND ($2 = '' OR te.session_id::text = $2)
		  AND ($3 = '' OR COALESCE(NULLIF(te.payload->>'course_id', ''), NULLIF(te.payload->>'courseId', ''), '') = $3)
		  AND ($4 = '' OR COALESCE(NULLIF(te.payload->>'exercise_id', ''), NULLIF(te.payload->>'exerciseId', ''), '') = $4)
		ORDER BY te.created_at DESC
		LIMIT $5`, userID, query.SessionID, query.CourseID, query.ExerciseID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ExerciseEvidenceRecord, 0)
	for rows.Next() {
		var item ExerciseEvidenceRecord
		var payload []byte
		if err := rows.Scan(&item.SessionID, &item.EventType, &item.CreatedAt, &payload); err != nil {
			return nil, err
		}
		item.Payload = compactTelemetryPayload(payload)
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
