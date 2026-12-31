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

const (
	aiMemoryPolicyID  = "sisflow-ai-memory-access"
	aiMemoryRuleSetID = "sisflow-ai-memory-access.default"
)

// MemoryCandidate contains retrieval metadata only. Content is loaded only
// after the Policy Engine has allowed the exact candidate.
type MemoryCandidate struct {
	ID        string
	UpdatedAt time.Time
}

type MemoryReadAuthorizer interface {
	AuthorizeMemoryRead(context.Context, string, string, string) (bool, error)
}

type AIMemoryAuthorizer struct{ service *policy.AuthorizationService }

var aiMemoryAuthorizationSequence atomic.Uint64

func NewAIMemoryAuthorizer(db *sql.DB) *AIMemoryAuthorizer {
	if db == nil {
		return &AIMemoryAuthorizer{}
	}
	return &AIMemoryAuthorizer{service: &policy.AuthorizationService{
		DB:               db,
		SubjectResolver:  aiMemorySubjectResolver{db: db},
		ResourceResolver: aiMemoryResourceResolver{db: db},
		RuleSetResolver:  aiMemoryRuleSetResolver{db: db},
	}}
}

func (a *AIMemoryAuthorizer) AuthorizeMemoryRead(ctx context.Context, roleID, userID, memoryID string) (bool, error) {
	if a == nil || a.service == nil {
		return false, errors.New("AI Memory authorization service is unavailable")
	}
	roleID, userID, memoryID = strings.TrimSpace(roleID), strings.TrimSpace(userID), strings.TrimSpace(memoryID)
	if roleID == "" || userID == "" || memoryID == "" {
		return false, errors.New("invalid server-resolved AI Memory authorization target")
	}
	requestID := fmt.Sprintf("ai-memory-read:%d:%d", time.Now().UTC().UnixNano(), aiMemoryAuthorizationSequence.Add(1))
	result, err := a.service.Authorize(ctx, policy.AuthorizationPrincipal{
		Kind: "ai_role", ID: roleID, Caller: "ai.orchestrator.search_user_context", RequestID: requestID,
	}, policy.AuthorizationCommand{
		DecisionTypeID: "ai_memory.read", Operation: "ai_memory.read", Scope: "ai_memory.read",
		SubjectRef: roleID, ResourceRef: userID + ":" + memoryID,
	})
	if err != nil {
		return false, err
	}
	return result.Decision.Outcome == policy.AuthorizationAllowed, nil
}

type aiMemorySubjectResolver struct{ db *sql.DB }

