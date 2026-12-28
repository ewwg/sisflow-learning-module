package policy

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// AuthorizationRequest is the canonical, server-resolved input to a policy
// decision. Identity and resource attributes are supplied by trusted callers;
// callers must not populate them from model-generated text or tool arguments.
type AuthorizationRequest struct {
	DecisionTypeID string
	Operation      string
	Scope          string
	Subject        AuthorizationSubject
	Resource       AuthorizationResource
	Facts          map[string]any
	// trustedFacts is populated only by AuthorizationService after registered
	// server-side fact providers have resolved their values. It is deliberately
	// unexported so external callers cannot inject server-resolved facts.
	trustedFacts map[string]any
}

type AuthorizationSubject struct {
	Kind       string
	ID         string
	Attributes map[string]any
}

type AuthorizationResource struct {
	Type       string
	ID         string
	TargetID   string
	Attributes map[string]any
}

// AuthorizationDecision is deliberately separate from the legacy conversation
// Decision type. It is the stable result contract for all authorization domains.
type AuthorizationDecision struct {
	Outcome        string   `json:"outcome"`
	DecisionTypeID string   `json:"decision_type_id"`
	RuleSetID      string   `json:"rule_set_id,omitempty"`
	RuleSetVersion int      `json:"rule_set_version,omitempty"`
	MatchedRuleIDs []string `json:"matched_rule_ids"`
	MissingContext []string `json:"missing_context"`
	Rationale      string   `json:"rationale"`
}

const (
	AuthorizationAllowed       = "allowed"
	AuthorizationNotAllowed    = "not_allowed"
	AuthorizationIndeterminate = "indeterminate"
)

// AuthorizationEngine evaluates any validated normalized RuleSet. It has no
// database dependency; loading/pinning RuleSets and auditing decisions remain
// responsibilities of the Registry/runtime adapter.
type AuthorizationEngine struct{}

// Evaluate applies three-valued rule matching with deny-overrides semantics:
//   - any matching not_allowed rule denies;
//   - an allow is granted only when no deny rule is unresolved;
//   - missing facts that could change the result produce indeterminate;
//   - no matching allow produces not_allowed (default deny).
//
// Rules are evaluated in Registry order (priority DESC, rule_order ASC,
// rule_id ASC). Ordering determines the reported rationale, not whether a
// matching denial can be overridden by an allow.
func (AuthorizationEngine) Evaluate(req AuthorizationRequest, ruleSet RuleSet) (AuthorizationDecision, error) {
	decision := AuthorizationDecision{
		Outcome:        AuthorizationIndeterminate,
		DecisionTypeID: strings.TrimSpace(req.DecisionTypeID),
		RuleSetID:      ruleSet.RuleSetID,
		RuleSetVersion: ruleSet.Version,
		MatchedRuleIDs: []string{},
		MissingContext: []string{},
		Rationale:      "Недостаточно подтверждённых данных для решения.",
	}
	if err := validateAuthorizationRequest(req); err != nil {
		return decision, err
	}
	if err := validateAuthorizationRuleSet(ruleSet); err != nil {
		return decision, err
	}
	if req.DecisionTypeID != ruleSet.DecisionTypeID {
		return decision, fmt.Errorf("decision type mismatch: request %q, Rule Set %q", req.DecisionTypeID, ruleSet.DecisionTypeID)
	}
	if req.Scope != ruleSet.Scope {
		return decision, fmt.Errorf("scope mismatch: request %q, Rule Set %q", req.Scope, ruleSet.Scope)
	}

	facts, err := authorizationFacts(req)
	if err != nil {
		return decision, err
	}

	var (
		matchedAllow []Rule
		matchedDeny  []Rule
		unknownAllow bool
		unknownDeny  bool
		missing      = map[string]struct{}{}
	)
	orderedRules := append([]Rule(nil), ruleSet.Rules...)
	sort.SliceStable(orderedRules, func(i, j int) bool {
		if orderedRules[i].Priority != orderedRules[j].Priority {
			return orderedRules[i].Priority > orderedRules[j].Priority
		}
		if orderedRules[i].Order != orderedRules[j].Order {
			return orderedRules[i].Order < orderedRules[j].Order
		}
		return orderedRules[i].ID < orderedRules[j].ID
	})
	for _, rule := range orderedRules {
		matched, unresolved := matchAuthorizationConditions(rule.When, facts)
		for _, key := range unresolved {
			missing[key] = struct{}{}
		}
		if matched {
			switch rule.Effect {
			case AuthorizationAllowed:
				matchedAllow = append(matchedAllow, rule)
			case AuthorizationNotAllowed:
				matchedDeny = append(matchedDeny, rule)
			}
			continue
		}
		if len(unresolved) > 0 {
			switch rule.Effect {
			case AuthorizationNotAllowed:
				unknownDeny = true
			case AuthorizationAllowed:
				unknownAllow = true
			}
		}
	}

	for key := range missing {
		decision.MissingContext = append(decision.MissingContext, key)
	}
	sort.Strings(decision.MissingContext)

	switch {
	case len(matchedDeny) > 0:
		decision.Outcome = AuthorizationNotAllowed
		decision.MatchedRuleIDs = ruleIDs(matchedDeny)
		decision.Rationale = matchedDeny[0].Rationale
	case unknownDeny:
		decision.Outcome = AuthorizationIndeterminate
		decision.MatchedRuleIDs = ruleIDs(matchedAllow)
		decision.Rationale = "Нельзя подтвердить отсутствие запрещающего правила: отсутствуют необходимые факты."
	case len(matchedAllow) > 0:
		decision.Outcome = AuthorizationAllowed
		decision.MatchedRuleIDs = ruleIDs(matchedAllow)
		decision.Rationale = matchedAllow[0].Rationale
	case unknownAllow:
		decision.Outcome = AuthorizationIndeterminate
		decision.Rationale = "Нельзя подтвердить применимость разрешающего правила: отсутствуют необходимые факты."
	default:
		decision.Outcome = AuthorizationNotAllowed
		decision.Rationale = "Ни одно разрешающее правило не совпало; действует запрет по умолчанию."
	}
	return decision, nil
}

