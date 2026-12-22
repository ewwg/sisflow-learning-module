package policy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var conversationEndAuthorizationFactKeys = []string{
	"resident.exit_allowed",
	"representative.can_end_contact",
	"access.exit_allowed",
	"procedures.blocking_contact",
}

type conversationAuthorizationSubjectResolver struct{}

func (conversationAuthorizationSubjectResolver) ResolveAuthorizationSubject(
	_ context.Context, _ AuthorizationPrincipal, subjectRef string,
) (AuthorizationSubject, error) {
	if subjectRef == "" {
		return AuthorizationSubject{}, errors.New("conversation resident identity is required")
	}
	return AuthorizationSubject{Kind: "human_user", ID: subjectRef}, nil
}

type conversationAuthorizationResourceResolver struct {
	db *sql.DB
}

func (r conversationAuthorizationResourceResolver) ResolveAuthorizationResource(
	ctx context.Context, _ AuthorizationPrincipal, subject AuthorizationSubject, resourceRef string,
) (AuthorizationResource, error) {
	if r.db == nil {
		return AuthorizationResource{}, errors.New("conversation authorization database is unavailable")
	}
	var residentID, activeRole, lifecycle string
	err := r.db.QueryRowContext(ctx, `
		SELECT user_id, active_role, COALESCE(lifecycle_status, 'archived')
		FROM public.ai_conversations
		WHERE id = $1::uuid
	`, resourceRef).Scan(&residentID, &activeRole, &lifecycle)
	if err != nil {
		return AuthorizationResource{}, fmt.Errorf("resolve conversation authorization resource: %w", err)
	}
	if residentID != subject.ID {
		return AuthorizationResource{}, errors.New("conversation resource does not belong to the resolved subject")
	}
	if lifecycle != "active" {
		return AuthorizationResource{}, errors.New("conversation is no longer active")
	}
	return AuthorizationResource{
		Type: "conversation",
		ID:   resourceRef,
		Attributes: map[string]any{
			"resource.active_role": activeRole,
			"resource.lifecycle":   lifecycle,
		},
	}, nil
}

type conversationAuthorizationFactProvider struct {
	snapshot ContextSnapshot
}

func (conversationAuthorizationFactProvider) Name() string {
	return "conversation-policy-context"
}

func (conversationAuthorizationFactProvider) FactKeys() []string {
	return append([]string(nil), conversationEndAuthorizationFactKeys...)
}

func (p conversationAuthorizationFactProvider) LoadAuthorizationFacts(
	ctx context.Context, request AuthorizationFactContext,
) (map[string]any, string, error) {
	if p.snapshot.ConversationID != request.Resource.ID || p.snapshot.ResidentID != request.Subject.ID {
		return nil, "", errors.New("conversation facts do not match the resolved subject and resource")
	}
	facts := make(map[string]any)
	for _, key := range conversationEndAuthorizationFactKeys {
		if value, ok := p.snapshot.Facts[key]; ok {
			facts[key] = value
		}
	}
	return facts, p.snapshot.ContextSourceRef, nil
}

type conversationAuthorizationRuleSetResolver struct {
	db *sql.DB
}

func (r conversationAuthorizationRuleSetResolver) ResolveAuthorizationRuleSet(
	ctx context.Context, request AuthorizationRuleSetContext,
) (AuthorizationRuleSetPin, error) {
	if r.db == nil {
		return AuthorizationRuleSetPin{}, errors.New("conversation authorization database is unavailable")
	}
	if request.DecisionTypeID != "conversation.end" || request.Scope != "conversation.end" {
		return AuthorizationRuleSetPin{}, errors.New("conversation-end authorization request has an unexpected decision type or scope")
	}
	var pin AuthorizationRuleSetPin
	err := r.db.QueryRowContext(ctx, `
		SELECT rs.rule_set_id, rs.version
		FROM public.policy_registry_rule_sets rs
		JOIN public.policy_registry_documents d
		  ON d.policy_id = rs.policy_id
		 AND d.version = rs.policy_version
		 AND d.status = 'published'
		WHERE rs.policy_id = $1
		  AND rs.rule_set_id = $1 || '.default'
		  AND rs.decision_type_id = $2
		  AND rs.scope = $3
		ORDER BY rs.version DESC
		LIMIT 1
	`, ConversationEndPolicyID, request.DecisionTypeID, request.Scope).Scan(&pin.RuleSetID, &pin.Version)
	if err != nil {
		return AuthorizationRuleSetPin{}, fmt.Errorf("resolve published conversation-end Rule Set: %w", err)
	}
	return pin, nil
}

func (e *Engine) checkConversationEndWithAuthorizationService(
	ctx context.Context, snapshot ContextSnapshot, sourceMessageID int64,
) (Decision, error) {
	if e == nil || e.DB == nil {
		return Decision{}, errors.New("conversation AuthorizationService is not configured")
	}
	// PostgreSQL integration tests and lightweight callers may construct the
	// conversation Engine with only its database. The AuthorizationService
	// still requires a Fact Registry, so give this invocation an isolated
	// builder and let Authorize load the current definitions from the Registry.
	serviceEngine := *e
	if serviceEngine.ContextBuilder == nil {
		serviceEngine.ContextBuilder = NewContextBuilder()
	}
	principal := AuthorizationPrincipal{
		Kind:      "service",
		ID:        "conversation-policy-engine",
		Caller:    "internal/policy.Engine.CheckConversationEnd",
		RequestID: fmt.Sprintf("conversation-end:%s:%d", snapshot.ConversationID, sourceMessageID),
	}
	command := AuthorizationCommand{
		DecisionTypeID: "conversation.end",
		Operation:      "conversation.end.evaluate",
		Scope:          "conversation.end",
		SubjectRef:     snapshot.ResidentID,
		ResourceRef:    snapshot.ConversationID,
	}
	service := &AuthorizationService{
		Engine:           &serviceEngine,
		SubjectResolver:  conversationAuthorizationSubjectResolver{},
		ResourceResolver: conversationAuthorizationResourceResolver{db: e.DB},
		RuleSetResolver:  conversationAuthorizationRuleSetResolver{db: e.DB},
		FactProviders:    []AuthorizationFactProvider{conversationAuthorizationFactProvider{snapshot: snapshot}},
	}
	result, err := service.Authorize(ctx, principal, command)
	if err != nil {
		return Decision{}, err
	}
	decision := Decision{
		Decision:       result.Decision.Outcome,
		PolicyID:       result.PolicyID,
		PolicyVersion:  result.PolicyVersion,
		RuleSetID:      result.Decision.RuleSetID,
		RuleSetVersion: result.Decision.RuleSetVersion,
		DecisionTypeID: result.Decision.DecisionTypeID,
		MatchedRuleIDs: result.Decision.MatchedRuleIDs,
		Rationale:      result.Decision.Rationale,
		MissingContext: result.Decision.MissingContext,
		Context:        snapshot,
	}
	// Dual-write the conversation-specific audit during the migration period.
	// Failure of either audit path prevents the caller from receiving an allow.
	return e.audit(ctx, decision, result.PolicyID, result.PolicyVersion, sourceMessageID)
}
