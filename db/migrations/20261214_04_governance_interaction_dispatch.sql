-- Durable delivery queue for AI-to-AI Governance interactions.
CREATE TABLE IF NOT EXISTS public.governance_interaction_dispatch (
    interaction_id UUID PRIMARY KEY REFERENCES public.governance_interactions(id) ON DELETE RESTRICT,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending','processing','completed','skipped','failed')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_until TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_governance_interaction_dispatch_pending
    ON public.governance_interaction_dispatch(status, available_at, created_at)
    WHERE status IN ('pending','processing');

-- A participant may submit at most one direct reply to a particular interaction.
-- This makes reply creation safe across worker retries and process restarts.
CREATE UNIQUE INDEX IF NOT EXISTS uq_governance_interaction_reply_sender
    ON public.governance_interactions(related_id, sender_id)
    WHERE related_id IS NOT NULL;

-- Backfill interactions created before the delivery worker was deployed.
INSERT INTO public.governance_interaction_dispatch(interaction_id)
SELECT id FROM public.governance_interactions
ON CONFLICT (interaction_id) DO NOTHING;

-- Durable conversation idempotency for interaction retries.
CREATE UNIQUE INDEX IF NOT EXISTS uq_ai_conversations_governance_interaction
    ON public.ai_conversations ((state->'governance_interaction'->>'interaction_id'))
    WHERE state ? 'governance_interaction';

CREATE UNIQUE INDEX IF NOT EXISTS uq_ai_conversation_messages_idempotency
    ON public.ai_conversation_messages(conversation_id, (metadata->>'idempotency_key'))
    WHERE metadata ? 'idempotency_key';
