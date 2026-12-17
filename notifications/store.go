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

var (
	ErrNotificationNotFound = errors.New("notification not found")
	ErrDeliveryAlreadySent  = errors.New("notification delivery already sent")
)

type Notification struct {
	ID            int64                  `json:"id"`
	UserID        string                 `json:"user_id"`
	Type          string                 `json:"type"`
	Title         string                 `json:"title"`
	Body          string                 `json:"body"`
	SourceEventID *string                `json:"source_event_id,omitempty"`
	Metadata      map[string]interface{} `json:"metadata,omitempty"`
	CreatedAt     time.Time              `json:"created_at"`
	ReadAt        *time.Time             `json:"read_at,omitempty"`
}

type Delivery struct {
	ID             int64      `json:"id"`
	NotificationID int64      `json:"notification_id"`
	Channel        Channel    `json:"channel"`
	Status         string     `json:"status"`
	AttemptCount   int        `json:"attempt_count"`
	MaxAttempts    int        `json:"max_attempts"`
	ClaimedBy      string     `json:"-"`
	LastError      *string    `json:"last_error,omitempty"`
	SentAt         *time.Time `json:"sent_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Create stores a notification. A non-empty source_event_id makes creation
// idempotent for a recipient; retries return the already persisted row.
func (s *Store) Create(ctx context.Context, n Notification) (Notification, bool, error) {
	if s == nil || s.db == nil {
		return Notification{}, false, errors.New("notification store: database is nil")
	}
	n.UserID = strings.TrimSpace(n.UserID)
	n.Type = strings.TrimSpace(n.Type)
	n.Title = strings.TrimSpace(n.Title)
	if n.UserID == "" || n.Title == "" {
		return Notification{}, false, errors.New("notification user_id and title are required")
	}
	if n.Type == "" {
		n.Type = "general"
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now().UTC()
	}

	metadata, err := json.Marshal(n.Metadata)
	if err != nil {
		return Notification{}, false, fmt.Errorf("encode notification metadata: %w", err)
	}
	const insert = `
		INSERT INTO public.notifications
			(recipient_key, notification_type, title, body, source_event_id, created_at, delivery_metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)
		ON CONFLICT (recipient_key, source_event_id)
		WHERE recipient_key IS NOT NULL AND source_event_id IS NOT NULL
		DO NOTHING
		RETURNING id, COALESCE(recipient_key, user_id::text), notification_type, title, body, source_event_id, created_at, read_at, delivery_metadata`

	created, err := scanNotification(s.db.QueryRowContext(ctx, insert,
		n.UserID, n.Type, n.Title, n.Body, nullableString(n.SourceEventID), n.CreatedAt, string(metadata)))
	if err == nil {
		return created, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Notification{}, false, fmt.Errorf("create notification: %w", err)
	}
	if n.SourceEventID == nil || strings.TrimSpace(*n.SourceEventID) == "" {
		return Notification{}, false, errors.New("create notification: insert returned no row without an idempotency key")
	}
	const selectExisting = `SELECT id, COALESCE(recipient_key, user_id::text), notification_type, title, body, source_event_id, created_at, read_at, delivery_metadata
		FROM public.notifications WHERE recipient_key = $1 AND source_event_id = $2`
	existing, err := scanNotification(s.db.QueryRowContext(ctx, selectExisting, n.UserID, *n.SourceEventID))
	if err != nil {
		return Notification{}, false, fmt.Errorf("load existing notification: %w", err)
	}
	return existing, false, nil
}

func (s *Store) List(ctx context.Context, userID string, limit, offset int, unreadOnly bool) ([]Notification, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("notification store: database is nil")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("notification user_id is required")
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT id, COALESCE(recipient_key, user_id::text), notification_type, title, body, source_event_id, created_at, read_at, delivery_metadata
		FROM public.notifications WHERE (recipient_key = $1 OR (recipient_key IS NULL AND user_id::text = $1))`
	if unreadOnly {
		query += ` AND read_at IS NULL`
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`
	rows, err := s.db.QueryContext(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	defer rows.Close()
	items := make([]Notification, 0)
	for rows.Next() {
		item, scanErr := scanNotification(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan notification: %w", scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notifications: %w", err)
	}
	return items, nil
}

func (s *Store) MarkRead(ctx context.Context, userID string, id int64) error {
	if s == nil || s.db == nil {
		return errors.New("notification store: database is nil")
	}
	if strings.TrimSpace(userID) == "" || id <= 0 {
		return ErrNotificationNotFound
	}
	result, err := s.db.ExecContext(ctx, `UPDATE public.notifications SET read_at = COALESCE(read_at, now()) WHERE id = $1 AND (recipient_key = $2 OR (recipient_key IS NULL AND user_id::text = $2))`, id, userID)
	if err != nil {
		return fmt.Errorf("mark notification read: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("mark notification read rows: %w", err)
	}
	if affected == 0 {
		return ErrNotificationNotFound
	}
	return nil
}

func (s *Store) UpsertDelivery(ctx context.Context, d Delivery) (Delivery, error) {
	if s == nil || s.db == nil {
		return Delivery{}, errors.New("notification store: database is nil")
	}
	if d.NotificationID <= 0 || strings.TrimSpace(string(d.Channel)) == "" {
		return Delivery{}, errors.New("notification_id and channel are required")
	}
	if d.Status == "" {
		d.Status = "pending"
	}
	const query = `INSERT INTO public.notification_deliveries
		(notification_id, channel, status, attempt_count, last_error, sent_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,now())
		ON CONFLICT (notification_id, channel) DO UPDATE SET
			status=EXCLUDED.status, attempt_count=EXCLUDED.attempt_count,
			last_error=EXCLUDED.last_error, sent_at=EXCLUDED.sent_at, updated_at=now()
		RETURNING id, notification_id, channel, status, attempt_count, last_error, sent_at, created_at, updated_at`
	var out Delivery
	var lastErr sql.NullString
	var sentAt sql.NullTime
	err := s.db.QueryRowContext(ctx, query, d.NotificationID, string(d.Channel), d.Status, d.AttemptCount, nullableString(d.LastError), d.SentAt).
		Scan(&out.ID, &out.NotificationID, &out.Channel, &out.Status, &out.AttemptCount, &lastErr, &sentAt, &out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return Delivery{}, fmt.Errorf("upsert notification delivery: %w", err)
	}
	if lastErr.Valid {
		out.LastError = &lastErr.String
	}
	if sentAt.Valid {
		out.SentAt = &sentAt.Time
	}
	return out, nil
}

type rowScanner interface{ Scan(dest ...any) error }

func scanNotification(row rowScanner) (Notification, error) {
	var n Notification
	var source sql.NullString
	var readAt sql.NullTime
	var metadata []byte
	err := row.Scan(&n.ID, &n.UserID, &n.Type, &n.Title, &n.Body, &source, &n.CreatedAt, &readAt, &metadata)
	if source.Valid {
		n.SourceEventID = &source.String
	}
	if readAt.Valid {
		n.ReadAt = &readAt.Time
	}
	if err == nil && len(metadata) > 0 && string(metadata) != "null" {
		if decodeErr := json.Unmarshal(metadata, &n.Metadata); decodeErr != nil {
			return Notification{}, fmt.Errorf("decode notification metadata: %w", decodeErr)
		}
	}
	return n, err
}
func nullableString(value *string) any {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	return *value
}

// BeginDelivery atomically creates a pending delivery or increments the attempt
// counter for an existing (notification, channel) pair.
func (s *Store) BeginDelivery(ctx context.Context, notificationID int64, channel Channel) (Delivery, error) {
	if s == nil || s.db == nil {
		return Delivery{}, errors.New("notification store: database is nil")
	}
	if notificationID <= 0 || strings.TrimSpace(string(channel)) == "" {
		return Delivery{}, errors.New("notification_id and channel are required")
	}
	const query = `INSERT INTO public.notification_deliveries
		(notification_id, channel, status, attempt_count, lease_until, claimed_by, updated_at)
		VALUES ($1, $2, 'processing', 1, now()+interval '2 minutes', 'sync', now())
		ON CONFLICT (notification_id, channel) DO UPDATE SET
			status='processing', attempt_count=public.notification_deliveries.attempt_count + 1,
			last_error=NULL, sent_at=NULL, lease_until=now()+interval '2 minutes', claimed_by='sync', updated_at=now()
		WHERE public.notification_deliveries.status NOT IN ('sent','dead')
		RETURNING id, notification_id, channel, status, attempt_count, last_error, sent_at, created_at, updated_at`
	var out Delivery
	var lastErr sql.NullString
	var sentAt sql.NullTime
	err := s.db.QueryRowContext(ctx, query, notificationID, string(channel)).Scan(
		&out.ID, &out.NotificationID, &out.Channel, &out.Status, &out.AttemptCount, &lastErr, &sentAt, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, ErrDeliveryAlreadySent
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("begin notification delivery: %w", err)
	}
	if lastErr.Valid {
		out.LastError = &lastErr.String
	}
	if sentAt.Valid {
		out.SentAt = &sentAt.Time
	}
	return out, nil
}

// FinishDelivery records the outcome of the attempt started by BeginDelivery.
func (s *Store) FinishDelivery(ctx context.Context, d Delivery) error {
	if s == nil || s.db == nil {
		return errors.New("notification store: database is nil")
	}
	if d.NotificationID <= 0 || strings.TrimSpace(string(d.Channel)) == "" {
		return errors.New("notification_id and channel are required")
	}
	if d.Status == "" {
		return errors.New("delivery status is required")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE public.notification_deliveries
		SET last_error=$4, sent_at=$5,
		    status=CASE WHEN $3='failed' AND attempt_count >= max_attempts THEN 'dead' ELSE $3 END,
		    next_attempt_at=CASE WHEN $3='failed' AND attempt_count < max_attempts THEN now()+interval '30 seconds' ELSE NULL END,
		    lease_until=NULL, claimed_by=NULL, updated_at=now()
		WHERE notification_id=$1 AND channel=$2 AND claimed_by='sync'`, d.NotificationID, string(d.Channel), d.Status, nullableString(d.LastError), d.SentAt)
	if err != nil {
		return fmt.Errorf("finish notification delivery: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("finish notification delivery rows: %w", err)
	}
	if affected == 0 {
		return errors.New("finish notification delivery: delivery row not found")
	}
	return nil
}

// ClaimedDelivery is a durable delivery attempt leased to one worker instance.
type ClaimedDelivery struct {
	Delivery Delivery
	Message  Message
}

// ClaimDueDeliveries atomically leases due deliveries. SKIP LOCKED allows multiple
// workers to poll the same table without claiming the same row concurrently.
func (s *Store) ClaimDueDeliveries(ctx context.Context, workerID string, limit int, lease time.Duration) ([]ClaimedDelivery, error) {
	return s.ClaimDueDeliveriesForMode(ctx, workerID, limit, lease, "fallback")
}

// ClaimDueDeliveriesForMode claims due delivery rows according to the policy
// that was active when the worker was created. In all mode, a successful
// sibling channel must not block retries for failed channels of the same
// notification. In fallback mode, any successful channel completes the
// notification and suppresses its remaining channels.
func (s *Store) ClaimDueDeliveriesForMode(ctx context.Context, workerID string, limit int, lease time.Duration, mode string) ([]ClaimedDelivery, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("notification store: database is nil")
	}
	if strings.TrimSpace(workerID) == "" {
		return nil, errors.New("notification worker id is required")
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "fallback"
	}
	if mode != "fallback" && mode != "all" {
		return nil, fmt.Errorf("unsupported notification retry mode %q", mode)
	}
	const q = `WITH exhausted AS (
		UPDATE public.notification_deliveries d
		SET status='dead', lease_until=NULL, claimed_by=NULL,
		    last_error=COALESCE(d.last_error,'worker lease expired after maximum attempts'), updated_at=now()
		WHERE d.status='processing' AND d.lease_until < now() AND d.attempt_count >= d.max_attempts
		RETURNING d.id
	), eligible_notifications AS (
		SELECT n.id FROM public.notifications n
		WHERE EXISTS (SELECT 1 FROM public.notification_deliveries due
		              WHERE due.notification_id=n.id
		                AND ((due.status IN ('pending','failed') AND COALESCE(due.next_attempt_at,due.created_at)<=now())
		                  OR (due.status='processing' AND due.lease_until<now()))
		                AND due.attempt_count<due.max_attempts)
		  AND ($4 = 'all' OR NOT EXISTS (SELECT 1 FROM public.notification_deliveries sent
		                  WHERE sent.notification_id=n.id AND sent.status='sent'))
		  AND NOT EXISTS (SELECT 1 FROM public.notification_deliveries active
		                  WHERE active.notification_id=n.id AND active.status='processing' AND active.lease_until>=now())
		ORDER BY n.id FOR UPDATE SKIP LOCKED LIMIT $1
	), candidates AS (
		SELECT due.id FROM eligible_notifications n
		CROSS JOIN LATERAL (SELECT d.id FROM public.notification_deliveries d
		    WHERE d.notification_id=n.id
		      AND ((d.status IN ('pending','failed') AND COALESCE(d.next_attempt_at,d.created_at)<=now())
		        OR (d.status='processing' AND d.lease_until<now()))
		      AND d.attempt_count<d.max_attempts
		    ORDER BY COALESCE(d.next_attempt_at,d.created_at),d.id LIMIT 1) due
	), claimed AS (
		UPDATE public.notification_deliveries d
		SET status='processing', attempt_count=d.attempt_count+1,
		    lease_until=now()+($2 * interval '1 second'), last_attempt_at=now(), claimed_by=$3, updated_at=now()
		FROM candidates c WHERE d.id=c.id
		RETURNING d.id, d.notification_id, d.channel, d.status, d.attempt_count,
		          d.last_error, d.sent_at, d.created_at, d.updated_at, d.max_attempts, d.claimed_by
	)
	SELECT c.id, c.notification_id, c.channel, c.status, c.attempt_count,
	       c.last_error, c.sent_at, c.created_at, c.updated_at, c.max_attempts, c.claimed_by,
	       COALESCE(n.recipient_key,n.user_id::text), n.notification_type, n.title, n.body,
	       n.source_event_id, COALESCE(n.delivery_metadata,'{}'::jsonb)
	FROM claimed c JOIN public.notifications n ON n.id=c.notification_id ORDER BY c.id`
	rows, err := s.db.QueryContext(ctx, q, limit, int64(lease.Seconds()), workerID, mode)
	if err != nil {
		return nil, fmt.Errorf("claim notification deliveries: %w", err)
	}
	defer rows.Close()
	out := make([]ClaimedDelivery, 0)
	for rows.Next() {
		var item ClaimedDelivery
		var lastErr, source sql.NullString
		var sentAt sql.NullTime
		var metadata []byte
		if err := rows.Scan(&item.Delivery.ID, &item.Delivery.NotificationID, &item.Delivery.Channel, &item.Delivery.Status, &item.Delivery.AttemptCount, &lastErr, &sentAt, &item.Delivery.CreatedAt, &item.Delivery.UpdatedAt, &item.Delivery.MaxAttempts, &item.Delivery.ClaimedBy, &item.Message.UserKey, &item.Message.Type, &item.Message.Title, &item.Message.Body, &source, &metadata); err != nil {
			return nil, fmt.Errorf("scan claimed notification delivery: %w", err)
		}
		if lastErr.Valid {
			item.Delivery.LastError = &lastErr.String
		}
		if sentAt.Valid {
			item.Delivery.SentAt = &sentAt.Time
		}
		if source.Valid {
			item.Message.SourceEventID = source.String
		}
		if err := json.Unmarshal(metadata, &item.Message.Metadata); err != nil {
			return nil, fmt.Errorf("decode notification delivery metadata: %w", err)
		}
		item.Message.NotificationID = item.Delivery.NotificationID
		item.Message.Channels = []Channel{item.Delivery.Channel}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claimed notification deliveries: %w", err)
	}
	return out, nil
}

