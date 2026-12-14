package notifications

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"
)

// PolicyOutboxWorker evaluates durable runtime events outside the learner HTTP request.
type PolicyOutboxWorker struct {
	Outbox       *PolicyOutbox
	Engine       *PolicyEngine
	WorkerID     string
	BatchSize    int
	Lease        time.Duration
	PollInterval time.Duration
	BaseBackoff  time.Duration
	MaxBackoff   time.Duration
}

func NewPolicyOutboxWorker(outbox *PolicyOutbox, engine *PolicyEngine, workerID string) *PolicyOutboxWorker {
	return &PolicyOutboxWorker{Outbox: outbox, Engine: engine, WorkerID: workerID, BatchSize: 20,
		Lease: time.Minute, PollInterval: 300 * time.Millisecond, BaseBackoff: time.Second, MaxBackoff: time.Minute}
}

func (w *PolicyOutboxWorker) RunOnce(ctx context.Context) (int, error) {
	if w == nil || w.Outbox == nil || w.Engine == nil || strings.TrimSpace(w.WorkerID) == "" {
		return 0, fmt.Errorf("policy outbox, engine, and worker id are required")
	}
	items, err := w.Outbox.Claim(ctx, w.WorkerID, w.BatchSize, w.Lease)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return processed, err
		}
		callCtx, cancel := context.WithTimeout(ctx, w.Lease/2)
		err := w.Engine.Handle(callCtx, item.Event)
		cancel()
		if err != nil {
			if releaseErr := w.Outbox.Fail(ctx, item.ID, w.WorkerID, err, w.retryDelay(item.Attempt)); releaseErr != nil {
				return processed, releaseErr
			}
			log.Printf("notification policy outbox: event %s failed (attempt %d): %v", item.Event.ID, item.Attempt, err)
		} else if err := w.Outbox.Complete(ctx, item.ID, w.WorkerID); err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

func (w *PolicyOutboxWorker) retryDelay(attempt int) time.Duration {
	base, capDelay := w.BaseBackoff, w.MaxBackoff
	if base <= 0 {
		base = time.Second
	}
	if capDelay <= 0 {
		capDelay = time.Minute
	}
	delay := time.Duration(float64(base) * math.Pow(2, math.Min(float64(max(0, attempt-1)), 10)))
	if delay > capDelay {
		return capDelay
	}
	return delay
}

func (w *PolicyOutboxWorker) Run(ctx context.Context) error {
	if w == nil || w.Outbox == nil || w.Engine == nil {
		return fmt.Errorf("policy outbox worker is not configured")
	}
	interval := w.PollInterval
	if interval <= 0 {
		interval = 300 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			log.Printf("notification policy outbox worker: %v", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
