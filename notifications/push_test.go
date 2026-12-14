package notifications

import (
	"context"
	"errors"
	"strings"
	"testing"

	"firebase.google.com/go/v4/messaging"
)

type fakeMessagingClient struct {
	message *messaging.Message
	ctx     context.Context
	err     error
	calls   int
}

func (f *fakeMessagingClient) Send(ctx context.Context, message *messaging.Message) (string, error) {
	f.calls++
	f.ctx = ctx
	f.message = message
	if f.err != nil {
		return "", f.err
	}
	return "projects/test/messages/message-id", nil
}

func TestPushSenderBuildsFirebaseMessage(t *testing.T) {
	client := &fakeMessagingClient{}
	sender := newPushSender(client)
	ctx := context.WithValue(context.Background(), struct{}{}, "request-context")

	err := sender.Send(ctx, Message{
		Title: "Course completed",
		Body:  "You completed the lesson",
		Metadata: map[string]interface{}{
			"push_token": "  device-token-123  ",
		},
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if client.calls != 1 {
		t.Fatalf("Firebase Send calls = %d, want 1", client.calls)
	}
	if client.ctx != ctx {
		t.Fatal("request context was not forwarded to Firebase")
	}
	if client.message == nil {
		t.Fatal("Firebase message was nil")
	}
	if client.message.Token != "device-token-123" {
		t.Fatalf("token = %q, want device-token-123", client.message.Token)
	}
	if client.message.Notification == nil {
		t.Fatal("notification payload was nil")
	}
	if client.message.Notification.Title != "Course completed" || client.message.Notification.Body != "You completed the lesson" {
		t.Fatalf("notification payload = %#v", client.message.Notification)
	}
}

func TestPushSenderRejectsMissingToken(t *testing.T) {
	sender := newPushSender(&fakeMessagingClient{})
	for name, metadata := range map[string]map[string]interface{}{
		"nil metadata": nil,
		"missing":      {},
		"wrong type":   {"push_token": 42},
		"blank":        {"push_token": "  	"},
	} {
		t.Run(name, func(t *testing.T) {
			err := sender.Send(context.Background(), Message{Metadata: metadata})
			if err == nil || !strings.Contains(err.Error(), "push_token not found") {
				t.Fatalf("Send() error = %v, want missing push token", err)
			}
		})
	}
}

func TestPushSenderPropagatesFirebaseError(t *testing.T) {
	wantErr := errors.New("FCM unavailable")
	client := &fakeMessagingClient{err: wantErr}
	sender := newPushSender(client)
	err := sender.Send(context.Background(), Message{Metadata: map[string]interface{}{"push_token": "device-token"}})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Send() error = %v, want wrapped %v", err, wantErr)
	}
}

func TestPushSenderRejectsUninitializedClient(t *testing.T) {
	var sender *PushSender
	if err := sender.Send(context.Background(), Message{}); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("Send() error = %v, want uninitialized sender error", err)
	}
	if err := newPushSender(nil).Send(context.Background(), Message{}); err == nil {
		t.Fatal("expected nil Firebase client error")
	}
}
