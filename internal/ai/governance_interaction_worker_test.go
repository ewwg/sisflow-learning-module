package ai

import (
	"context"
	"testing"
	"time"
)

func TestInteractionResource(t *testing.T) {
	if got := interactionResource(""); got != "interaction.*" {
		t.Fatalf("interactionResource(empty) = %q", got)
	}
	if got := interactionResource("process-123"); got != "process.process-123" {
		t.Fatalf("interactionResource(process) = %q", got)
	}
}

func TestGovernanceInteractionDepthContext(t *testing.T) {
	ctx := WithGovernanceInteractionDepth(context.Background(), 2)
	got, ok := ctx.Value(governanceInteractionDepthContextKey{}).(int)
	if !ok || got != 2 {
		t.Fatalf("interaction depth = %d, present=%t; want 2", got, ok)
	}
}

func TestWithGovernanceParticipantUsesExactParticipantID(t *testing.T) {
	ctx := WithGovernanceParticipant(context.Background(), "participant-custom-17")
	got, ok := ctx.Value(governanceParticipantContextKey{}).(string)
	if !ok || got != "participant-custom-17" {
		t.Fatalf("participant id = %q, present=%t; want exact Organization participant ID", got, ok)
	}
}

func TestWithGovernanceExecutionProcessPinsProcessID(t *testing.T) {
	ctx := WithGovernanceExecutionProcess(context.Background(), "process-338")
	got, ok := ctx.Value(governanceExecutionProcessContextKey{}).(string)
	if !ok || got != "process-338" {
		t.Fatalf("process id = %q, present=%t; want pinned process ID", got, ok)
	}
}

func TestGovernanceInteractionRetryDelay(t *testing.T) {
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{1, 10 * time.Second},
		{2, 20 * time.Second},
		{3, 40 * time.Second},
		{4, 80 * time.Second},
		{5, 160 * time.Second},
		{6, 320 * time.Second},
		{7, 640 * time.Second},
		{8, 15 * time.Minute},
		{9, 15 * time.Minute},
	}
	for _, tt := range tests {
		if got := governanceInteractionRetryDelay(tt.attempt); got != tt.want {
			t.Errorf("attempt %d: retry delay = %s, want %s", tt.attempt, got, tt.want)
		}
	}
}

func TestWithGovernanceExecutionConversationBindsConversationID(t *testing.T) {
	ctx := WithGovernanceExecutionConversation(context.Background(), " conversation-123 ")
	got, ok := ctx.Value(governanceExecutionConversationContextKey{}).(string)
	if !ok || got != "conversation-123" {
		t.Fatalf("conversation id = %q, present=%t; want trimmed conversation ID", got, ok)
	}
}

func TestWithGovernanceExecutionMessageBindsPersistedMessageID(t *testing.T) {
	ctx := WithGovernanceExecutionMessage(context.Background(), 817)
	got, ok := ctx.Value(governanceExecutionMessageContextKey{}).(int64)
	if !ok || got != 817 {
		t.Fatalf("message id = %d, present=%t; want persisted user message ID", got, ok)
	}
}
