package notifications

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type InAppSender struct{ db *sql.DB }

func NewInAppSender(db *sql.DB) *InAppSender { return &InAppSender{db: db} }
func (i *InAppSender) Channel() Channel      { return ChannelInApp }

func (i *InAppSender) Send(ctx context.Context, msg Message) error {
	// When called by MultiChannelService, persistence and delivery state are
	// owned by the service; In-App itself needs no external transport.
	if msg.NotificationID > 0 {
		return nil
	}
	if i == nil || i.db == nil {
		return fmt.Errorf("inapp save failed: database is nil")
	}
	userID := strings.TrimSpace(msg.UserKey)
	if userID == "" {
		userID = strconv.FormatInt(msg.UserID, 10)
	}
	var sourceEventID *string
	if value := strings.TrimSpace(msg.SourceEventID); value != "" {
		sourceEventID = &value
	}
	store := NewStore(i.db)
	notification, _, err := store.Create(ctx, Notification{
		UserID: userID, Type: msg.Type, Title: msg.Title, Body: msg.Body,
		SourceEventID: sourceEventID, CreatedAt: time.Now().UTC(), Metadata: msg.Metadata,
	})
	if err != nil {
		return fmt.Errorf("inapp save failed: %w", err)
	}
	_, err = store.UpsertDelivery(ctx, Delivery{
		NotificationID: notification.ID, Channel: ChannelInApp,
		Status: "sent", AttemptCount: 1, SentAt: timePtr(time.Now().UTC()),
	})
	if err != nil {
		return fmt.Errorf("inapp delivery record failed: %w", err)
	}
	return nil
}

func timePtr(value time.Time) *time.Time { return &value }
