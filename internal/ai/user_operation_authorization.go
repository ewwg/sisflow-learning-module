package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/policy"
)

const (
	userOperationAccessPolicyID       = "sisflow-user-operation-access"
	userOperationAccessRuleSetID      = "sisflow-user-operation-access.default"
	userOperationAccessRuleSetVersion = 3
	userOperationAccessDecision       = "user.operation.access"
	userOperationAccessScope          = "user.operation.access"
	userOperationAccessFactOwner      = "access-control-constraint-provider"
)

// UserOperationAuthorizationDecision is the stable result returned to HTTP
// handlers. Only Outcome == "allowed" grants the operation.
type UserOperationAuthorizationDecision struct {
	Outcome        string   `json:"outcome"`
	Rationale      string   `json:"rationale"`
	MatchedRuleIDs []string `json:"matched_rule_ids"`
	MissingContext []string `json:"missing_context"`
	AuditID        int64    `json:"audit_id"`
}

// UserOperationAuthorizer is the HTTP-facing contract. Implementations must
// resolve the active Organization Graph participant sissy and all facts on the server.
type UserOperationAuthorizer interface {
	AuthorizeUserOperation(context.Context, string, string, string) (UserOperationAuthorizationDecision, error)
}

type UserOperationAccessAuthorizer struct {
	service *policy.AuthorizationService
}

var userOperationAuthorizationSequence atomic.Uint64

func NewUserOperationAccessAuthorizer(db *sql.DB) *UserOperationAccessAuthorizer {
	if db == nil {
		return &UserOperationAccessAuthorizer{}
	}
	provider := accessControlConstraintFactProvider{db: db}
	return &UserOperationAccessAuthorizer{service: &policy.AuthorizationService{
		DB:               db,
		SubjectResolver:  userOperationSubjectResolver{db: db},
		ResourceResolver: userOperationResourceResolver{db: db},
		RuleSetResolver:  userOperationRuleSetResolver{db: db},
		FactProviders:    []policy.AuthorizationFactProvider{&provider},
	}}
}

// AuthorizationService exposes the configured shared service for server
// composition. Domain adapters may use its resolved-context entry point; they
// must not construct an independent evaluator or audit pipeline.
func (a *UserOperationAccessAuthorizer) AuthorizationService() *policy.AuthorizationService {
	if a == nil {
		return nil
	}
	return a.service
}

func (a *UserOperationAccessAuthorizer) AuthorizeUserOperation(ctx context.Context, operation, resourceType, resourceID string) (UserOperationAuthorizationDecision, error) {
	if a == nil || a.service == nil {
		return UserOperationAuthorizationDecision{}, errors.New("user operation AuthorizationService is unavailable")
	}
	operation = strings.TrimSpace(operation)
	resourceType = strings.TrimSpace(resourceType)
	resourceID = strings.TrimSpace(resourceID)
	if operation == "" || (resourceType != "ai_role" && resourceType != "conversation" && resourceType != "course" && resourceType != "module" && resourceType != "exercise" && resourceType != "material") || resourceID == "" {
		return UserOperationAuthorizationDecision{}, errors.New("invalid user operation authorization target")
	}
	requestID := fmt.Sprintf("user-operation:%d:%d", time.Now().UTC().UnixNano(), userOperationAuthorizationSequence.Add(1))
	result, err := a.service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: "participant", ID: "sissy", Caller: "http.ai.user_operation", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: userOperationAccessDecision,
		Operation:      operation,
		Scope:          userOperationAccessScope,
		SubjectRef:     "sissy",
		ResourceRef:    resourceType + ":" + resourceID,
	})
	if err != nil {
		return UserOperationAuthorizationDecision{}, err
	}
	return UserOperationAuthorizationDecision{
		Outcome: result.Decision.Outcome, Rationale: result.Decision.Rationale,
		MatchedRuleIDs: append([]string(nil), result.Decision.MatchedRuleIDs...),
		MissingContext: append([]string(nil), result.Decision.MissingContext...),
		AuditID:        result.AuditID,
	}, nil
}

type userOperationSubjectResolver struct{ db *sql.DB }

