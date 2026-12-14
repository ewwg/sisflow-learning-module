-- Improve Russian-language full-text retrieval for AI memories.
-- Safe to apply after 20261205_ai_context_memory.sql.
CREATE INDEX IF NOT EXISTS idx_ai_memories_fts_russian
    ON public.ai_memories USING gin (to_tsvector('russian', content));