// FinishRetryAttempt completes a leased attempt and schedules exponential retry.
func (s *Store) FinishRetryAttempt(ctx context.Context, d Delivery, retryAt time.Time) error {
	if s == nil || s.db == nil {
		return errors.New("notification store: database is nil")
	}
	var status string
	var next any
	var sent any
	if d.Status == "sent" {
		status = "sent"
		sent = d.SentAt
		next = nil
	} else if d.AttemptCount >= max(1, d.MaxAttempts) {
		status = "dead"
		next = nil
	} else {
		status = "failed"
		next = retryAt
	}
	result, err := s.db.ExecContext(ctx, `UPDATE public.notification_deliveries SET status=$2,last_error=$3,sent_at=$4,next_attempt_at=$5,lease_until=NULL,claimed_by=NULL,updated_at=now() WHERE id=$1 AND status='processing' AND claimed_by=$6`, d.ID, status, nullableString(d.LastError), sent, next, d.ClaimedBy)
	if err != nil {
		return fmt.Errorf("finish retry delivery: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("finish retry delivery rows: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("finish retry delivery: lease is no longer owned by %q", d.ClaimedBy)
	}
	return nil
}

// Suppress fallback channels after one channel has delivered successfully.
// This preserves the existing first-success channel semantics during retries.
func (s *Store) SuppressOtherDeliveries(ctx context.Context, notificationID int64, successfulChannel Channel) error {
	if s == nil || s.db == nil {
		return errors.New("notification store: database is nil")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE public.notification_deliveries SET status='suppressed',next_attempt_at=NULL,lease_until=NULL,claimed_by=NULL,updated_at=now() WHERE notification_id=$1 AND channel<>$2 AND status IN ('pending','failed')`, notificationID, string(successfulChannel))
	if err != nil {
		return fmt.Errorf("suppress fallback notification deliveries: %w", err)
	}
	return nil
}
