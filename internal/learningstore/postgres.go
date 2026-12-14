// Package learningstore persists the Concept/Evidence learning model.
// It deliberately does not calculate mastery or scheduling: those remain pure
// Go domain packages. Every operation resolves ownership from an
// existing activity session rather than accepting a user_id from the caller.
package learningstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotFound        = errors.New("learning state not found")
	ErrInvalidSession  = errors.New("invalid activity session")
	ErrHistoryConflict = errors.New("history event id already exists with different content")
)

type Repository struct{ db *sql.DB }

func NewPostgres(db *sql.DB) (*Repository, error) {
	if db == nil {
		return nil, errors.New("learningstore: database is required")
	}
	return &Repository{db: db}, nil
}

func (r *Repository) resolveUser(ctx context.Context, sessionID string) (string, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || sessionID == "anonymous" {
		return "", fmt.Errorf("%w: valid activity session id is required", ErrInvalidSession)
	}
	var userID string
	err := r.db.QueryRowContext(ctx, `
        SELECT user_id FROM public.sessions
        WHERE id = $1 AND session_type = 'activity'
    `, sessionID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: activity session %q does not exist", ErrInvalidSession, sessionID)
	}
	if err != nil {
		return "", fmt.Errorf("resolve activity session owner: %w", err)
	}
	if strings.TrimSpace(userID) == "" {
		return "", fmt.Errorf("%w: activity session has an empty user_id", ErrInvalidSession)
	}
	return userID, nil
}

func validateObject(id, field string, payload json.RawMessage) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%s is required", field)
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(payload, &value); err != nil {
		return fmt.Errorf("%s must be a JSON object: %w", field, err)
	}
	if value == nil {
		return fmt.Errorf("%s must be a JSON object", field)
	}
	return nil
}

func (r *Repository) GetConceptState(ctx context.Context, sessionID, conceptID string) (json.RawMessage, error) {
	userID, err := r.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	var state []byte
	err = r.db.QueryRowContext(ctx, `SELECT state FROM public.learning_concept_states WHERE user_id=$1 AND concept_id=$2`, userID, conceptID).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get ConceptState: %w", err)
	}
	return json.RawMessage(state), nil
}

func (r *Repository) GetMechanicState(ctx context.Context, sessionID, conceptID, mechanicID string) (json.RawMessage, error) {
	userID, err := r.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	var state []byte
	err = r.db.QueryRowContext(ctx, `SELECT state FROM public.learning_concept_mechanic_states WHERE user_id=$1 AND concept_id=$2 AND mechanic_id=$3`, userID, conceptID, mechanicID).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get ConceptMechanicState: %w", err)
	}
	return json.RawMessage(state), nil
}

func (r *Repository) GetReviewState(ctx context.Context, sessionID, conceptID, evidenceID string) (json.RawMessage, error) {
	userID, err := r.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	var state []byte
	err = r.db.QueryRowContext(ctx, `SELECT state FROM public.learning_evidence_review_states WHERE user_id=$1 AND concept_id=$2 AND evidence_id=$3`, userID, conceptID, evidenceID).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get EvidenceReviewState: %w", err)
	}
	return json.RawMessage(state), nil
}

type HistoryEvent struct {
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	OccurredAt time.Time       `json:"occurred_at"`
	ConceptID  string          `json:"concept_id,omitempty"`
	EvidenceID string          `json:"evidence_id,omitempty"`
	Payload    json.RawMessage `json:"payload"`
}

type HistoryRecord struct {
	HistoryEvent
	Sequence int64 `json:"sequence"`
}

func canonicalJSON(raw json.RawMessage) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func sameHistoryEvent(a, b HistoryEvent) bool {
	if a.EventID != b.EventID || a.EventType != b.EventType ||
		!a.OccurredAt.UTC().Equal(b.OccurredAt.UTC()) ||
		a.ConceptID != b.ConceptID || a.EvidenceID != b.EvidenceID {
		return false
	}
	left, leftErr := canonicalJSON(a.Payload)
	right, rightErr := canonicalJSON(b.Payload)
	return leftErr == nil && rightErr == nil && bytes.Equal(left, right)
}