func (r userOperationSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, ref string) (policy.AuthorizationSubject, error) {
	if r.db == nil {
		return policy.AuthorizationSubject{}, errors.New("Organization Graph database is unavailable")
	}
	if principal.Kind != "participant" || principal.ID != "sissy" || ref != "sissy" {
		return policy.AuthorizationSubject{}, errors.New("user operation subject must be the server-bound SisFlow participant sissy")
	}

	// Resolve against the latest published Organization Graph on the server.
	// Neither graph ID/version nor participant role/status is accepted from a
	// request or model output.
	var raw []byte
	err := r.db.QueryRowContext(ctx, `
		SELECT definition
		FROM public.governance_graph_definitions
		WHERE graph_type='organization'
		  AND graph_id='sisflow-organization'
		  AND status='published'
		ORDER BY version DESC
		LIMIT 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return policy.AuthorizationSubject{}, errors.New("published SisFlow Organization Graph is unavailable")
	}
	if err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("load published SisFlow Organization Graph: %w", err)
	}

	var doc governance.Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("decode published Organization Graph envelope: %w", err)
	}
	if doc.GraphType != governance.GraphOrganization || doc.ID != "sisflow-organization" || doc.Version < 1 {
		return policy.AuthorizationSubject{}, errors.New("published Organization Graph identity is invalid")
	}
	if err := governance.ValidateDocument(doc, governance.DefaultRegistry(), governance.DefaultCommands()); err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("validate published Organization Graph: %w", err)
	}

	var org governance.OrganizationGraph
	if err := json.Unmarshal(doc.Definition, &org); err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("decode published Organization Graph definition: %w", err)
	}
	var participant *governance.Participant
	for i := range org.Participants {
		if org.Participants[i].ID == "sissy" {
			participant = &org.Participants[i]
			break
		}
	}
	if participant == nil || participant.Kind != "human" || participant.Status != "active" {
		return policy.AuthorizationSubject{}, errors.New("SisFlow learner sissy is missing, not human, or inactive in the published Organization Graph")
	}

	learnerRoleExists := false
	for _, role := range org.Roles {
		if role.ID == "learner" {
			learnerRoleExists = true
			break
		}
	}
	if !learnerRoleExists {
		return policy.AuthorizationSubject{}, errors.New("published Organization Graph does not define the learner role")
	}
	learnerAssignmentActive := false
	for _, assignment := range org.RoleAssignments {
		if assignment.ParticipantID == "sissy" && assignment.RoleID == "learner" && assignment.Status == "active" {
			learnerAssignmentActive = true
			break
		}
	}
	if !learnerAssignmentActive {
		return policy.AuthorizationSubject{}, errors.New("SisFlow learner sissy has no active learner role assignment")
	}
	return policy.AuthorizationSubject{Kind: "participant", ID: "sissy", Attributes: map[string]any{
		"subject.governance.organization_graph.id":      org.ID,
		"subject.governance.organization_graph.version": org.Version,
		"subject.participant.kind":                      participant.Kind,
		"subject.participant.status":                    participant.Status,
		"subject.role.learner":                          true,
	}}, nil
}

type userOperationResourceResolver struct{ db *sql.DB }

func (r userOperationResourceResolver) ResolveAuthorizationResource(ctx context.Context, principal policy.AuthorizationPrincipal, subject policy.AuthorizationSubject, ref string) (policy.AuthorizationResource, error) {
	if r.db == nil || principal.Kind != "participant" || principal.ID != "sissy" || subject.Kind != "participant" || subject.ID != "sissy" {
		return policy.AuthorizationResource{}, errors.New("user operation resource resolver requires trusted participant/sissy context")
	}
	parts := strings.SplitN(strings.TrimSpace(ref), ":", 2)
	if len(parts) != 2 || parts[1] == "" {
		return policy.AuthorizationResource{}, errors.New("user operation resource reference must contain type and id")
	}
	switch parts[0] {
	case "ai_role":
		var roleID string
		err := r.db.QueryRowContext(ctx, `SELECT role_id FROM public.ai_roles WHERE role_id=$1 AND enabled=true`, parts[1]).Scan(&roleID)
		if errors.Is(err, sql.ErrNoRows) {
			return policy.AuthorizationResource{}, fmt.Errorf("AI role %q is unavailable", parts[1])
		}
		if err != nil {
			return policy.AuthorizationResource{}, fmt.Errorf("resolve AI role authorization resource: %w", err)
		}
		return policy.AuthorizationResource{Type: "ai_role", ID: roleID, TargetID: roleID}, nil
	case "course", "module", "exercise", "material":
		// Course bundles, modules, exercises and materials are resolved by the
		// owning HTTP handler before authorization. The Policy Engine receives only the
		// server-derived stable resource identifier here.
		return policy.AuthorizationResource{Type: parts[0], ID: parts[1], TargetID: parts[1]}, nil
	case "conversation":
		// The synthetic '*' target is used only before a new conversation row
		// exists. It can match all-selectors but never an exact conversation ID.
		if parts[1] == "*" {
			return policy.AuthorizationResource{Type: "conversation", ID: "*", TargetID: "*", Attributes: map[string]any{
				"resource.is_new": true,
			}}, nil
		}
		// sissy is the authorization subject. local-user is accepted here only as
		// the legacy single-user storage partition for pre-existing conversations.
		var id, roleID, status string
		err := r.db.QueryRowContext(ctx, `
			SELECT id::text, active_role, COALESCE(lifecycle_status, 'archived')
			FROM public.ai_conversations
			WHERE id=$1::uuid AND user_id IN ('sissy','local-user') AND status<>'archived'`, parts[1]).Scan(&id, &roleID, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return policy.AuthorizationResource{}, errors.New("conversation is unavailable to sissy")
		}
		if err != nil {
			return policy.AuthorizationResource{}, fmt.Errorf("resolve conversation authorization resource: %w", err)
		}
		return policy.AuthorizationResource{Type: "conversation", ID: id, TargetID: id, Attributes: map[string]any{
			"resource.role_id": roleID, "resource.status": status,
		}}, nil
	default:
		return policy.AuthorizationResource{}, fmt.Errorf("unsupported user operation resource type %q", parts[0])
	}
}

type userOperationRuleSetResolver struct{ db *sql.DB }

func (r userOperationRuleSetResolver) ResolveAuthorizationRuleSet(ctx context.Context, request policy.AuthorizationRuleSetContext) (policy.AuthorizationRuleSetPin, error) {
	if r.db == nil {
		return policy.AuthorizationRuleSetPin{}, errors.New("Policy Registry database is unavailable")
	}
	// Stage 7 deliberately pins the exact Rule Set version. A later published
	// version must not silently change the authorization contract for this
	// runtime; promotion requires an explicit code/configuration change.
	var pin policy.AuthorizationRuleSetPin
	err := r.db.QueryRowContext(ctx, `
		SELECT rs.rule_set_id, rs.version
		FROM public.policy_registry_rule_sets rs
		JOIN public.policy_registry_documents d
		  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
		WHERE rs.policy_id=$1 AND rs.rule_set_id=$2
		  AND rs.version=$3 AND rs.policy_version=$3
		  AND rs.decision_type_id=$4 AND rs.scope=$5
		  AND d.status='published'`,
		userOperationAccessPolicyID, userOperationAccessRuleSetID,
		userOperationAccessRuleSetVersion, request.DecisionTypeID, request.Scope,
	).Scan(&pin.RuleSetID, &pin.Version)
	if err != nil {
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("resolve exact published user-operation Rule Set v%d: %w", userOperationAccessRuleSetVersion, err)
	}
	if pin.RuleSetID != userOperationAccessRuleSetID || pin.Version != userOperationAccessRuleSetVersion {
		return policy.AuthorizationRuleSetPin{}, errors.New("resolved user-operation Rule Set does not match the pinned version")
	}
	return pin, nil
}

type accessControlConstraintFactProvider struct{ db *sql.DB }

func (accessControlConstraintFactProvider) Name() string { return userOperationAccessFactOwner }
func (accessControlConstraintFactProvider) FactKeys() []string {
	return []string{"access_control.explicit_deny", "access_control.allowlist_applies", "access_control.in_allowlist"}
}

func (p accessControlConstraintFactProvider) LoadAuthorizationFacts(ctx context.Context, request policy.AuthorizationFactContext) (map[string]any, string, error) {
	if p.db == nil || request.Subject.Kind != "participant" || request.Subject.ID != "sissy" {
		return nil, "", errors.New("access constraint facts require the trusted participant/sissy subject")
	}
	if request.Resource.Type != "ai_role" && request.Resource.Type != "conversation" &&
		request.Resource.Type != "course" && request.Resource.Type != "module" &&
		request.Resource.Type != "exercise" && request.Resource.Type != "material" {
		return nil, "", fmt.Errorf("unsupported access-control resource type %q", request.Resource.Type)
	}
	rows, err := p.db.QueryContext(ctx, `
		SELECT o.id::text, r.effect, r.selector_type, r.selector_value
		FROM public.access_control_constraints o
		JOIN public.access_control_constraint_rules r ON r.constraint_id=o.id
		WHERE o.subject_kind=$1 AND o.subject_id=$2
		  AND o.status='active' AND o.valid_from <= now()
		  AND (o.valid_until IS NULL OR o.valid_until > now())
		  AND r.operation_id=$3 AND r.resource_type=$4
		ORDER BY o.id, r.id`, request.Subject.Kind, request.Subject.ID, request.Operation, request.Resource.Type)
	if err != nil {
		return nil, "", fmt.Errorf("load active access constraints: %w", err)
	}
	defer rows.Close()
	matches := make([]accessControlConstraintRuleMatch, 0)
	constraintIDs := make([]string, 0)
	seenConstraints := map[string]bool{}
	for rows.Next() {
		var item accessControlConstraintRuleMatch
		if err := rows.Scan(&item.ConstraintID, &item.Effect, &item.SelectorType, &item.SelectorValue); err != nil {
			return nil, "", fmt.Errorf("scan access constraint rule: %w", err)
		}
		matches = append(matches, item)
		if !seenConstraints[item.ConstraintID] {
			seenConstraints[item.ConstraintID] = true
			constraintIDs = append(constraintIDs, item.ConstraintID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("iterate access constraint rules: %w", err)
	}
	explicitDeny, allowlistApplies, inAllowlist := evaluateAccessControlConstraintMatches(matches, request.Resource.ID)
	sourceRef := "access_control_constraints:none"
	if len(constraintIDs) > 0 {
		sourceRef = "access_control_constraints:" + strings.Join(constraintIDs, ",")
	}
	return map[string]any{
		"access_control.explicit_deny":     explicitDeny,
		"access_control.allowlist_applies": allowlistApplies,
		"access_control.in_allowlist":      inAllowlist,
	}, sourceRef, nil
}

type accessControlConstraintRuleMatch struct {
	ConstraintID  string
	Effect        string
	SelectorType  string
	SelectorValue string
}

// evaluateAccessControlConstraintMatches unions selectors within each allow_only
// constraint and intersects all applicable allow_only constraints. Any matching deny
// overrides every allow-list. A missing allow-list is neutral, not a grant;
// the published Registry baseline rule decides the no-constraint case.
func evaluateAccessControlConstraintMatches(matches []accessControlConstraintRuleMatch, targetID string) (explicitDeny, allowlistApplies, inAllowlist bool) {
	inAllowlist = true
	allowByConstraint := map[string]bool{}
	for _, item := range matches {
		matchesTarget := item.SelectorType == "all" && item.SelectorValue == "*" ||
			item.SelectorType == "exact" && item.SelectorValue == targetID
		switch item.Effect {
		case "deny":
			if matchesTarget {
				explicitDeny = true
			}
		case "allow_only":
			allowlistApplies = true
			if matchesTarget {
				allowByConstraint[item.ConstraintID] = true
			} else if _, exists := allowByConstraint[item.ConstraintID]; !exists {
				allowByConstraint[item.ConstraintID] = false
			}
		}
	}
	for _, admitted := range allowByConstraint {
		if !admitted {
			inAllowlist = false
			break
		}
	}
	return explicitDeny, allowlistApplies, inAllowlist
}
