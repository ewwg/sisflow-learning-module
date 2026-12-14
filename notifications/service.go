package notifications

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
)

type MultiChannelService struct {
	senders map[Channel]Sender
	store   *Store
	policy  PolicyConfig
}

func NewService() *MultiChannelService {
	return &MultiChannelService{
		senders: make(map[Channel]Sender),
		policy:  PolicyConfig{Mode: "fallback"},
	}
}

func (s *MultiChannelService) SetStore(db *sql.DB) {
	if db == nil {
		s.store = nil
		return
	}
	s.store = NewStore(db)
}

// SetPolicy validates and installs the runtime delivery policy.
func (s *MultiChannelService) SetPolicy(policy PolicyConfig) error {
	normalized, err := policy.normalized()
	if err != nil {
		return err
	}
	s.policy = normalized
	return nil
}

// Регистрация отправителя
func (s *MultiChannelService) Register(sender Sender) {
	if sender == nil {
		return
	}
	s.senders[sender.Channel()] = sender
}

// Send persists one notification, then applies the configured delivery policy.
func (s *MultiChannelService) Send(ctx context.Context, msg Message) error {
	if s == nil {
		return fmt.Errorf("notification service is nil")
	}
	// Message.Channels is the rule-level selection. Global policy channels are
	// defaults only and must not override an explicit per-message selection.
	channels := msg.Channels
	if len(channels) == 0 {
		channels = s.policy.Channels
	}
	if len(channels) == 0 {
		return fmt.Errorf("no channels specified by message or notification policy")
	}

	mode := s.policy.Mode
	if mode == "" {
		mode = "fallback"
	}
	if mode != "fallback" && mode != "all" {
		return fmt.Errorf("unsupported notification policy mode %q", mode)
	}

	if s.store != nil {
		userKey := strings.TrimSpace(msg.UserKey)
		if userKey == "" {
			userKey = fmt.Sprintf("%d", msg.UserID)
		}
		var sourceEventID *string
		if value := strings.TrimSpace(msg.SourceEventID); value != "" {
			sourceEventID = &value
		}
		notification, inserted, err := s.store.Create(ctx, Notification{
			UserID: userKey, Type: msg.Type, Title: msg.Title, Body: msg.Body,
			SourceEventID: sourceEventID, CreatedAt: time.Now().UTC(), Metadata: msg.Metadata,
		})
		if err != nil {
			return fmt.Errorf("persist notification: %w", err)
		}
		// A repeated source event must not dispatch the same notification again.
		if !inserted {
			return nil
		}
		msg.NotificationID = notification.ID
	}

	var deliveryErrors []error
	delivered := 0
	for _, channel := range channels {
		sender, ok := s.senders[channel]
		if !ok {
			err := fmt.Errorf("%s: sender is not registered", channel)
			log.Printf("notification: %v", err)
			if mode == "all" {
				deliveryErrors = append(deliveryErrors, err)
			}
			continue
		}
		var attempt Delivery
		if s.store != nil {
			var err error
			attempt, err = s.store.BeginDelivery(ctx, msg.NotificationID, channel)
			if err != nil {
				return fmt.Errorf("begin %s delivery: %w", channel, err)
			}
		}
		sendErr := sender.Send(ctx, msg)
		if s.store != nil {
			attempt.Status = "sent"
			if sendErr != nil {
				attempt.Status = "failed"
				message := sendErr.Error()
				attempt.LastError = &message
			} else {
				attempt.SentAt = timePtr(time.Now().UTC())
			}
			if err := s.store.FinishDelivery(ctx, attempt); err != nil {
				return fmt.Errorf("finish %s delivery: %w", channel, err)
			}
		}
		if sendErr != nil {
			wrapped := fmt.Errorf("%s: %w", channel, sendErr)
			log.Printf("notification: channel %s failed: %v", channel, sendErr)
			deliveryErrors = append(deliveryErrors, wrapped)
			continue
		}
		delivered++
		if mode == "fallback" {
			if s.store != nil {
				if err := s.store.SuppressOtherDeliveries(ctx, msg.NotificationID, channel); err != nil {
					return fmt.Errorf("suppress fallback deliveries: %w", err)
				}
			}
			log.Printf("notification: sent via %s to recipient %s", channel, msg.UserKey)
			return nil
		}
		log.Printf("notification: sent via %s to recipient %s", channel, msg.UserKey)
	}
	if mode == "all" {
		if len(deliveryErrors) > 0 {
			return fmt.Errorf("notification delivery policy all: %w", errors.Join(deliveryErrors...))
		}
		if delivered == 0 {
			return fmt.Errorf("notification delivery policy all: no channel delivered the message")
		}
		return nil
	}
	if len(deliveryErrors) > 0 {
		return fmt.Errorf("all channels failed: %w", errors.Join(deliveryErrors...))
	}
	return fmt.Errorf("all channels failed: no registered channel delivered the message")
}

// NewRetryWorker creates a worker using the service's registered channel senders.
func (s *MultiChannelService) NewRetryWorker(workerID string) *RetryWorker {
	if s == nil {
		return NewRetryWorker(nil, nil, workerID)
	}
	worker := NewRetryWorker(s.store, s.senders, workerID)
	worker.Mode = s.policy.Mode
	return worker
}
