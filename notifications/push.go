package notifications

import (
	"context"
	"fmt"
	"strings"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"google.golang.org/api/option"
)

type messagingSender interface {
	Send(context.Context, *messaging.Message) (string, error)
}

type PushSender struct {
	client messagingSender
}

func NewPushSender(ctx context.Context, credentialsPath string) (*PushSender, error) {
	opt := option.WithCredentialsFile(credentialsPath)
	app, err := firebase.NewApp(ctx, nil, opt)
	if err != nil {
		return nil, fmt.Errorf("firebase init failed: %w", err)
	}

	client, err := app.Messaging(ctx)
	if err != nil {
		return nil, fmt.Errorf("firebase messaging init failed: %w", err)
	}

	return newPushSender(client), nil
}

// newPushSender keeps the Firebase transport behind a small interface so the
// provider contract can be tested without service-account credentials or a
// network connection.
func newPushSender(client messagingSender) *PushSender {
	return &PushSender{client: client}
}

func (p *PushSender) Channel() Channel {
	return ChannelPush
}

func (p *PushSender) Send(ctx context.Context, msg Message) error {
	if p == nil || p.client == nil {
		return fmt.Errorf("push sender is not initialized")
	}
	// Получаем push-токен пользователя.
	token, ok := msg.Metadata["push_token"].(string)
	if !ok || strings.TrimSpace(token) == "" {
		return fmt.Errorf("push_token not found in metadata")
	}

	token = strings.TrimSpace(token)
	message := &messaging.Message{
		Token: token,
		Notification: &messaging.Notification{
			Title: msg.Title,
			Body:  msg.Body,
		},
	}

	_, err := p.client.Send(ctx, message)
	if err != nil {
		return fmt.Errorf("push send failed: %w", err)
	}

	return nil
}
