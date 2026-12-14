-- Prevent duplicate assignment/result messages when Dispatch retries an execution.
CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_conversation_messages_idempotency
    ON public.ai_conversation_messages (conversation_id, (metadata->>'idempotency_key'))
    WHERE metadata ? 'idempotency_key';
