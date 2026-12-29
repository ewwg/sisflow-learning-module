package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGovernanceHandlerTrustedActorIDFailsClosed(t *testing.T) {
	h := &GovernanceHandler{}
	if got := h.trustedActorID(); got != "" {
		t.Fatalf("default trusted actor=%q, want empty", got)
	}
	h.ActorID = "  owner  "
	if got := h.trustedActorID(); got != "owner" {
		t.Fatalf("normalized trusted actor=%q, want owner", got)
	}
}

func TestGovernanceHandlerMutationsRequireTrustedActor(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{name: "process creation", path: "/api/v1/governance/processes"},
		{name: "directive creation", path: "/api/v1/governance/directives"},
		{name: "assignment creation", path: "/api/v1/governance/assignments"},
		{name: "process advance", path: "/api/v1/governance/processes/test-process/advance"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, nil)
			res := httptest.NewRecorder()
			(&GovernanceHandler{}).ServeHTTP(res, req)
			if res.Code != http.StatusForbidden {
				t.Fatalf("status=%d, want %d; body=%s", res.Code, http.StatusForbidden, res.Body.String())
			}
		})
	}
}
