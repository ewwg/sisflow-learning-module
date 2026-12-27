package httpapi

import (
	"context"
	"testing"

	"github.com/sisflow/learning-module/internal/ai"
)

type recordingUserOperationAuthorizer struct {
	calls      []string
	denyTarget string
}

func (a *recordingUserOperationAuthorizer) AuthorizeUserOperation(_ context.Context, operation, resourceType, resourceID string) (ai.UserOperationAuthorizationDecision, error) {
	a.calls = append(a.calls, operation+":"+resourceType+":"+resourceID)
	if a.denyTarget == resourceType+":"+resourceID {
		return ai.UserOperationAuthorizationDecision{Outcome: "not_allowed", Rationale: "test denial"}, nil
	}
	return ai.UserOperationAuthorizationDecision{Outcome: "allowed", Rationale: "test allow"}, nil
}

func TestRoleSwitchAuthorizationChecksTargetRoleAndConversation(t *testing.T) {
	authorizer := &recordingUserOperationAuthorizer{}
	handler := &AIChatHandler{UserOperationAuthorizer: authorizer}
	conversation := ai.Conversation{ID: "conversation-123", Role: "curator"}

	allowed, err := handler.authorizeConversationOperationForRole(context.Background(), "conversation.message.send", conversation, "trainer")
	if err != nil || !allowed {
		t.Fatalf("role switch authorization: allowed=%t err=%v", allowed, err)
	}
	want := []string{
		"conversation.message.send:ai_role:trainer",
		"conversation.message.send:conversation:conversation-123",
	}
	if len(authorizer.calls) != len(want) {
		t.Fatalf("authorization calls=%v want=%v", authorizer.calls, want)
	}
	for i := range want {
		if authorizer.calls[i] != want[i] {
			t.Fatalf("authorization calls=%v want=%v", authorizer.calls, want)
		}
	}
}

func TestRoleSwitchAuthorizationRejectsConversationSpecificConstraint(t *testing.T) {
	authorizer := &recordingUserOperationAuthorizer{denyTarget: "conversation:conversation-123"}
	handler := &AIChatHandler{UserOperationAuthorizer: authorizer}
	conversation := ai.Conversation{ID: "conversation-123", Role: "curator"}

	allowed, err := handler.authorizeConversationOperationForRole(context.Background(), "conversation.access.request", conversation, "trainer")
	if err != nil {
		t.Fatalf("role switch authorization returned error: %v", err)
	}
	if allowed {
		t.Fatal("conversation-specific denial must block switching to an otherwise allowed AI role")
	}
	if len(authorizer.calls) != 2 || authorizer.calls[1] != "conversation.access.request:conversation:conversation-123" {
		t.Fatalf("conversation target was not checked after target role: %v", authorizer.calls)
	}
}
