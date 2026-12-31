package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/governance"
)

const restrictionApplyOperation = "regime_control.restriction.apply"

type accessRestrictionRuleInput struct {
	OperationID   string `json:"operation_id"`
	ResourceType  string `json:"resource_type"`
	SelectorType  string `json:"selector_type"`
	SelectorValue string `json:"selector_value"`
	Effect        string `json:"effect"`
}

type accessRestrictionApplyInput struct {
	TargetSubjectID string                       `json:"target_subject_id"`
	Reason          string                       `json:"reason"`
	ValidUntil      string                       `json:"valid_until"`
	Rules           []accessRestrictionRuleInput `json:"rules"`
}

type accessRestrictionRevokeInput struct {
	ConstraintID string `json:"constraint_id"`
	Reason       string `json:"reason"`
}

// applyAccessRestriction is the application boundary between the IAC-authorized
// Governance operation and the append-only access-constraint lifecycle.
// Only the currently implemented learner subject sissy is accepted until other
// participant runtimes consume the same constraint facts.
func (g *GovernanceRuntime) applyAccessRestriction(ctx context.Context, actor string, payload map[string]any) (map[string]any, error) {
	if g == nil || g.DB == nil || g.Store == nil || g.Store.DB == nil {
		return nil, errors.New("access restriction service is unavailable")
	}
	var input accessRestrictionApplyInput
	if err := decodeRestrictionPayload(payload, &input); err != nil {
		return nil, err
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return nil, errors.New("server-resolved Governance actor is required")
	}
	input.TargetSubjectID = strings.TrimSpace(input.TargetSubjectID)
	input.Reason = strings.TrimSpace(input.Reason)
	if input.TargetSubjectID != "sissy" {
		return nil, errors.New("access restrictions currently support only the server-bound learner participant sissy")
	}
	if input.Reason == "" || len(input.Reason) > 2000 {
		return nil, errors.New("reason is required and must not exceed 2000 characters")
	}
	validUntil, err := time.Parse(time.RFC3339, strings.TrimSpace(input.ValidUntil))
	if err != nil || !validUntil.After(time.Now().UTC()) {
		return nil, errors.New("valid_until must be a future RFC3339 timestamp")
	}
	if len(input.Rules) == 0 || len(input.Rules) > 100 {
		return nil, errors.New("rules must contain between 1 and 100 entries")
	}
	for i := range input.Rules {
		rule := &input.Rules[i]
		rule.OperationID = strings.TrimSpace(rule.OperationID)
		rule.ResourceType = strings.TrimSpace(rule.ResourceType)
		rule.SelectorType = strings.TrimSpace(rule.SelectorType)
		rule.SelectorValue = strings.TrimSpace(rule.SelectorValue)
		rule.Effect = strings.TrimSpace(rule.Effect)
		if !validRestrictionOperationID(rule.OperationID) {
			return nil, fmt.Errorf("rules[%d].operation_id must be a non-empty identifier of at most 128 characters", i)
		}
		if len(rule.SelectorValue) > 512 {
			return nil, fmt.Errorf("rules[%d].selector_value must not exceed 512 characters", i)
		}
		if !restrictionResourceTypeAllowed(rule.ResourceType) {
			return nil, fmt.Errorf("rules[%d].resource_type %q is unsupported", i, rule.ResourceType)
		}
		if rule.SelectorType == "all" {
			if rule.SelectorValue != "*" {
				return nil, fmt.Errorf("rules[%d]: all selector must use selector_value '*'", i)
			}
		} else if rule.SelectorType == "exact" {
			if rule.SelectorValue == "" || rule.SelectorValue == "*" {
				return nil, fmt.Errorf("rules[%d]: exact selector requires a non-wildcard selector_value", i)
			}
		} else {
			return nil, fmt.Errorf("rules[%d].selector_type must be exact or all", i)
		}
		if rule.Effect != "deny" && rule.Effect != "allow_only" {
			return nil, fmt.Errorf("rules[%d].effect must be deny or allow_only", i)
		}
	}
	if err := g.authorizeRestrictionTarget(ctx, actor, input.TargetSubjectID, "apply"); err != nil {
		return nil, err
	}

	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin access restriction transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var constraintID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.access_control_constraints
			(subject_kind, subject_id, issued_by, reason, valid_from, valid_until)
		VALUES ('participant', $1, $2, $3, now(), $4)
		RETURNING id::text`, input.TargetSubjectID, actor, input.Reason, validUntil.UTC()).Scan(&constraintID)
	if err != nil {
		return nil, fmt.Errorf("create access restriction draft: %w", err)
	}
	for _, rule := range input.Rules {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.access_control_constraint_rules
				(constraint_id, operation_id, resource_type, selector_type, selector_value, effect)
			VALUES ($1::uuid, $2, $3, $4, $5, $6)`,
			constraintID, rule.OperationID, rule.ResourceType, rule.SelectorType, rule.SelectorValue, rule.Effect); err != nil {
			return nil, fmt.Errorf("add access restriction rule: %w", err)
		}
	}
	activation, err := tx.ExecContext(ctx, `
		UPDATE public.access_control_constraints
		SET status='active', activated_at=now()
		WHERE id=$1::uuid AND status='draft'`, constraintID)
	if err != nil {
		return nil, fmt.Errorf("activate access restriction: %w", err)
	}
	activatedRows, err := activation.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("verify access restriction activation: %w", err)
	}
	if activatedRows != 1 {
		return nil, errors.New("access restriction draft was not activated")
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit access restriction: %w", err)
	}
	return map[string]any{
		"ok": true, "constraint_id": constraintID, "subject_kind": "participant",
		"subject_id": input.TargetSubjectID, "issued_by": actor, "status": "active",
		"valid_until": validUntil.UTC().Format(time.RFC3339), "rule_count": len(input.Rules),
		"audit": "database-generated append-only lifecycle and rule events",
	}, nil
}

