package notifications

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PolicyOutbox persists runtime events before the HTTP request is completed.
// A separate worker evaluates policies and dispatches notifications.
type PolicyOutbox struct{ db *sql.DB }

type PolicyOutboxItem struct {
	ID      int64
	Event   PolicyEvent
	Attempt int
}

func NewPolicyOutbox(db *sql.DB) *PolicyOutbox { return &PolicyOutbox{db: db} }

// EnqueueTx must be called in the same transaction that persists the source
// runtime event. event.ID is the stable idempotency key.
func (o *PolicyOutbox) EnqueueTx(ctx context.Context, tx *sql.Tx, event PolicyEvent) error {
	if o == nil || o.db == nil || tx == nil {
		return errors.New("policy outbox and transaction are required")
	}
	if strings.TrimSpace(event.ID) == "" {
		return errors.New("policy outbox event id is required")
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode policy outbox event: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO public.notification_policy_outbox (event_id, event_payload)
		VALUES ($1, $2::jsonb)
		ON CONFLICT (event_id) DO NOTHING`, event.ID, string(payload))
	if err != nil {
		return fmt.Errorf("enqueue policy event %q: %w", event.ID, err)
	}
	return nil
}

func (o *PolicyOutbox) Claim(ctx context.Context, workerID string, limit int, lease time.Duration) ([]PolicyOutboxItem, error) {
	if o == nil || o.db == nil {
		return nil, errors.New("policy outbox database is required")
	}
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		return nil, errors.New("policy outbox worker id is required")
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	if lease <= 0 {
		lease = time.Minute
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
		SELECT id, event_payload, attempts
		FROM public.notification_policy_outbox
		WHERE (status = 'pending' AND available_at <= now())
		   OR (status = 'processing' AND lease_until <= now())
		ORDER BY id
		LIMIT $1
		FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return nil, fmt.Errorf("claim policy outbox rows: %w", err)
	}
	type claimed struct {
		id       int64
		payload  []byte
		attempts int
	}
	var selected []claimed
	for rows.Next() {
		var item claimed
		if err := rows.Scan(&item.id, &item.payload, &item.attempts); err != nil {
			rows.Close()
			return nil, err
		}
		selected = append(selected, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	items := make([]PolicyOutboxItem, 0, len(selected))
	for _, row := range selected {
		if _, err := tx.ExecContext(ctx, `UPDATE public.notification_policy_outbox
			SET status='processing', attempts=attempts+1, locked_by=$2,
			    lease_until=now()+($3 * interval '1 second'), updated_at=now()
			WHERE id=$1`, row.id, workerID, lease.Seconds()); err != nil {
			return nil, fmt.Errorf("lease policy outbox row %d: %w", row.id, err)
		}
		var event PolicyEvent
		if err := json.Unmarshal(row.payload, &event); err != nil {
			return nil, fmt.Errorf("decode policy outbox row %d: %w", row.id, err)
		}
		items = append(items, PolicyOutboxItem{ID: row.id, Event: event, Attempt: row.attempts + 1})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return items, nil
}

func (o *PolicyOutbox) Complete(ctx context.Context, id int64, workerID string) error {
	result, err := o.db.ExecContext(ctx, `UPDATE public.notification_policy_outbox
		SET status='processed', processed_at=now(), locked_by=NULL, lease_until=NULL,
		    last_error=NULL, updated_at=now()
		WHERE id=$1 AND status='processing' AND locked_by=$2`, id, workerID)
	if err != nil {
		return fmt.Errorf("complete policy outbox row %d: %w", id, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("policy outbox row %d lease was lost", id)
	}
	return nil
}

func (o *PolicyOutbox) Fail(ctx context.Context, id int64, workerID string, cause error, retryAfter time.Duration) error {
	if retryAfter < time.Second {
		retryAfter = time.Second
	}
	message := "unknown error"
	if cause != nil {
		message = cause.Error()
	}
	result, err := o.db.ExecContext(ctx, `UPDATE public.notification_policy_outbox
		SET status='pending', available_at=now()+($3 * interval '1 second'),
		    locked_by=NULL, lease_until=NULL, last_error=$4, updated_at=now()
		WHERE id=$1 AND status='processing' AND locked_by=$2`, id, workerID, retryAfter.Seconds(), message)
	if err != nil {
		return fmt.Errorf("release policy outbox row %d: %w", id, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("policy outbox row %d lease was lost", id)
	}
	return nil
}