func (r aiMemorySubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal policy.AuthorizationPrincipal, ref string) (policy.AuthorizationSubject, error) {
	if r.db == nil || principal.Kind != "ai_role" || strings.TrimSpace(ref) == "" || ref != principal.ID {
		return policy.AuthorizationSubject{}, errors.New("AI Memory subject must be the authenticated AI role")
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

type aiMemoryResourceResolver struct{ db *sql.DB }

func (r aiMemoryResourceResolver) ResolveAuthorizationResource(ctx context.Context, _ policy.AuthorizationPrincipal, _ policy.AuthorizationSubject, ref string) (policy.AuthorizationResource, error) {
	if r.db == nil {
		return policy.AuthorizationResource{}, errors.New("AI Memory resource database is unavailable")
	}
	parts := strings.SplitN(strings.TrimSpace(ref), ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return policy.AuthorizationResource{}, errors.New("AI Memory resource reference must contain user and memory IDs")
	}
	var status string
	var notExpired bool
	err := r.db.QueryRowContext(ctx, `
		SELECT status, (expires_at IS NULL OR expires_at > now())
		FROM public.ai_memories WHERE user_id=$1 AND id=$2::uuid`, parts[0], parts[1]).Scan(&status, &notExpired)
	if err != nil {
		return policy.AuthorizationResource{}, fmt.Errorf("resolve AI Memory record %q: %w", parts[1], err)
	}
	return policy.AuthorizationResource{Type: "ai_memory", ID: parts[1], Attributes: map[string]any{
		"resource.status": status, "resource.not_expired": notExpired,
	}}, nil
}

type aiMemoryRuleSetResolver struct{ db *sql.DB }

func (r aiMemoryRuleSetResolver) ResolveAuthorizationRuleSet(ctx context.Context, request policy.AuthorizationRuleSetContext) (policy.AuthorizationRuleSetPin, error) {
	if r.db == nil {
		return policy.AuthorizationRuleSetPin{}, errors.New("Policy Registry database is unavailable")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT rs.rule_set_id, rs.version
		FROM public.policy_registry_rule_sets rs
		JOIN public.policy_registry_documents d
		  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version AND d.status='published'
		WHERE rs.policy_id=$1 AND rs.rule_set_id=$2
		  AND rs.decision_type_id=$3 AND rs.scope=$4
		  AND d.version=(SELECT MAX(active.version) FROM public.policy_registry_documents active WHERE active.policy_id=$1 AND active.status='published')
		ORDER BY rs.version DESC`, aiMemoryPolicyID, aiMemoryRuleSetID, request.DecisionTypeID, request.Scope)
	if err != nil {
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("resolve published AI Memory Rule Set: %w", err)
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
		return policy.AuthorizationRuleSetPin{}, fmt.Errorf("expected exactly one published AI Memory Rule Set; found %d", count)
	}
	return pin, nil
}

// SearchCandidates performs the existing hybrid retrieval but never returns
// memory content. Both vector and Russian FTS paths are scoped to one user.
func (s *MemoryStore) SearchCandidates(ctx context.Context, userID, query string, embedding []float64, embeddingModel string, limit int) ([]MemoryCandidate, string, error) {
	if s == nil || s.DB == nil {
		return nil, "", errors.New("memory store database is unavailable")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		userID = legacySingleUserStorageKey
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, "", errors.New("AI Memory query is required")
	}
	if limit < 1 || limit > 20 {
		limit = 8
	}
	read := func(rows *sql.Rows) ([]MemoryCandidate, error) {
		defer rows.Close()
		out := make([]MemoryCandidate, 0)
		for rows.Next() {
			var item MemoryCandidate
			if err := rows.Scan(&item.ID, &item.UpdatedAt); err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		return out, rows.Err()
	}
	vectorEnabled := len(embedding) == 1536 && strings.TrimSpace(embeddingModel) != ""
	var vectorResults []MemoryCandidate
	var vectorErr error
	if vectorEnabled {
		rows, err := s.DB.QueryContext(ctx, `
SELECT m.id::text,m.updated_at
FROM public.ai_memories m JOIN public.ai_memory_embeddings e ON e.memory_id=m.id
WHERE m.user_id=$1 AND m.status='active' AND (m.expires_at IS NULL OR m.expires_at>now())
  AND e.embedding_model=$2
ORDER BY e.embedding <=> $3::vector LIMIT $4`, userID, strings.TrimSpace(embeddingModel), vectorLiteral(embedding), limit)
		if err != nil {
			vectorErr = err
		} else {
			vectorResults, vectorErr = read(rows)
		}
	}
	rows, ftsErr := s.DB.QueryContext(ctx, `WITH q AS (
 SELECT CASE WHEN cardinality(tsvector_to_array(to_tsvector('russian', $2)))=0 THEN NULL
 ELSE to_tsquery('russian', array_to_string(tsvector_to_array(to_tsvector('russian', $2)), ' | ')) END AS tsq
)
SELECT m.id::text,m.updated_at FROM public.ai_memories m CROSS JOIN q
WHERE m.user_id=$1 AND m.status='active' AND (m.expires_at IS NULL OR m.expires_at>now())
 AND q.tsq IS NOT NULL AND to_tsvector('russian',m.content) @@ q.tsq
ORDER BY ts_rank_cd(to_tsvector('russian',m.content),q.tsq) DESC,m.importance DESC,m.updated_at DESC LIMIT $3`, userID, query, limit)
	var ftsResults []MemoryCandidate
	if ftsErr == nil {
		ftsResults, ftsErr = read(rows)
	}
	if vectorErr != nil && ftsErr != nil {
		return nil, "", fmt.Errorf("retrieve AI Memory candidates: vector search failed: %v; Russian full-text search failed: %w", vectorErr, ftsErr)
	}
	if ftsErr != nil {
		if len(vectorResults) > 0 {
			return vectorResults, "pgvector", nil
		}
		return nil, "", fmt.Errorf("retrieve AI Memory candidates by Russian full text: %w", ftsErr)
	}
	merged := mergeMemoryCandidates(ftsResults, vectorResults, limit)
	switch {
	case len(ftsResults) > 0 && len(vectorResults) > 0:
		return merged, "hybrid_russian_fts_pgvector", nil
	case len(vectorResults) > 0:
		return merged, "pgvector", nil
	case len(ftsResults) > 0 && vectorEnabled:
		return merged, "hybrid_fallback_russian_or", nil
	default:
		return merged, "full_text_russian_or", nil
	}
}

func mergeMemoryCandidates(preferred, fallback []MemoryCandidate, limit int) []MemoryCandidate {
	out := make([]MemoryCandidate, 0, limit)
	seen := make(map[string]bool, len(preferred)+len(fallback))
	for _, group := range [][]MemoryCandidate{preferred, fallback} {
		for _, item := range group {
			if item.ID == "" || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			if len(out) < limit {
				out = append(out, item)
			}
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

// LoadAuthorizedCandidate is a second, version-checked read. A row that was
// archived, expired or changed after candidate search is not returned.
func (s *MemoryStore) LoadAuthorizedCandidate(ctx context.Context, userID string, candidate MemoryCandidate) (Memory, error) {
	if s == nil || s.DB == nil {
		return Memory{}, errors.New("memory store database is unavailable")
	}
	var memory Memory
	err := s.DB.QueryRowContext(ctx, `
SELECT id::text,memory_type,content,importance,confidence,created_at::text
FROM public.ai_memories
WHERE id=$1::uuid AND user_id=$2 AND status='active'
  AND (expires_at IS NULL OR expires_at>now()) AND updated_at=$3`, candidate.ID, userID, candidate.UpdatedAt).
		Scan(&memory.ID, &memory.Type, &memory.Content, &memory.Importance, &memory.Confidence, &memory.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Memory{}, sql.ErrNoRows
	}
	if err != nil {
		return Memory{}, fmt.Errorf("load authorized AI Memory content: %w", err)
	}
	return memory, nil
}