func (g *GovernanceRuntime) revokeAccessRestriction(ctx context.Context, actor string, payload map[string]any) (map[string]any, error) {
	if g == nil || g.DB == nil || g.Store == nil || g.Store.DB == nil {
		return nil, errors.New("access restriction service is unavailable")
	}
	var input accessRestrictionRevokeInput
	if err := decodeRestrictionPayload(payload, &input); err != nil {
		return nil, err
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return nil, errors.New("server-resolved Governance actor is required")
	}
	input.ConstraintID = strings.TrimSpace(input.ConstraintID)
	input.Reason = strings.TrimSpace(input.Reason)
	if input.ConstraintID == "" || input.Reason == "" || len(input.Reason) > 2000 {
		return nil, errors.New("constraint_id and a reason of at most 2000 characters are required")
	}
	var subjectKind, subjectID, status string
	if err := g.DB.QueryRowContext(ctx, `
		SELECT subject_kind, subject_id, status
		FROM public.access_control_constraints WHERE id=$1::uuid`, input.ConstraintID).
		Scan(&subjectKind, &subjectID, &status); err != nil {
		return nil, fmt.Errorf("load access restriction: %w", err)
	}
	if subjectKind != "participant" || subjectID != "sissy" {
		return nil, errors.New("restriction does not target the currently supported learner participant sissy")
	}
	if status != "active" {
		return nil, fmt.Errorf("only an active restriction can be revoked; current status is %q", status)
	}
	if err := g.authorizeRestrictionTarget(ctx, actor, subjectID, "revoke"); err != nil {
		return nil, err
	}

	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin access restriction revocation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `
		UPDATE public.access_control_constraints
		SET status='revoked', closed_at=now(), closed_by=$2, closed_reason=$3
		WHERE id=$1::uuid AND subject_kind='participant' AND subject_id='sissy' AND status='active'`,
		input.ConstraintID, actor, input.Reason)
	if err != nil {
		return nil, fmt.Errorf("revoke access restriction: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("verify access restriction revocation: %w", err)
	}
	if rows != 1 {
		return nil, errors.New("access restriction changed concurrently; revocation was not applied")
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit access restriction revocation: %w", err)
	}
	return map[string]any{"ok": true, "constraint_id": input.ConstraintID, "subject_id": subjectID, "closed_by": actor, "status": "revoked", "closed_reason": input.Reason, "audit": "database-generated append-only lifecycle event"}, nil
}

func (g *GovernanceRuntime) authorizeRestrictionTarget(ctx context.Context, actor, targetID, action string) error {
	if g == nil || g.Store == nil || g.Store.IACAuthorizer == nil {
		return errors.New("restriction IAC authorizer is unavailable; fail-closed")
	}
	if strings.TrimSpace(actor) == "" {
		return errors.New("server-resolved Governance actor is required")
	}
	if err := g.Selection.Validate(); err != nil {
		return fmt.Errorf("active Governance graph selection is invalid: %w", err)
	}
	doc, status, err := g.Store.Get(ctx, governance.GraphOrganization, g.Selection.Organization.GraphID, g.Selection.Organization.Version)
	if err != nil {
		return fmt.Errorf("load pinned Organization Graph for restriction target: %w", err)
	}
	if status != "published" {
		return errors.New("restriction target Organization Graph is not published")
	}
	var organization governance.OrganizationGraph
	if err := json.Unmarshal(doc.Definition, &organization); err != nil {
		return fmt.Errorf("decode restriction target Organization Graph: %w", err)
	}
	activeTarget := false
	for _, participant := range organization.Participants {
		if participant.ID == targetID && participant.Kind == "human" && participant.Status == "active" {
			activeTarget = true
			break
		}
	}
	if !activeTarget {
		return fmt.Errorf("restriction target %q is not an active Organization Graph participant", targetID)
	}
	decision, err := g.Store.IACAuthorizer.AuthorizeGovernance(ctx, governance.IACAccessRequest{
		SubjectID: actor, OperationID: restrictionApplyOperation,
		ObjectType: "subject", ObjectID: targetID, Resource: "participant." + targetID,
		TargetSubjectID:     targetID,
		Attributes:          map[string]any{"restriction.action": action, "restriction.target_subject_id": targetID},
		OrganizationGraphID: g.Selection.Organization.GraphID, OrganizationVersion: g.Selection.Organization.Version,
		PolicyGraphID: g.Selection.Policy.GraphID, PolicyVersion: g.Selection.Policy.Version,
	})
	if err != nil {
		return fmt.Errorf("restriction IAC authorization failed: %w", err)
	}
	if !decision.Allowed {
		return fmt.Errorf("IAC denied restriction %s: %s", action, decision.Reason)
	}
	return nil
}

func decodeRestrictionPayload(payload map[string]any, dst any) error {
	if len(payload) == 0 {
		return errors.New("payload is required")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode restriction payload: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid restriction payload: %w", err)
	}
	return nil
}

func restrictionResourceTypeAllowed(resourceType string) bool {
	switch resourceType {
	case "ai_role", "conversation", "course", "module", "exercise", "material":
		return true
	default:
		return false
	}
}

func validRestrictionOperationID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '.' || char == '_' || char == '-') {
			return false
		}
	}
	return true
}
