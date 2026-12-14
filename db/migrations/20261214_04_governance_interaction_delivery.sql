-- Durable delivery state is separate from append-only governance_interactions.
CREATE TABLE IF NOT EXISTS public.governance_interaction_deliveries (
    interaction_id UUID PRIMARY KEY REFERENCES public.governance_interactions(id) ON DELETE RESTRICT,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','processing','delivered','failed','skipped')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until TIMESTAMPTZ,
    conversation_id UUID REFERENCES public.ai_conversations(id) ON DELETE SET NULL,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_interaction_deliveries_pending
    ON public.governance_interaction_deliveries(available_at,created_at)
    WHERE status IN ('pending','processing');

-- Existing immutable interaction records are also eligible for first delivery.
INSERT INTO public.governance_interaction_deliveries(interaction_id,status)
SELECT id, CASE WHEN related_id IS NULL THEN 'pending' ELSE 'skipped' END
FROM public.governance_interactions
ON CONFLICT (interaction_id) DO NOTHING;
