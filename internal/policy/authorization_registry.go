package policy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// AuthorizationRuleRelation is a version-pinned relation between two rules.
// The source/target direction is intentional and is part of the execution
// contract documented below.
type AuthorizationRuleRelation struct {
	SourceRuleID string          `json:"source_rule_id"`
	TargetRuleID string          `json:"target_rule_id"`
	RelationType string          `json:"relation_type"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
}

// AuthorizationRuleSet is the complete normalized Registry projection used by
// the generic authorization evaluator. It is loaded by exact version, never by
// an implicit "latest" lookup.
type AuthorizationRuleSet struct {
	RuleSet   RuleSet
	Relations []AuthorizationRuleRelation
}

// LoadAuthorizationRuleSet loads one exact immutable Rule Set version and its
// normalized rules and relations. Its parent policy document may be published
// or retired: a retired document remains valid for processes pinned to it.
// Rule relations are fetched separately: repeating one aggregated
// relation JSON value on every rule row causes a multiplicative result payload
// for dense relation graphs (e.g. pairwise overrides).
func (e *Engine) LoadAuthorizationRuleSet(ctx context.Context, ruleSetID string, version int) (AuthorizationRuleSet, error) {
	if e == nil || e.DB == nil {
		return AuthorizationRuleSet{}, errors.New("policy registry database unavailable")
	}
	ruleSetID = strings.TrimSpace(ruleSetID)
	if ruleSetID == "" || version < 1 {
		return AuthorizationRuleSet{}, errors.New("a Rule Set id and positive pinned version are required")
	}

	rows, err := e.DB.QueryContext(ctx, `
		SELECT
			rs.rule_set_id,
			rs.version,
			rs.policy_id,
			rs.policy_version,
			rs.decision_type_id,
			rs.scope,
			dt.outcomes,
			r.rule_id,
			r.effect,
			r.priority,
			r.rule_order,
			r.conditions,
			r.rationale
		FROM public.policy_registry_rule_sets rs
		JOIN public.policy_registry_documents d
		  ON d.policy_id = rs.policy_id
		 AND d.version = rs.policy_version
		 AND d.status IN ('published','retired')
		JOIN public.policy_registry_decision_types dt
		  ON dt.decision_type_id = rs.decision_type_id
		LEFT JOIN public.policy_registry_rules r
		  ON r.rule_set_id = rs.rule_set_id
		 AND r.rule_set_version = rs.version
		WHERE rs.rule_set_id = $1
		  AND rs.version = $2
		ORDER BY r.priority DESC, r.rule_order ASC, r.rule_id ASC
	`, ruleSetID, version)
	if err != nil {
		return AuthorizationRuleSet{}, fmt.Errorf("load published Rule Set %s v%d: %w", ruleSetID, version, err)
	}

	var out AuthorizationRuleSet
	initialized := false
	for rows.Next() {
		var (
			rowRuleSetID, policyID, decisionTypeID, scope string
			ruleID, effect, rationale                     sql.NullString
			priority, order                               sql.NullInt64
			outcomesRaw, conditionsRaw                    []byte
			ruleSetVersion, policyVersion                 int
		)
		if err := rows.Scan(
			&rowRuleSetID, &ruleSetVersion, &policyID, &policyVersion,
			&decisionTypeID, &scope, &outcomesRaw,
			&ruleID, &effect, &priority, &order, &conditionsRaw,
			&rationale,
		); err != nil {
			rows.Close()
			return AuthorizationRuleSet{}, fmt.Errorf("scan normalized Rule Set %s v%d: %w", ruleSetID, version, err)
		}
		if !initialized {
			out.RuleSet = RuleSet{
				RuleSetID: rowRuleSetID, Version: ruleSetVersion,
				PolicyID: policyID, PolicyVersion: policyVersion,
				DecisionTypeID: decisionTypeID, Scope: scope,
				Rules: make([]Rule, 0),
			}
			if err := json.Unmarshal(outcomesRaw, &out.RuleSet.Outcomes); err != nil {
				rows.Close()
				return AuthorizationRuleSet{}, fmt.Errorf("decode outcomes for Rule Set %s v%d: %w", ruleSetID, version, err)
			}
			initialized = true
		} else if rowRuleSetID != out.RuleSet.RuleSetID || ruleSetVersion != out.RuleSet.Version ||
			policyID != out.RuleSet.PolicyID || policyVersion != out.RuleSet.PolicyVersion ||
			decisionTypeID != out.RuleSet.DecisionTypeID || scope != out.RuleSet.Scope {
			rows.Close()
			return AuthorizationRuleSet{}, errors.New("normalized Rule Set query returned inconsistent metadata")
		}
		if !ruleID.Valid {
			continue
		}
		if !effect.Valid || !priority.Valid || !order.Valid || !rationale.Valid {
			rows.Close()
			return AuthorizationRuleSet{}, fmt.Errorf("normalized rule %s has incomplete fields", ruleID.String)
		}
		normalizedEffect, normalizeErr := normalizeLegacyRegistryEffect(rowRuleSetID, ruleSetVersion, ruleID.String, effect.String)
		if normalizeErr != nil {
			rows.Close()
			return AuthorizationRuleSet{}, normalizeErr
		}
		var conditions []Condition
		if err := json.Unmarshal(conditionsRaw, &conditions); err != nil {
			rows.Close()
			return AuthorizationRuleSet{}, fmt.Errorf("decode conditions for rule %s: %w", ruleID.String, err)
		}
		out.RuleSet.Rules = append(out.RuleSet.Rules, Rule{
			ID: ruleID.String, Effect: normalizedEffect, Priority: int(priority.Int64),
			Order: int(order.Int64), When: conditions, Rationale: rationale.String,
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return AuthorizationRuleSet{}, fmt.Errorf("iterate normalized Rule Set %s v%d: %w", ruleSetID, version, err)
	}
	if err := rows.Close(); err != nil {
		return AuthorizationRuleSet{}, fmt.Errorf("close normalized Rule Set rows %s v%d: %w", ruleSetID, version, err)
	}
	if !initialized {
		return AuthorizationRuleSet{}, fmt.Errorf("published Rule Set %s v%d not found", ruleSetID, version)
	}

	// Load the relation set exactly once. The relation table primary key starts
	// with (rule_set_id, rule_set_version), so this is a bounded indexed lookup.
	relationRows, err := e.DB.QueryContext(ctx, `
		SELECT source_rule_id, target_rule_id, relation_type, metadata
		FROM public.policy_registry_rule_relations
		WHERE rule_set_id = $1 AND rule_set_version = $2
		ORDER BY source_rule_id, target_rule_id, relation_type
	`, ruleSetID, version)
	if err != nil {
		return AuthorizationRuleSet{}, fmt.Errorf("load normalized Rule Set relations %s v%d: %w", ruleSetID, version, err)
	}
	out.Relations = make([]AuthorizationRuleRelation, 0)
	for relationRows.Next() {
		var relation AuthorizationRuleRelation
		if err := relationRows.Scan(
			&relation.SourceRuleID, &relation.TargetRuleID,
			&relation.RelationType, &relation.Metadata,
		); err != nil {
			relationRows.Close()
			return AuthorizationRuleSet{}, fmt.Errorf("scan normalized Rule Set relations %s v%d: %w", ruleSetID, version, err)
		}
		out.Relations = append(out.Relations, relation)
	}
	if err := relationRows.Err(); err != nil {
		relationRows.Close()
		return AuthorizationRuleSet{}, fmt.Errorf("iterate normalized Rule Set relations %s v%d: %w", ruleSetID, version, err)
	}
	if err := relationRows.Close(); err != nil {
		return AuthorizationRuleSet{}, fmt.Errorf("close normalized Rule Set relations %s v%d: %w", ruleSetID, version, err)
	}

	if err := validateAuthorizationRuleSet(out.RuleSet); err != nil {
		return AuthorizationRuleSet{}, fmt.Errorf("invalid published Rule Set %s v%d: %w", ruleSetID, version, err)
	}
	if err := validateAuthorizationRelations(out); err != nil {
		return AuthorizationRuleSet{}, fmt.Errorf("invalid relations in Rule Set %s v%d: %w", ruleSetID, version, err)
	}
	return out, nil
}

// normalizeLegacyRegistryEffect is a narrowly-scoped read-time compatibility
// adapter for the first deadline-worker migration. That migration published
// exactly one source-graph "allow" effect verbatim into Registry v6. Published
// rows and historical pins remain untouched; only this known row is projected
// into the Authorization Engine vocabulary while loading the exact pinned v6.
// Every other unsupported effect continues to fail closed.
func normalizeLegacyRegistryEffect(ruleSetID string, version int, ruleID, effect string) (string, error) {
	if ruleSetID == "sisflow-governance-access.default" && version == 6 &&
		ruleID == "governance-deadline-worker-can-escalate-overdue-request" && effect == "allow" {
		return AuthorizationAllowed, nil
	}
	if effect != AuthorizationAllowed && effect != AuthorizationNotAllowed {
		return "", fmt.Errorf("rule %q has unsupported authorization effect %q", ruleID, effect)
	}
	return effect, nil
}

// Authorize loads the exact published Rule Set version and evaluates it in one
// call. The caller must provide the version pinned by its process/resource
// contract; this method deliberately has no implicit active/latest fallback.
func (e *Engine) Authorize(ctx context.Context, req AuthorizationRequest, ruleSetID string, version int) (AuthorizationDecision, error) {
	set, err := e.LoadAuthorizationRuleSet(ctx, ruleSetID, version)
	if err != nil {
		return AuthorizationDecision{}, err
	}
	return (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(req, set)
}

// EvaluateAuthorizationRuleSet evaluates a complete normalized Rule Set.
// Relation semantics are directional:
//   - overrides: a matching source rule suppresses its target rule;
//   - requires: a source rule is applicable only when its target also matches;
//   - excludes: if both endpoints can match, the decision is indeterminate;
//   - refines: a matching source suppresses its target and must imply that the
//     target matches; violation indicates an inconsistent published Rule Set.
//
// Missing facts that could change a relation's effect produce indeterminate.
func (AuthorizationEngine) EvaluateAuthorizationRuleSet(req AuthorizationRequest, set AuthorizationRuleSet) (AuthorizationDecision, error) {
	base := set.RuleSet
	decision := AuthorizationDecision{
		Outcome: AuthorizationIndeterminate, DecisionTypeID: req.DecisionTypeID,
		RuleSetID: base.RuleSetID, RuleSetVersion: base.Version,
		MatchedRuleIDs: []string{}, MissingContext: []string{},
		Rationale: "Недостаточно подтверждённых данных для решения.",
	}
	if err := validateAuthorizationRequest(req); err != nil {
		return decision, err
	}
	if err := validateAuthorizationRuleSet(base); err != nil {
		return decision, err
	}
	if req.DecisionTypeID != base.DecisionTypeID || req.Scope != base.Scope {
		return decision, fmt.Errorf("authorization request does not match Rule Set decision type and scope")
	}
	if err := validateAuthorizationRelations(set); err != nil {
		return decision, err
	}

	facts, err := authorizationFacts(req)
	if err != nil {
		return decision, err
	}
	matches := make(map[string]bool, len(base.Rules))
	unresolved := make(map[string][]string, len(base.Rules))
	for _, rule := range base.Rules {
		matched, missing := matchAuthorizationConditions(rule.When, facts)
		matches[rule.ID] = matched
		unresolved[rule.ID] = missing
	}

	suppressed := map[string]bool{}
	relationMissing := map[string]bool{}
	relationIndeterminate := ""
	relations := append([]AuthorizationRuleRelation(nil), set.Relations...)
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].SourceRuleID != relations[j].SourceRuleID {
			return relations[i].SourceRuleID < relations[j].SourceRuleID
		}
		if relations[i].TargetRuleID != relations[j].TargetRuleID {
			return relations[i].TargetRuleID < relations[j].TargetRuleID
		}
		return relations[i].RelationType < relations[j].RelationType
	})
	for _, relation := range relations {
		sourceMatch, targetMatch := matches[relation.SourceRuleID], matches[relation.TargetRuleID]
		sourceMissing, targetMissing := unresolved[relation.SourceRuleID], unresolved[relation.TargetRuleID]
		switch relation.RelationType {
		case "overrides":
			if sourceMatch {
				suppressed[relation.TargetRuleID] = true
			} else if len(sourceMissing) > 0 &&
				(targetMatch || len(targetMissing) > 0) {
				relationIndeterminate = "Нельзя определить действие связи overrides: отсутствуют факты для потенциально конфликтующих правил."
				for _, key := range sourceMissing {
					relationMissing[key] = true
				}
				for _, key := range targetMissing {
					relationMissing[key] = true
				}
			}
		case "requires":
			if sourceMatch {
				if targetMatch {
					// Requirement satisfied.
				} else if len(targetMissing) > 0 {
					relationIndeterminate = "Нельзя проверить обязательное правило связи requires."
					for _, key := range targetMissing {
						relationMissing[key] = true
					}
					suppressed[relation.SourceRuleID] = true
				} else {
					suppressed[relation.SourceRuleID] = true
				}
			} else if len(sourceMissing) > 0 && (targetMatch || len(targetMissing) > 0) {
				relationIndeterminate = "Нельзя определить применимость исходного правила связи requires."
				for _, key := range sourceMissing {
					relationMissing[key] = true
				}
				for _, key := range targetMissing {
					relationMissing[key] = true
				}
			}
		case "excludes":
			if (sourceMatch && targetMatch) ||
				(sourceMatch && len(targetMissing) > 0) ||
				(targetMatch && len(sourceMissing) > 0) ||
				(len(sourceMissing) > 0 && len(targetMissing) > 0) {
				relationIndeterminate = "Правила, связанные отношением excludes, могут примениться одновременно."
				for _, key := range sourceMissing {
					relationMissing[key] = true
				}
				for _, key := range targetMissing {
					relationMissing[key] = true
				}
			}
		case "refines":
			if sourceMatch && targetMatch {
				suppressed[relation.TargetRuleID] = true
			} else if sourceMatch && len(targetMissing) > 0 {
				relationIndeterminate = "Нельзя подтвердить базовое правило для связи refines."
				for _, key := range targetMissing {
					relationMissing[key] = true
				}
			} else if sourceMatch {
				return decision, fmt.Errorf("refines relation %s -> %s is inconsistent: source matched while target did not", relation.SourceRuleID, relation.TargetRuleID)
			} else if len(sourceMissing) > 0 && (targetMatch || len(targetMissing) > 0) {
				relationIndeterminate = "Нельзя определить применимость уточняющего правила связи refines."
				for _, key := range sourceMissing {
					relationMissing[key] = true
				}
				for _, key := range targetMissing {
					relationMissing[key] = true
				}
			}
		}
	}

	filtered := base
	filtered.Rules = make([]Rule, 0, len(base.Rules))
	for _, rule := range base.Rules {
		if !suppressed[rule.ID] {
			filtered.Rules = append(filtered.Rules, rule)
		}
	}
	decision, err = (AuthorizationEngine{}).Evaluate(req, filtered)
	if err != nil {
		return decision, err
	}
	if relationIndeterminate != "" {
		decision.Outcome = AuthorizationIndeterminate
		decision.Rationale = relationIndeterminate
		allMissing := make(map[string]bool, len(decision.MissingContext)+len(relationMissing))
		for _, key := range decision.MissingContext {
			allMissing[key] = true
		}
		for key := range relationMissing {
			allMissing[key] = true
		}
		decision.MissingContext = decision.MissingContext[:0]
		for key := range allMissing {
			decision.MissingContext = append(decision.MissingContext, key)
		}
		sort.Strings(decision.MissingContext)
	}
	return decision, nil
}

func authorizationFacts(req AuthorizationRequest) (map[string]any, error) {
	facts := make(map[string]any, len(req.Facts)+len(req.trustedFacts)+len(req.Subject.Attributes)+len(req.Resource.Attributes)+7)
	for key, value := range req.Facts {
		facts[key] = value
	}
	for key, value := range req.Subject.Attributes {
		if !strings.HasPrefix(key, "subject.") || key == "subject.kind" || key == "subject.id" {
			return nil, fmt.Errorf("subject attribute %q is invalid or reserved", key)
		}
		if _, exists := facts[key]; exists {
			return nil, fmt.Errorf("authorization fact %q conflicts with a resolved subject attribute", key)
		}
		facts[key] = value
	}
	for key, value := range req.Resource.Attributes {
		if !strings.HasPrefix(key, "resource.") || key == "resource.type" || key == "resource.id" {
			return nil, fmt.Errorf("resource attribute %q is invalid or reserved", key)
		}
		if _, exists := facts[key]; exists {
			return nil, fmt.Errorf("authorization fact %q conflicts with a resolved resource attribute", key)
		}
		facts[key] = value
	}
	for key, value := range req.trustedFacts {
		if _, exists := facts[key]; exists {
			return nil, fmt.Errorf("trusted authorization fact %q conflicts with another resolved fact", key)
		}
		facts[key] = value
	}
	for key, value := range map[string]any{
		"subject.kind":   req.Subject.Kind,
		"subject.id":     req.Subject.ID,
		"operation.name": req.Operation,
		"resource.type":  req.Resource.Type,
		"resource.id":    req.Resource.ID,
		"scope":          req.Scope,
	} {
		if _, exists := facts[key]; exists {
			return nil, fmt.Errorf("authorization fact %q conflicts with a canonical request attribute", key)
		}
		facts[key] = value
	}
	return facts, nil
}

func validateAuthorizationRelations(set AuthorizationRuleSet) error {
	known := make(map[string]bool, len(set.RuleSet.Rules))
	for _, rule := range set.RuleSet.Rules {
		known[rule.ID] = true
	}
	seen := map[string]bool{}
	pairTypes := map[string]string{}
	for _, relation := range set.Relations {
		if relation.SourceRuleID == "" || relation.TargetRuleID == "" || relation.SourceRuleID == relation.TargetRuleID {
			return errors.New("rule relation has an empty or self-referencing endpoint")
		}
		if !known[relation.SourceRuleID] || !known[relation.TargetRuleID] {
			return fmt.Errorf("rule relation %s -> %s references an unknown rule", relation.SourceRuleID, relation.TargetRuleID)
		}
		key := relation.SourceRuleID + "\x00" + relation.TargetRuleID + "\x00" + relation.RelationType
		if seen[key] {
			return fmt.Errorf("duplicate rule relation %s", key)
		}
		seen[key] = true
		pairKey := relation.SourceRuleID + "\x00" + relation.TargetRuleID
		if previous, exists := pairTypes[pairKey]; exists && previous != relation.RelationType {
			return fmt.Errorf("rule pair %s -> %s has conflicting relation types %q and %q", relation.SourceRuleID, relation.TargetRuleID, previous, relation.RelationType)
		}
		pairTypes[pairKey] = relation.RelationType
		switch relation.RelationType {
		case "overrides", "requires", "excludes", "refines":
		default:
			return fmt.Errorf("unsupported rule relation type %q", relation.RelationType)
		}
		if len(relation.Metadata) > 0 && !json.Valid(relation.Metadata) {
			return fmt.Errorf("relation %s -> %s has invalid metadata JSON", relation.SourceRuleID, relation.TargetRuleID)
		}
	}
	return nil
}
