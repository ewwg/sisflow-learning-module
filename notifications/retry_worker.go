package notifications

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"
)

// RetryWorker processes durable failed/pending deliveries. Each claimed row is
// leased in PostgreSQL, so multiple instances can safely share the same queue.
type RetryWorker struct {
	Store        *Store
	Senders      map[Channel]Sender
	WorkerID     string
	Mode         string
	BatchSize    int
	Lease        time.Duration
	PollInterval time.Duration
	BaseBackoff  time.Duration
	MaxBackoff   time.Duration
}

func NewRetryWorker(store *Store, senders map[Channel]Sender, workerID string) *RetryWorker {
	return &RetryWorker{Store: store, Senders: senders, WorkerID: workerID, Mode: "fallback", BatchSize: 20,
		Lease: 2 * time.Minute, PollInterval: 5 * time.Second, BaseBackoff: 30 * time.Second, MaxBackoff: 30 * time.Minute}
}

// RunOnce claims and processes at most one batch. It is intentionally exposed
// for deterministic integration tests and controlled operational runs.
func (w *RetryWorker) RunOnce(ctx context.Context) (int, error) {
	if err := w.Validate(); err != nil {
		return 0, err
	}
	mode := strings.ToLower(strings.TrimSpace(w.Mode))
	if mode == "" {
		mode = "fallback"
	}
	if mode != "fallback" && mode != "all" {
		return 0, fmt.Errorf("unsupported notification retry mode %q", mode)
	}
	claimed, err := w.Store.ClaimDueDeliveriesForMode(ctx, w.WorkerID, w.BatchSize, w.Lease, mode)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, item := range claimed {
		if err := ctx.Err(); err != nil {
			return processed, err
		}
		sender, ok := w.Senders[item.Delivery.Channel]
		if !ok {
			message := fmt.Sprintf("notification channel %q is not registered", item.Delivery.Channel)
			item.Delivery.LastError = &message
			item.Delivery.Status = "failed"
			if err := w.Store.FinishRetryAttempt(ctx, item.Delivery, w.retryAt(item.Delivery.AttemptCount)); err != nil {
				return processed, err
			}
			processed++
			continue
		}
		err := sender.Send(ctx, item.Message)
		if err == nil {
			item.Delivery.Status = "sent"
			item.Delivery.LastError = nil
			item.Delivery.SentAt = timePtr(time.Now().UTC())
		} else {
			message := err.Error()
			item.Delivery.LastError = &message
			item.Delivery.Status = "failed"
			log.Printf("notification retry: channel %s delivery %d failed: %v", item.Delivery.Channel, item.Delivery.ID, err)
		}
		if err := w.Store.FinishRetryAttempt(ctx, item.Delivery, w.retryAt(item.Delivery.AttemptCount)); err != nil {
			return processed, err
		}
		if item.Delivery.Status == "sent" && mode == "fallback" {
			if err := w.Store.SuppressOtherDeliveries(ctx, item.Delivery.NotificationID, item.Delivery.Channel); err != nil {
				return processed, err
			}
		}
		processed++
	}
	return processed, nil
}

func (w *RetryWorker) retryAt(attempt int) time.Time {
	base := w.BaseBackoff
	if base <= 0 {
		base = 30 * time.Second
	}
	capDelay := w.MaxBackoff
	if capDelay <= 0 {
		capDelay = 30 * time.Minute
	}
	exponent := math.Max(0, float64(attempt-2))
	delay := time.Duration(float64(base) * math.Pow(2, math.Min(exponent, 20)))
	if delay > capDelay || delay < 0 {
		delay = capDelay
	}
	return time.Now().UTC().Add(delay)
}

// Run polls until the context is cancelled. Errors are logged and retried on
// the next tick; cancellation remains the only normal shutdown mechanism.
func (w *RetryWorker) Run(ctx context.Context) error {
	if err := w.Validate(); err != nil {
		return err
	}
	interval := w.PollInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			log.Printf("notification retry worker: %v", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *RetryWorker) Validate() error {
	if w == nil || w.Store == nil {
		return fmt.Errorf("notification retry worker store is required")
	}
	if strings.TrimSpace(w.WorkerID) == "" {
		return fmt.Errorf("notification retry worker id is required")
	}
	return nil
}
