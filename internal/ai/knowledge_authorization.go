package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sisflow/learning-module/internal/policy"
)

// KnowledgeBaseAuthorizerAdapter binds the generic Policy Authorization
// Service to the AI Knowledge Access read path. Subject and resource identities
// are resolved from trusted server state, never from model-supplied attributes.
const (
	knowledgeBasePolicyID  = "sisflow-kb-access"
	knowledgeBaseRuleSetID = "sisflow-kb-access.default"
)

type KnowledgeBaseAuthorizerAdapter struct {
	service *policy.AuthorizationService
}

var knowledgeAuthorizationSequence atomic.Uint64

func NewKnowledgeBaseAuthorizer(db *sql.DB) *KnowledgeBaseAuthorizerAdapter {
	if db == nil {
		return &KnowledgeBaseAuthorizerAdapter{}
	}
	return &KnowledgeBaseAuthorizerAdapter{service: &policy.AuthorizationService{
		DB:               db,
		SubjectResolver:  knowledgeAuthorizationSubjectResolver{db: db},
		ResourceResolver: knowledgeAuthorizationResourceResolver{db: db},
		RuleSetResolver:  knowledgeAuthorizationRuleSetResolver{db: db},
	}}
}

func (a *KnowledgeBaseAuthorizerAdapter) AuthorizeKnowledgeRead(ctx context.Context, roleID, resourceType, resourceCode string) (bool, error) {
	if a == nil || a.service == nil {
		return false, errors.New("KB authorization service is unavailable")
	}
	roleID = strings.TrimSpace(roleID)
	resourceType = strings.TrimSpace(resourceType)
	resourceCode = strings.TrimSpace(resourceCode)
	if roleID == "" || resourceCode == "" || (resourceType != "kb_note" && resourceType != "kb_document") {
		return false, errors.New("invalid server-resolved KB authorization target")
	}
	requestID := fmt.Sprintf("kb-read:%d:%d", time.Now().UTC().UnixNano(), knowledgeAuthorizationSequence.Add(1))
	result, err := a.service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: "ai_role", ID: roleID, Caller: "ai.data_access.knowledge_base", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: "kb.read", Operation: "kb.read", Scope: "kb.read",
		SubjectRef: roleID, ResourceRef: resourceType + ":" + resourceCode,
	})
	if err != nil {
		return false, err
	}
	return knowledgeAuthorizationAllows(result.Decision.Outcome), nil
}

// Only an explicit allow grants KB content access. Both not_allowed and
// indeterminate (as well as unknown outcomes) fail closed.
func knowledgeAuthorizationAllows(outcome string) bool {
	return outcome == policy.AuthorizationAllowed
}

type knowledgeAuthorizationSubjectResolver struct{ db *sql.DB }

func (r knowledgeAuthorizationSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, ref string) (policy.AuthorizationSubject, error) {
	if r.db == nil || principal.Kind != "ai_role" || strings.TrimSpace(ref) == "" || ref != principal.ID {
		return policy.AuthorizationSubject{}, errors.New("KB subject must be the authenticated AI role")
	}
	var roleID string
	err := r.db.QueryRowContext(ctx, `SELECT role_id FROM public.ai_roles WHERE role_id=$1 AND enabled=true`, principal.ID).Scan(&roleID)
	if errors.Is(err, sql.ErrNoRows) {
		return policy.AuthorizationSubject{}, fmt.Errorf("AI role %q is not active", principal.ID)
	}
	if err != nil {
		return policy.AuthorizationSubject{}, fmt.Errorf("resolve active AI role: %w", err)
	}
	return policy.AuthorizationSubject{Kind: "ai_role", ID: roleID, Attributes: map[string]any{"subject.role_id": roleID}}, nil
}

type knowledgeAuthorizationResourceResolver struct{ db *sql.DB }

func (r knowledgeAuthorizationResourceResolver) ResolveAuthorizationResource(ctx context.Context, _ policy.AuthorizationPrincipal, _ policy.AuthorizationSubject, ref string) (policy.AuthorizationResource, error) {
	if r.db == nil {
		return policy.AuthorizationResource{}, errors.New("KB resource database is unavailable")
	}
	parts := strings.SplitN(strings.TrimSpace(ref), ":", 2)
	if len(parts) != 2 || parts[1] == "" {
		return policy.AuthorizationResource{}, errors.New("KB resource reference must contain type and code")
	}
	var status, visibility string
	switch parts[0] {
	case "kb_note":
		err := r.db.QueryRowContext(ctx, `SELECT status, visibility FROM public.kb_notes WHERE code=$1 AND archived_at IS NULL`, parts[1]).Scan(&status, &visibility)
		if err != nil {
			return policy.AuthorizationResource{}, fmt.Errorf("resolve KB note %q: %w", parts[1], err)
		}
	case "kb_document":
		err := r.db.QueryRowContext(ctx, `SELECT status, visibility FROM public.kb_documents WHERE code=$1 AND archived_at IS NULL`, parts[1]).Scan(&status, &visibility)
		if err != nil {
			return policy.AuthorizationResource{}, fmt.Errorf("resolve KB document %q: %w", parts[1], err)
		}
	default:
		return policy.AuthorizationResource{}, fmt.Errorf("unsupported KB resource type %q", parts[0])
	}
	return policy.AuthorizationResource{Type: parts[0], ID: parts[1], Attributes: map[string]any{
		"resource.status": status, "resource.visibility": visibility,
	}}, nil
}

type knowledgeAuthorizationRuleSetResolver struct{ db *sql.DB }

func (r knowledgeAuthorizationRuleSetResolver) ResolveAuthorizationRuleSet(ctx context.Context, request policy.AuthorizationRuleSetContext) (policy.AuthorizationRuleSetPin, error) {
	if r.db == nil {
		return policy.AuthorizationRuleSetPin{}, errors.New("Policy Registry database is unavailable")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT rs.rule_set_id, rs.version
		FROM public.policy_registry_rule_sets rs
		JOIN public.policy_registry_documents d
		  ON d.policy_id=rs.policy_id
		 AND d.version=rs.policy_version
		 AND d.status='published'
		WHERE rs.policy_id=$1
		  AND rs.rule_set_id=$2
		  AND rs.decision_type_id=$3
		  AND rs.scope=$4
		  AND d.version=(
		      SELECT MAX(active.version)
		      FROM public.policy_registry_documents active
		      WHERE active.policy_id=$1 AND active.status='published'
		  )
		ORDER BY rs.version DESC`, knowledgeBasePolicyID, knowledgeBaseRuleSetID, request.DecisionTypeID, request.Scope)
	if err != nil {
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("resolve published KB Rule Set: %w", err)
	}
	defer rows.Close()
	var pin policy.AuthorizationRuleSetPin
	count := 0
	for rows.Next() {
		count++
		if err := rows.Scan(&pin.RuleSetID, &pin.Version); err != nil {
			return policy.AuthorizationRuleSetPin{}, err
		}
	}
	if err := rows.Err(); err != nil {
		return policy.AuthorizationRuleSetPin{}, err
	}
	if count != 1 {
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("expected exactly one published Rule Set for decision %q scope %q; found %d", request.DecisionTypeID, request.Scope, count)
	}
	return pin, nil
}
