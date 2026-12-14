package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type Memory struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	Content    string  `json:"content"`
	Importance int     `json:"importance"`
	Confidence float64 `json:"confidence"`
	CreatedAt  string  `json:"created_at"`
}
type MemoryStore struct{ DB *sql.DB }

func (s *MemoryStore) Save(ctx context.Context, userID, kind, content, conversationID string, messageID int64, importance int, embedding []float64, embeddingModel string) (Memory, error) {
	if s == nil || s.DB == nil {
		return Memory{}, errors.New("memory store database is unavailable")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		userID = defaultContextUserID
	}
	content = strings.TrimSpace(content)
	if len([]rune(content)) < 8 || len([]rune(content)) > 4000 {
		return Memory{}, errors.New("memory content must contain 8 to 4000 characters")
	}
	allowed := map[string]bool{"fact": true, "preference": true, "goal": true, "agreement": true, "experience": true, "state": true}
	if !allowed[kind] {
		kind = "fact"
	}
	if importance < 1 || importance > 5 {
		importance = 3
	}
	key := normalizeMemoryKey(content)
	var id, created string
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Memory{}, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO public.ai_memories(user_id,memory_type,content,normalized_key,importance,confidence,source_conversation_id,source_message_id)
 VALUES($1,$2,$3,$4,$5,0.9,NULLIF($6,'')::uuid,NULLIF($7,0))
 ON CONFLICT DO NOTHING RETURNING id::text,created_at::text`, userID, kind, content, key, importance, conversationID, messageID).Scan(&id, &created)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `UPDATE public.ai_memories SET content=$3,importance=GREATEST(importance,$5),confidence=0.9,status='active',updated_at=now(),source_conversation_id=NULLIF($6,'')::uuid,source_message_id=NULLIF($7,0)
 WHERE user_id=$1 AND normalized_key=$4 AND status='active' RETURNING id::text,created_at::text`, userID, kind, content, key, importance, conversationID, messageID).Scan(&id, &created)
	}
	if err != nil {
		return Memory{}, fmt.Errorf("save AI memory: %w", err)
	}
	if len(embedding) == 1536 && strings.TrimSpace(embeddingModel) != "" {
		vec := vectorLiteral(embedding)
		_, err = tx.ExecContext(ctx, `INSERT INTO public.ai_memory_embeddings(memory_id,embedding,embedding_model) VALUES($1::uuid,$2::vector,$3)
 ON CONFLICT(memory_id) DO UPDATE SET embedding=EXCLUDED.embedding,embedding_model=EXCLUDED.embedding_model,created_at=now()`, id, vec, embeddingModel)
		if err != nil {
			return Memory{}, fmt.Errorf("save memory embedding: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return Memory{}, err
	}
	return Memory{ID: id, Type: kind, Content: content, Importance: importance, Confidence: 0.9, CreatedAt: created}, nil
}

func (s *MemoryStore) Search(ctx context.Context, userID, query string, embedding []float64, limit int) ([]Memory, string, error) {
	// Legacy callers do not identify their vector space, so use lexical search.
	return s.SearchWithModel(ctx, userID, query, nil, "", limit)
}

func (s *MemoryStore) SearchWithModel(ctx context.Context, userID, query string, embedding []float64, embeddingModel string, limit int) ([]Memory, string, error) {
	if s == nil || s.DB == nil {
		return nil, "", errors.New("memory store database is unavailable")
	}
	if limit < 1 || limit > 20 {
		limit = 8
	}

	readRows := func(rows *sql.Rows) ([]Memory, error) {
		defer rows.Close()
		values := make([]Memory, 0)
		for rows.Next() {
			var memory Memory
			if err := rows.Scan(&memory.ID, &memory.Type, &memory.Content, &memory.Importance, &memory.Confidence, &memory.CreatedAt); err != nil {
				return nil, err
			}
			values = append(values, memory)
		}
		return values, rows.Err()
	}

	var vectorResults []Memory
	var vectorErr error
	vectorSearchEnabled := len(embedding) == 1536 && strings.TrimSpace(embeddingModel) != ""
	if vectorSearchEnabled {
		rows, err := s.DB.QueryContext(ctx, `
SELECT m.id::text,m.memory_type,m.content,m.importance,m.confidence,m.created_at::text
FROM public.ai_memories m
JOIN public.ai_memory_embeddings e ON e.memory_id=m.id
WHERE m.user_id=$1 AND m.status='active' AND (m.expires_at IS NULL OR m.expires_at>now())
  AND e.embedding_model=$2
ORDER BY e.embedding <=> $3::vector
LIMIT $4`, userID, strings.TrimSpace(embeddingModel), vectorLiteral(embedding), limit)
		if err != nil {
			vectorErr = err
		} else {
			vectorResults, vectorErr = readRows(rows)
		}
	}

	// Always supplement vector search with Russian lexical retrieval. Learning
	// memories may be newly written, have no embedding yet, or be an exact
	// topic/skill match that is more useful than a merely semantic neighbour.
	ftsRows, ftsErr := searchMemoriesFullText(ctx, s.DB, userID, query, limit, "russian")
	var ftsResults []Memory
	if ftsErr == nil {
		ftsResults, ftsErr = readRows(ftsRows)
	}

	if vectorErr != nil && ftsErr != nil {
		return nil, "", fmt.Errorf("retrieve AI memories: vector search failed: %v; Russian full-text search failed: %w", vectorErr, ftsErr)
	}
	if ftsErr != nil {
		if len(vectorResults) > 0 {
			return vectorResults, "pgvector", nil
		}
		return nil, "full_text_russian_or", fmt.Errorf("retrieve AI memories by Russian full text: %w", ftsErr)
	}

	merged := mergeMemoryResults(ftsResults, vectorResults, limit)
	switch {
	case len(ftsResults) > 0 && len(vectorResults) > 0:
		return merged, "hybrid_russian_fts_pgvector", nil
	case len(vectorResults) > 0:
		return merged, "pgvector", nil
	case len(ftsResults) > 0 && vectorSearchEnabled:
		return merged, "hybrid_fallback_russian_or", nil
	default:
		return merged, "full_text_russian_or", nil
	}
}

// mergeMemoryResults prioritizes exact Russian lexical matches, then fills the
// remaining slots with semantic neighbours while preserving stable uniqueness.
func mergeMemoryResults(preferred, fallback []Memory, limit int) []Memory {
	if limit < 1 {
		return []Memory{}
	}
	out := make([]Memory, 0, limit)
	seen := make(map[string]struct{}, len(preferred)+len(fallback))
	appendUnique := func(items []Memory) {
		for _, item := range items {
			if item.ID != "" {
				if _, ok := seen[item.ID]; ok {
					continue
				}
				seen[item.ID] = struct{}{}
			}
			if len(out) < limit {
				out = append(out, item)
			}
			if len(out) >= limit {
				return
			}
		}
	}
	appendUnique(preferred)
	if len(out) < limit {
		appendUnique(fallback)
	}
	return out
}

// searchMemoriesFullText uses OR semantics over normalized lexemes. A natural-language
// question contains many words that are absent from a stored memory, so plainto_tsquery
// (which ANDs all terms) is too restrictive. Russian stemming also makes inflected forms
// such as "контрольную фразу" match "контрольная фраза".
func searchMemoriesFullText(ctx context.Context, db *sql.DB, userID, query string, limit int, config string) (*sql.Rows, error) {
	if config != "russian" && config != "simple" {
		config = "russian"
	}
	sqlQuery := `WITH q AS (
 SELECT CASE
   WHEN cardinality(tsvector_to_array(to_tsvector($4::regconfig, $2))) = 0 THEN NULL
   ELSE to_tsquery($4::regconfig, array_to_string(tsvector_to_array(to_tsvector($4::regconfig, $2)), ' | '))
 END AS tsq
)
SELECT m.id::text,m.memory_type,m.content,m.importance,m.confidence,m.created_at::text
FROM public.ai_memories m CROSS JOIN q
WHERE m.user_id=$1 AND m.status='active'
  AND (m.expires_at IS NULL OR m.expires_at>now())
  AND q.tsq IS NOT NULL
  AND to_tsvector($4::regconfig, m.content) @@ q.tsq
ORDER BY ts_rank_cd(to_tsvector($4::regconfig, m.content), q.tsq) DESC,
         m.importance DESC, m.updated_at DESC
LIMIT $3`
	return db.QueryContext(ctx, sqlQuery, userID, query, limit, config)
}

func vectorLiteral(v []float64) string {
	b, _ := json.Marshal(v)
	return strings.ReplaceAll(strings.ReplaceAll(string(b), " ", ""), "\"", "")
}
func normalizeMemoryKey(s string) string { s = strings.ToLower(strings.TrimSpace(s)); return s }

func (s *MemoryStore) List(ctx context.Context, userID string, limit int) ([]Memory, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("memory store database is unavailable")
	}
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id::text,memory_type,content,importance,confidence,created_at::text FROM public.ai_memories WHERE user_id=$1 AND status='active' ORDER BY importance DESC,updated_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list AI memories: %w", err)
	}
	defer rows.Close()
	out := []Memory{}
	for rows.Next() {
		var m Memory
		if err := rows.Scan(&m.ID, &m.Type, &m.Content, &m.Importance, &m.Confidence, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *MemoryStore) Delete(ctx context.Context, userID, memoryID string) error {
	if s == nil || s.DB == nil {
		return errors.New("memory store database is unavailable")
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE public.ai_memories SET status='archived',updated_at=now() WHERE id=$1::uuid AND user_id=$2 AND status='active'`, memoryID, userID)
	if err != nil {
		return fmt.Errorf("archive AI memory: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *MemoryStore) RecordRetrieval(ctx context.Context, userID, conversationID, query, mode string, memories []Memory) error {
	if s == nil || s.DB == nil {
		return errors.New("memory store database is unavailable")
	}
	ids := make([]string, 0, len(memories))
	for _, m := range memories {
		ids = append(ids, m.ID)
	}
	raw, _ := json.Marshal(ids)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO public.ai_retrieval_audit(user_id,conversation_id,query_text,result_memory_ids,retrieval_mode)
	VALUES($1,NULLIF($2,'')::uuid,$3,ARRAY(SELECT jsonb_array_elements_text($4::jsonb)::uuid),$5)`, userID, conversationID, query, string(raw), mode)
	if err != nil {
		return fmt.Errorf("record AI retrieval: %w", err)
	}
	return nil
}
