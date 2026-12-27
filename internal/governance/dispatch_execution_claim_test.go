package governance

import (
	"testing"
	"time"
)

func TestValidateDispatchExecutionClaim(t *testing.T) {
	started := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	valid := Assignment{
		ID: "assignment-1", AssignedTo: "trainer-agent",
		ExecutionID: "execution-1", DispatchStatus: "processing", StartedAt: &started,
	}
	claim := dispatchClaim{
		AssignmentID: "assignment-1", ParticipantID: "trainer-agent",
		ExecutionID: "execution-1",
	}
	if err := validateDispatchExecutionClaim(valid, claim); err != nil {
		t.Fatalf("valid claim rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*Assignment, *dispatchClaim)
	}{
		{"different assignment", func(a *Assignment, c *dispatchClaim) { c.AssignmentID = "assignment-2" }},
		{"different participant", func(a *Assignment, c *dispatchClaim) { c.ParticipantID = "other-agent" }},
		{"stale execution cycle", func(a *Assignment, c *dispatchClaim) { c.ExecutionID = "old-execution" }},
		{"dispatch not processing", func(a *Assignment, c *dispatchClaim) { a.DispatchStatus = "awaiting_review" }},
		{"not started", func(a *Assignment, c *dispatchClaim) { a.StartedAt = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, c := valid, claim
			tc.mutate(&a, &c)
			if err := validateDispatchExecutionClaim(a, c); err == nil {
				t.Fatal("expected invalid dispatch claim to be rejected")
			}
		})
	}
}