// AppendHistory is idempotent by (user_id,event_id). A transaction-scoped
// advisory lock serializes sequence assignment for one user and prevents gaps
// caused by concurrent retries of the same event.
func (r *Repository) AppendHistory(ctx context.Context, sessionID string, event HistoryEvent) (HistoryRecord, error) {
	if strings.TrimSpace(event.EventID) == "" || strings.TrimSpace(event.EventType) == "" {
		return HistoryRecord{}, errors.New("event_id and event_type are required")
	}
	if event.OccurredAt.IsZero() {
		return HistoryRecord{}, errors.New("occurred_at is required")
	}
	event.OccurredAt = event.OccurredAt.UTC().Truncate(time.Microsecond)
	if err := validateObject(event.EventID, "event_id", event.Payload); err != nil {
		return HistoryRecord{}, err
	}
	userID, err := r.resolveUser(ctx, sessionID)
	if err != nil {
		return HistoryRecord{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return HistoryRecord{}, fmt.Errorf("begin history append: %w", err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, userID); err != nil {
		return HistoryRecord{}, fmt.Errorf("lock user history: %w", err)
	}
	existing, err := scanHistory(tx.QueryRowContext(ctx, `
        SELECT sequence, event_type, occurred_at, COALESCE(concept_id,''), COALESCE(evidence_id,''), payload
        FROM public.learning_history_events WHERE user_id=$1 AND event_id=$2
    `, userID, event.EventID), event.EventID)
	if err == nil {
		existingEvent := existing.HistoryEvent
		if !sameHistoryEvent(existingEvent, event) {
			return HistoryRecord{}, fmt.Errorf("%w: %s", ErrHistoryConflict, event.EventID)
		}
		if err := tx.Commit(); err != nil {
			return HistoryRecord{}, err
		}
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return HistoryRecord{}, fmt.Errorf("check history duplicate: %w", err)
	}
	var sequence int64
	err = tx.QueryRowContext(ctx, `
        INSERT INTO public.learning_history_counters (user_id, last_sequence) VALUES ($1, 1)
        ON CONFLICT (user_id) DO UPDATE SET last_sequence = public.learning_history_counters.last_sequence + 1
        RETURNING last_sequence
    `, userID).Scan(&sequence)
	if err != nil {
		return HistoryRecord{}, fmt.Errorf("allocate history sequence: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
        INSERT INTO public.learning_history_events
            (user_id, sequence, event_id, event_type, occurred_at, concept_id, evidence_id, payload)
        VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,''),$8::jsonb)
    `, userID, sequence, event.EventID, event.EventType, event.OccurredAt.UTC(), event.ConceptID, event.EvidenceID, []byte(event.Payload))
	if err != nil {
		return HistoryRecord{}, fmt.Errorf("insert history event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return HistoryRecord{}, fmt.Errorf("commit history event: %w", err)
	}
	return HistoryRecord{HistoryEvent: event, Sequence: sequence}, nil
}

func scanHistory(row *sql.Row, eventID string) (HistoryRecord, error) {
	var result HistoryRecord
	result.EventID = eventID
	var payload []byte
	err := row.Scan(&result.Sequence, &result.EventType, &result.OccurredAt, &result.ConceptID, &result.EvidenceID, &payload)
	if err != nil {
		return HistoryRecord{}, err
	}
	result.Payload = json.RawMessage(payload)
	result.OccurredAt = result.OccurredAt.UTC()
	return result, nil
}

func (r *Repository) ListHistory(ctx context.Context, sessionID string, afterSequence int64, limit int) ([]HistoryRecord, error) {
	if afterSequence < 0 {
		return nil, errors.New("after_sequence must be non-negative")
	}
	if limit <= 0 || limit > 500 {
		return nil, errors.New("limit must be between 1 and 500")
	}
	userID, err := r.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `
        SELECT sequence, event_id, event_type, occurred_at, COALESCE(concept_id,''), COALESCE(evidence_id,''), payload
        FROM public.learning_history_events WHERE user_id=$1 AND sequence>$2
        ORDER BY sequence ASC LIMIT $3
    `, userID, afterSequence, limit)
	if err != nil {
		return nil, fmt.Errorf("list history: %w", err)
	}
	defer rows.Close()
	result := make([]HistoryRecord, 0)
	for rows.Next() {
		var item HistoryRecord
		var payload []byte
		if err := rows.Scan(&item.Sequence, &item.EventID, &item.EventType, &item.OccurredAt, &item.ConceptID, &item.EvidenceID, &payload); err != nil {
			return nil, err
		}
		item.Payload = json.RawMessage(payload)
		item.OccurredAt = item.OccurredAt.UTC()
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// ProjectConceptState reads the Concept's relevant immutable History and saves
// the resulting snapshot in one transaction. The per-user advisory lock is the
// same lock used by AppendHistory, so no event can be appended between the
// snapshot read and its upsert.
func (r *Repository) ProjectConceptState(
	ctx context.Context,
	sessionID string,
	conceptID string,
	project func([]HistoryRecord) (json.RawMessage, time.Time, error),
) error {
	if strings.TrimSpace(conceptID) == "" {
		return errors.New("concept_id is required")
	}
	if project == nil {
		return errors.New("ConceptState projector is required")
	}
	userID, err := r.resolveUser(ctx, sessionID)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin ConceptState projection: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, userID); err != nil {
		return fmt.Errorf("lock user History for ConceptState projection: %w", err)
	}

	const pageSize = 500
	afterSequence := int64(0)
	records := make([]HistoryRecord, 0)
	for {
		rows, queryErr := tx.QueryContext(ctx, `
            SELECT sequence, event_id, event_type, occurred_at,
                   COALESCE(concept_id,''), COALESCE(evidence_id,''), payload
            FROM public.learning_history_events
            WHERE user_id=$1 AND concept_id=$2
              AND event_type IN ('evidence_observation_recorded', 'evidence_reopened')
              AND sequence>$3
            ORDER BY sequence ASC
            LIMIT $4
        `, userID, conceptID, afterSequence, pageSize)
		if queryErr != nil {
			return fmt.Errorf("read History for ConceptState projection: %w", queryErr)
		}
		page := make([]HistoryRecord, 0, pageSize)
		for rows.Next() {
			var item HistoryRecord
			var payload []byte
			if scanErr := rows.Scan(&item.Sequence, &item.EventID, &item.EventType, &item.OccurredAt, &item.ConceptID, &item.EvidenceID, &payload); scanErr != nil {
				rows.Close()
				return fmt.Errorf("scan History for ConceptState projection: %w", scanErr)
			}
			item.Payload = json.RawMessage(payload)
			item.OccurredAt = item.OccurredAt.UTC()
			page = append(page, item)
		}
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if rowsErr != nil {
			return fmt.Errorf("iterate History for ConceptState projection: %w", rowsErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close History projection rows: %w", closeErr)
		}
		if len(page) == 0 {
			break
		}
		afterSequence = page[len(page)-1].Sequence
		records = append(records, page...)
		if len(page) < pageSize {
			break
		}
	}

	state, updatedAt, err := project(records)
	if err != nil {
		return fmt.Errorf("calculate ConceptState projection: %w", err)
	}
	if err := validateObject(conceptID, "concept_id", state); err != nil {
		return err
	}
	if updatedAt.IsZero() {
		return errors.New("ConceptState projection updated_at is required")
	}
	_, err = tx.ExecContext(ctx, `
        INSERT INTO public.learning_concept_states (user_id, concept_id, state, updated_at)
        VALUES ($1, $2, $3::jsonb, $4)
        ON CONFLICT (user_id, concept_id) DO UPDATE
        SET state=EXCLUDED.state, updated_at=EXCLUDED.updated_at
    `, userID, conceptID, []byte(state), updatedAt.UTC())
	if err != nil {
		return fmt.Errorf("persist projected ConceptState: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit ConceptState projection: %w", err)
	}
	return nil
}

// ProjectEvidenceReviewState rebuilds one FSRS schedule from immutable SRS
// History and persists it under the same per-user advisory lock as History
// appends. If no SRS events exist, an older explicitly stored state is left
// untouched.
func (r *Repository) ProjectEvidenceReviewState(
	ctx context.Context,
	sessionID, conceptID, evidenceID string,
	project func([]HistoryRecord) (json.RawMessage, time.Time, error),
) error {
	if strings.TrimSpace(conceptID) == "" || strings.TrimSpace(evidenceID) == "" {
		return errors.New("concept_id and evidence_id are required")
	}
	if project == nil {
		return errors.New("EvidenceReviewState projector is required")
	}
	userID, err := r.resolveUser(ctx, sessionID)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin EvidenceReviewState projection: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, userID); err != nil {
		return fmt.Errorf("lock user History for EvidenceReviewState projection: %w", err)
	}

	const pageSize = 500
	afterSequence := int64(0)
	records := make([]HistoryRecord, 0)
	for {
		rows, queryErr := tx.QueryContext(ctx, `
            SELECT sequence, event_id, event_type, occurred_at,
                   COALESCE(concept_id,''), COALESCE(evidence_id,''), payload
            FROM public.learning_history_events
            WHERE user_id=$1 AND concept_id=$2 AND evidence_id=$3
              AND event_type='srs_review_recorded' AND sequence>$4
            ORDER BY sequence ASC LIMIT $5
        `, userID, conceptID, evidenceID, afterSequence, pageSize)
		if queryErr != nil {
			return fmt.Errorf("read History for EvidenceReviewState projection: %w", queryErr)
		}
		page := make([]HistoryRecord, 0, pageSize)
		for rows.Next() {
			var item HistoryRecord
			var payload []byte
			if scanErr := rows.Scan(&item.Sequence, &item.EventID, &item.EventType, &item.OccurredAt, &item.ConceptID, &item.EvidenceID, &payload); scanErr != nil {
				rows.Close()
				return fmt.Errorf("scan History for EvidenceReviewState projection: %w", scanErr)
			}
			item.Payload = json.RawMessage(payload)
			item.OccurredAt = item.OccurredAt.UTC()
			page = append(page, item)
		}
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if rowsErr != nil {
			return fmt.Errorf("iterate History for EvidenceReviewState projection: %w", rowsErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close EvidenceReviewState projection rows: %w", closeErr)
		}
		if len(page) == 0 {
			break
		}
		afterSequence = page[len(page)-1].Sequence
		records = append(records, page...)
		if len(page) < pageSize {
			break
		}
	}
	if len(records) == 0 {
		return tx.Commit()
	}
	state, updatedAt, err := project(records)
	if err != nil {
		return fmt.Errorf("calculate EvidenceReviewState projection: %w", err)
	}
	if err := validateObject(evidenceID, "evidence_id", state); err != nil {
		return err
	}
	if updatedAt.IsZero() {
		return errors.New("EvidenceReviewState projection updated_at is required")
	}
	_, err = tx.ExecContext(ctx, `
        INSERT INTO public.learning_evidence_review_states (user_id, concept_id, evidence_id, state, updated_at)
        VALUES ($1, $2, $3, $4::jsonb, $5)
        ON CONFLICT (user_id, concept_id, evidence_id) DO UPDATE
        SET state=EXCLUDED.state, updated_at=EXCLUDED.updated_at
    `, userID, conceptID, evidenceID, []byte(state), updatedAt.UTC())
	if err != nil {
		return fmt.Errorf("persist projected EvidenceReviewState: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit EvidenceReviewState projection: %w", err)
	}
	return nil
}
