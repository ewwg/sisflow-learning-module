package notifications

import (
	"fmt"
	"strings"
)

// PolicyConfig controls channel selection and delivery semantics.
// Mode "fallback" stops after the first successful channel; "all" attempts
// every configured channel. An empty Channels list preserves Message.Channels.
type PolicyConfig struct {
	Mode     string             `json:"mode"`
	Channels []Channel          `json:"channels,omitempty"`
	Rules    []NotificationRule `json:"rules,omitempty"`
}

// NotificationRule maps one or more runtime event types to a notification.
type NotificationRule struct {
	ID           string          `json:"id"`
	Enabled      bool            `json:"enabled"`
	EventTypes   []string        `json:"event_types"`
	RecipientKey string          `json:"recipient_key,omitempty"`
	Type         string          `json:"type,omitempty"`
	Title        string          `json:"title"`
	Body         string          `json:"body,omitempty"`
	Channels     []Channel       `json:"channels,omitempty"`
	Conditions   []RuleCondition `json:"conditions,omitempty"`
}

// RuleCondition compares a dot-separated field path in the event payload.
type RuleCondition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    any    `json:"value,omitempty"`
}

func (p PolicyConfig) normalized() (PolicyConfig, error) {
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	if mode == "" {
		mode = "fallback"
	}
	if mode != "fallback" && mode != "all" {
		return PolicyConfig{}, fmt.Errorf("notification policy mode must be fallback or all, got %q", p.Mode)
	}
	p.Mode = mode
	for i, channel := range p.Channels {
		if strings.TrimSpace(string(channel)) == "" {
			return PolicyConfig{}, fmt.Errorf("notification policy channel at index %d is empty", i)
		}
	}
	seen := make(map[string]struct{}, len(p.Rules))
	for i, rule := range p.Rules {
		id := strings.TrimSpace(rule.ID)
		if id == "" {
			return PolicyConfig{}, fmt.Errorf("notification policy rule at index %d has empty id", i)
		}
		if _, ok := seen[id]; ok {
			return PolicyConfig{}, fmt.Errorf("duplicate notification policy rule id %q", id)
		}
		seen[id] = struct{}{}
		if !rule.Enabled {
			continue
		}
		if len(rule.EventTypes) == 0 {
			return PolicyConfig{}, fmt.Errorf("notification policy rule %q has no event_types", id)
		}
		if strings.TrimSpace(rule.Title) == "" {
			return PolicyConfig{}, fmt.Errorf("notification policy rule %q has empty title", id)
		}
		if len(p.Channels) == 0 && len(rule.Channels) == 0 {
			return PolicyConfig{}, fmt.Errorf("notification policy rule %q has no channels and policy.channels is empty", id)
		}
		for j, condition := range rule.Conditions {
			if strings.TrimSpace(condition.Field) == "" {
				return PolicyConfig{}, fmt.Errorf("notification policy rule %q condition %d has empty field", id, j)
			}
			op := strings.ToLower(strings.TrimSpace(condition.Operator))
			switch op {
			case "exists", "eq", "neq", "contains", "gt", "gte", "lt", "lte":
			default:
				return PolicyConfig{}, fmt.Errorf("notification policy rule %q condition %d has unsupported operator %q", id, j, condition.Operator)
			}
			if op != "exists" && condition.Value == nil {
				return PolicyConfig{}, fmt.Errorf("notification policy rule %q condition %d requires value", id, j)
			}
		}
	}
	return p, nil
}
