-- Russian full-text fallback for on-demand search over prior AI conversations.
-- Source messages remain authoritative in ai_conversation_messages.
CREATE INDEX IF NOT EXISTS idx_ai_conversation_messages_fts_ru
    ON public.ai_conversation_messages
    USING gin (to_tsvector('russian', content));
