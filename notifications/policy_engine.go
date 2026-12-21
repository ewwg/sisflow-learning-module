package notifications

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"text/template"
)

// PolicyEvent is a normalized event emitted by SisFlow's learning runtime.
type PolicyEvent struct {
	ID      string         `json:"id"`
	Type    string         `json:"type"`
	UserKey string         `json:"user_key,omitempty"`
	Payload map[string]any `json:"payload,omitempty"`
}

// PolicyEngine evaluates configured rules and dispatches their notifications.
type PolicyEngine struct {
	rules   []NotificationRule
	service Service
}

func NewPolicyEngine(policy PolicyConfig, service Service) (*PolicyEngine, error) {
	normalized, err := policy.normalized()
	if err != nil {
		return nil, err
	}
	return &PolicyEngine{rules: normalized.Rules, service: service}, nil
}

// Evaluate returns all messages whose event type and conditions match.
func (e *PolicyEngine) Evaluate(event PolicyEvent) ([]Message, error) {
	if e == nil {
		return nil, nil
	}
	messages := make([]Message, 0)
	for _, rule := range e.rules {
		if !rule.Enabled || !matchesEventType(rule.EventTypes, event.Type) || !matchesConditions(rule.Conditions, event.Payload) {
			continue
		}
		root := make(map[string]any, len(event.Payload)+4)
		for key, value := range event.Payload {
			root[key] = value
		}
		root["payload"] = event.Payload
		root["event_id"] = event.ID
		root["event_type"] = event.Type
		root["user_key"] = event.UserKey
		title, err := renderRuleTemplate(rule.Title, root)
		if err != nil {
			return nil, fmt.Errorf("render title for notification rule %q: %w", rule.ID, err)
		}
		body, err := renderRuleTemplate(rule.Body, root)
		if err != nil {
			return nil, fmt.Errorf("render body for notification rule %q: %w", rule.ID, err)
		}
		recipient := strings.TrimSpace(rule.RecipientKey)
		if recipient == "" {
			recipient = strings.TrimSpace(event.UserKey)
		}
		if recipient == "" {
			recipient = "local-user"
		}
		notificationType := strings.TrimSpace(rule.Type)
		if notificationType == "" {
			notificationType = "info"
		}
		sourceID := strings.TrimSpace(event.ID)
		if sourceID != "" {
			sourceID += ":" + rule.ID
		}
		messages = append(messages, Message{
			UserKey: recipient, Type: notificationType, SourceEventID: sourceID,
			Title: title, Body: body, Channels: append([]Channel(nil), rule.Channels...),
			Metadata: notificationMetadata(event, rule.ID),
		})
	}
	return messages, nil
}

// Handle evaluates and sends every matching rule. One failed rule does not
// prevent later matching rules from being dispatched.
func (e *PolicyEngine) Handle(ctx context.Context, event PolicyEvent) error {
	if e == nil {
		return nil
	}
	messages, err := e.Evaluate(event)
	if err != nil {
		return err
	}
	var failures []error
	for _, message := range messages {
		if e.service == nil {
			failures = append(failures, fmt.Errorf("notification service is nil"))
			continue
		}
		if err := e.service.Send(ctx, message); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("dispatch notification policy event %q: %w", event.ID, joinErrors(failures))
	}
	return nil
}

func notificationMetadata(event PolicyEvent, ruleID string) map[string]any {
	metadata := map[string]any{
		"event_id":   event.ID,
		"event_type": event.Type,
		"rule_id":    ruleID,
	}
	for _, key := range []string{"assignment_id", "request_id", "due_at", "target_participant_id", "resource_type", "resource_id", "execution_mode", "url"} {
		if value, ok := event.Payload[key]; ok {
			metadata[key] = value
		}
	}
	return metadata
}

func matchesEventType(allowed []string, actual string) bool {
	for _, value := range allowed {
		value = strings.TrimSpace(value)
		if value == "*" || strings.EqualFold(value, actual) {
			return true
		}
	}
	return false
}

func matchesConditions(conditions []RuleCondition, payload map[string]any) bool {
	for _, condition := range conditions {
		actual, exists := payloadValue(payload, condition.Field)
		op := strings.ToLower(strings.TrimSpace(condition.Operator))
		if op == "exists" {
			want := true
			if value, ok := condition.Value.(bool); ok {
				want = value
			} else if value, ok := condition.Value.(string); ok && strings.EqualFold(value, "false") {
				want = false
			}
			if exists != want {
				return false
			}
			continue
		}
		if !exists || !compareCondition(actual, condition.Value, op) {
			return false
		}
	}
	return true
}

func payloadValue(payload map[string]any, path string) (any, bool) {
	var current any = payload
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func compareCondition(actual, expected any, operator string) bool {
	switch operator {
	case "eq":
		return fmt.Sprint(actual) == fmt.Sprint(expected)
	case "neq":
		return fmt.Sprint(actual) != fmt.Sprint(expected)
	case "contains":
		return strings.Contains(fmt.Sprint(actual), fmt.Sprint(expected))
	case "gt", "gte", "lt", "lte":
		a, errA := strconv.ParseFloat(fmt.Sprint(actual), 64)
		b, errB := strconv.ParseFloat(fmt.Sprint(expected), 64)
		if errA != nil || errB != nil || math.IsNaN(a) || math.IsNaN(b) {
			return false
		}
		switch operator {
		case "gt":
			return a > b
		case "gte":
			return a >= b
		case "lt":
			return a < b
		default:
			return a <= b
		}
	}
	return false
}

func renderRuleTemplate(source string, data map[string]any) (string, error) {
	if source == "" {
		return "", nil
	}
	tmpl, err := template.New("notification").Option("missingkey=zero").Parse(source)
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err := tmpl.Execute(&output, data); err != nil {
		return "", err
	}
	return output.String(), nil
}

func joinErrors(errs []error) error {
	if len(errs) == 1 {
		return errs[0]
	}
	return errors.Join(errs...)
}
