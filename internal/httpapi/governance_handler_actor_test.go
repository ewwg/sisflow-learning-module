package httpapi

import "testing"

func TestGovernanceHandlerTrustedActorID(t *testing.T) {
	h := &GovernanceHandler{}
	if got := h.trustedActorID(); got != "local-user" {
		t.Fatalf("default trusted actor=%q, want local-user", got)
	}
	h.ActorID = "  local-user  "
	if got := h.trustedActorID(); got != "local-user" {
		t.Fatalf("normalized trusted actor=%q, want local-user", got)
	}
}
