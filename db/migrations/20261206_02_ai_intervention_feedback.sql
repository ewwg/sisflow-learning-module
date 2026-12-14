-- Immutable lifecycle and user-feedback log for AI interventions.
CREATE TABLE IF NOT EXISTS public.ai_intervention_events (
    id BIGSERIAL PRIMARY KEY,
    intervention_id UUID NOT NULL REFERENCES public.ai_interventions(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('proposal_created','status_changed','feedback_submitted')),
    actor TEXT NOT NULL DEFAULT 'user' CHECK (actor IN ('system','user')),
    from_status TEXT,
    to_status TEXT,
    usefulness SMALLINT CHECK (usefulness BETWEEN 1 AND 5),
    comment TEXT CHECK (comment IS NULL OR length(comment) <= 1000),
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_ai_intervention_events_intervention
    ON public.ai_intervention_events(intervention_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_intervention_events_proposal_created
    ON public.ai_intervention_events(intervention_id)
    WHERE event_type='proposal_created';
