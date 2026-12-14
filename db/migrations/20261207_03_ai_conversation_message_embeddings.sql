-- pgvector semantic index for the complete AI conversation history.
-- Original message content remains in ai_conversation_messages.
CREATE TABLE IF NOT EXISTS public.ai_conversation_message_embeddings (
    message_id bigint PRIMARY KEY
        REFERENCES public.ai_conversation_messages(id) ON DELETE CASCADE,
    embedding vector(1536) NOT NULL,
    embedding_model text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ai_conversation_message_embeddings_hnsw
    ON public.ai_conversation_message_embeddings
    USING hnsw (embedding vector_cosine_ops);
