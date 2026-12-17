package notifications

import (
	"context"
	"errors"
	"testing"
)

type policyTestService struct {
	messages []Message
	failOn   string
}

func (s *policyTestService) Send(_ context.Context, message Message) error {
	s.messages = append(s.messages, message)
	if message.Title == s.failOn {
		return errors.New("send failed")
	}
	return nil
}

func TestPolicyEngineEvaluateRendersMatchingRule(t *testing.T) {
	service := &policyTestService{}
	engine, err := NewPolicyEngine(PolicyConfig{Rules: []NotificationRule{{
		ID: "high-score", Enabled: true, EventTypes: []string{"attempt_completed"},
		Conditions: []RuleCondition{{Field: "score", Operator: "gte", Value: 90}},
		Title:      "Result: {{.score}}", Body: "Course {{.course_id}}", Channels: []Channel{ChannelInApp},
	}}}, service)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := engine.Evaluate(PolicyEvent{ID: "evt-1", Type: "attempt_completed", UserKey: "learner-1", Payload: map[string]any{"score": 92.0, "course_id": "course-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	if messages[0].Title != "Result: 92" || messages[0].Body != "Course course-a" {
		t.Fatalf("unexpected rendered message: %#v", messages[0])
	}
	if messages[0].SourceEventID != "evt-1:high-score" || messages[0].UserKey != "learner-1" {
		t.Fatalf("unexpected identity: %#v", messages[0])
	}
}

func TestPolicyEngineSkipsNonMatchingEventsAndConditions(t *testing.T) {
	engine, err := NewPolicyEngine(PolicyConfig{Rules: []NotificationRule{{ID: "r", Enabled: true, EventTypes: []string{"attempt_completed"}, Conditions: []RuleCondition{{Field: "passed", Operator: "eq", Value: true}}, Title: "Done", Channels: []Channel{ChannelInApp}}}}, &policyTestService{})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []PolicyEvent{{Type: "hint_used", Payload: map[string]any{"passed": true}}, {Type: "attempt_completed", Payload: map[string]any{"passed": false}}} {
		messages, err := engine.Evaluate(event)
		if err != nil {
			t.Fatal(err)
		}
		if len(messages) != 0 {
			t.Fatalf("unexpected messages for event %#v", event)
		}
	}
}

func TestPolicyEngineWildcardAndNestedCondition(t *testing.T) {
	engine, err := NewPolicyEngine(PolicyConfig{Rules: []NotificationRule{{ID: "r", Enabled: true, EventTypes: []string{"*"}, Conditions: []RuleCondition{{Field: "result.score", Operator: "gt", Value: 4}}, Title: "Matched", Channels: []Channel{ChannelInApp}}}}, &policyTestService{})
	if err != nil {
		t.Fatal(err)
	}
	messages, err := engine.Evaluate(PolicyEvent{Type: "anything", Payload: map[string]any{"result": map[string]any{"score": 5}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
}

func TestPolicyConfigRejectsInvalidRules(t *testing.T) {
	cases := []PolicyConfig{
		{Rules: []NotificationRule{{ID: "", Enabled: true, EventTypes: []string{"*"}, Title: "x"}}},
		{Rules: []NotificationRule{{ID: "r", Enabled: true, Title: "x"}}},
		{Rules: []NotificationRule{{ID: "r", Enabled: true, EventTypes: []string{"*"}}}},
		{Rules: []NotificationRule{{ID: "r", Enabled: true, EventTypes: []string{"*"}, Title: "x", Channels: []Channel{ChannelInApp}, Conditions: []RuleCondition{{Field: "x", Operator: "bad", Value: 1}}}}},
	}
	for i, policy := range cases {
		if _, err := policy.normalized(); err == nil {
			t.Errorf("case %d: expected validation error", i)
		}
	}
}

func TestPolicyEngineContinuesAfterRuleDispatchFailure(t *testing.T) {
	service := &policyTestService{failOn: "First"}
	engine, err := NewPolicyEngine(PolicyConfig{Rules: []NotificationRule{
		{ID: "one", Enabled: true, EventTypes: []string{"*"}, Title: "First", Channels: []Channel{ChannelInApp}},
		{ID: "two", Enabled: true, EventTypes: []string{"*"}, Title: "Second", Channels: []Channel{ChannelInApp}},
	}}, service)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Handle(context.Background(), PolicyEvent{ID: "e", Type: "x"}); err == nil {
		t.Fatal("expected dispatch error")
	}
	if len(service.messages) != 2 {
		t.Fatalf("sent %d messages, want 2", len(service.messages))
	}
}

func TestPolicyEnginePreservesAssignmentResourceMetadata(t *testing.T) {
	engine, err := NewPolicyEngine(PolicyConfig{Rules: []NotificationRule{{
		ID: "user-assignment", Enabled: true, EventTypes: []string{EventGovernanceUserAssignmentCreated},
		Conditions: []RuleCondition{{Field: "assignee_type", Operator: "eq", Value: "user"}},
		Title:      "Новое назначение", Channels: []Channel{ChannelInApp},
	}}}, &policyTestService{})
	if err != nil {
		t.Fatal(err)
	}
	messages, err := engine.Evaluate(GovernanceUserAssignmentCreatedEvent(
		"governance-assignment-created:a-1", "a-1", "Беседа", "Инструкции", "user_dialogue"))
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	if messages[0].Metadata["assignment_id"] != "a-1" ||
		messages[0].Metadata["resource_type"] != "governance_assignment" ||
		messages[0].Metadata["resource_id"] != "a-1" || messages[0].Metadata["url"] != "/assignments?assignment_id=a-1" {
		t.Fatalf("assignment routing metadata missing: %#v", messages[0].Metadata)
	}
}