func validateAuthorizationRequest(req AuthorizationRequest) error {
	required := map[string]string{
		"decision_type_id": req.DecisionTypeID,
		"operation":        req.Operation,
		"scope":            req.Scope,
		"subject.kind":     req.Subject.Kind,
		"subject.id":       req.Subject.ID,
		"resource.type":    req.Resource.Type,
		"resource.id":      req.Resource.ID,
	}
	for field, value := range required {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("authorization request: %s is required", field)
		}
	}
	for key := range req.Facts {
		if key == "" || key != strings.TrimSpace(key) {
			return fmt.Errorf("authorization request contains an empty or malformed fact key")
		}
		if isServerResolvedAuthorizationFact(key) {
			return fmt.Errorf("authorization fact %q is server-resolved and cannot be overridden", key)
		}
	}
	for key := range req.trustedFacts {
		if key == "" || key != strings.TrimSpace(key) || !isServerResolvedAuthorizationFact(key) {
			return fmt.Errorf("trusted authorization fact %q is not a valid server-resolved fact", key)
		}
	}
	return nil
}

func isServerResolvedAuthorizationFact(key string) bool {
	return key == "scope" || strings.HasPrefix(key, "subject.") ||
		strings.HasPrefix(key, "operation.") || strings.HasPrefix(key, "resource.") ||
		strings.HasPrefix(key, "access_control.") || strings.HasPrefix(key, "resident.") ||
		strings.HasPrefix(key, "representative.") || strings.HasPrefix(key, "access.") ||
		strings.HasPrefix(key, "procedures.") || strings.HasPrefix(key, "conversation.")
}

func validateAuthorizationRuleSet(ruleSet RuleSet) error {
	if strings.TrimSpace(ruleSet.RuleSetID) == "" || ruleSet.Version < 1 ||
		strings.TrimSpace(ruleSet.DecisionTypeID) == "" || strings.TrimSpace(ruleSet.Scope) == "" {
		return fmt.Errorf("authorization Rule Set metadata is incomplete")
	}
	outcomes := map[string]bool{}
	for _, outcome := range ruleSet.Outcomes {
		outcomes[outcome] = true
	}
	for _, required := range []string{AuthorizationAllowed, AuthorizationNotAllowed, AuthorizationIndeterminate} {
		if !outcomes[required] {
			return fmt.Errorf("authorization Rule Set does not declare outcome %q", required)
		}
	}
	if len(ruleSet.Rules) == 0 {
		return fmt.Errorf("authorization Rule Set contains no rules")
	}
	seen := map[string]bool{}
	for _, rule := range ruleSet.Rules {
		if strings.TrimSpace(rule.ID) == "" || seen[rule.ID] {
			return fmt.Errorf("authorization Rule Set contains an empty or duplicate rule id %q", rule.ID)
		}
		seen[rule.ID] = true
		if rule.Effect != AuthorizationAllowed && rule.Effect != AuthorizationNotAllowed {
			return fmt.Errorf("rule %q has unsupported authorization effect %q", rule.ID, rule.Effect)
		}
		if len(rule.When) == 0 {
			return fmt.Errorf("rule %q has no conditions", rule.ID)
		}
		for _, condition := range rule.When {
			if strings.TrimSpace(condition.Path) == "" {
				return fmt.Errorf("rule %q contains an empty condition path", rule.ID)
			}
			switch condition.Operator {
			case "equals", "not_equals", "exists":
			default:
				return fmt.Errorf("rule %q uses unsupported operator %q", rule.ID, condition.Operator)
			}
		}
	}
	return nil
}

// matchAuthorizationConditions distinguishes false from unknown. A rule is
// unresolved only when all known conditions match but at least one fact is
// absent; a known mismatch makes the whole conjunction false.
func matchAuthorizationConditions(conditions []Condition, facts map[string]any) (bool, []string) {
	missing := make([]string, 0)
	for _, condition := range conditions {
		value, exists := facts[condition.Path]
		if !exists {
			missing = append(missing, condition.Path)
			continue
		}
		switch condition.Operator {
		case "equals":
			if !reflect.DeepEqual(value, condition.Value) {
				return false, nil
			}
		case "not_equals":
			if reflect.DeepEqual(value, condition.Value) {
				return false, nil
			}
		case "exists":
			// Presence, including an explicit false or null, is confirmed.
		}
	}
	if len(missing) > 0 {
		return false, missing
	}
	return true, nil
}

func ruleIDs(rules []Rule) []string {
	ids := make([]string, 0, len(rules))
	for _, rule := range rules {
		ids = append(ids, rule.ID)
	}
	return ids
}
