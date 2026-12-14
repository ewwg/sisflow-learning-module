-- SisFlow AI Context & Memory System
-- Requires PostgreSQL pgvector extension. Apply once to the application database.
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS public.ai_conversations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id text NOT NULL,
    active_role text NOT NULL DEFAULT 'curator' CHECK (active_role IN ('curator','trainer','psychologist','owner')),
    title text NOT NULL DEFAULT 'Новый диалог',
    state jsonb NOT NULL DEFAULT '{}'::jsonb,
    summary text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    last_message_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_ai_conversations_user_recent ON public.ai_conversations(user_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS public.ai_conversation_messages (
    id bigserial PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES public.ai_conversations(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('user','assistant','system')),
    content text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    token_estimate integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_ai_messages_conversation_time ON public.ai_conversation_messages(conversation_id, created_at, id);

CREATE TABLE IF NOT EXISTS public.ai_memories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id text NOT NULL,
    memory_type text NOT NULL CHECK (memory_type IN ('fact','preference','goal','agreement','experience','state')),
    content text NOT NULL,
    normalized_key text NOT NULL DEFAULT '',
    importance smallint NOT NULL DEFAULT 3 CHECK (importance BETWEEN 1 AND 5),
    confidence real NOT NULL DEFAULT 0.8 CHECK (confidence >= 0 AND confidence <= 1),
    source_conversation_id uuid REFERENCES public.ai_conversations(id) ON DELETE SET NULL,
    source_message_id bigint REFERENCES public.ai_conversation_messages(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','superseded','archived')),
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_ai_memories_user_active ON public.ai_memories(user_id, status, importance DESC, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_memories_fts ON public.ai_memories USING gin (to_tsvector('simple', content));

CREATE TABLE IF NOT EXISTS public.ai_memory_embeddings (
    memory_id uuid PRIMARY KEY REFERENCES public.ai_memories(id) ON DELETE CASCADE,
    embedding vector(1536) NOT NULL,
    embedding_model text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_ai_memory_embeddings_hnsw ON public.ai_memory_embeddings USING hnsw (embedding vector_cosine_ops);

CREATE TABLE IF NOT EXISTS public.ai_retrieval_audit (
    id bigserial PRIMARY KEY,
    user_id text NOT NULL,
    conversation_id uuid REFERENCES public.ai_conversations(id) ON DELETE SET NULL,
    query_text text NOT NULL,
    result_memory_ids uuid[] NOT NULL DEFAULT '{}',
    retrieval_mode text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_ai_retrieval_audit_user_time ON public.ai_retrieval_audit(user_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS uq_ai_memories_user_key_active ON public.ai_memories(user_id, normalized_key) WHERE status='active' AND normalized_key<>'';
