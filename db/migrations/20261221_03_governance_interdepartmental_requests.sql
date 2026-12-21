-- Business lifecycle for requests exchanged between department heads.
-- The source governance_interactions table remains immutable and append-only.
CREATE TABLE IF NOT EXISTS public.governance_interaction_requests (
    interaction_id UUID PRIMARY KEY REFERENCES public.governance_interactions(id) ON DELETE RESTRICT,
    due_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open','accepted','in_progress','responded','declined','overdue','escalated','closed')),
    reviewed_at TIMESTAMPTZ,
    responded_at TIMESTAMPTZ,
    response_interaction_id UUID REFERENCES public.governance_interactions(id) ON DELETE RESTRICT,
    decline_reason TEXT,
    overdue_at TIMESTAMPTZ,
    escalated_at TIMESTAMPTZ,
    closed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (response_interaction_id IS NULL OR responded_at IS NOT NULL OR decline_reason IS NOT NULL)
);
CREATE INDEX IF NOT EXISTS idx_governance_interaction_requests_due
    ON public.governance_interaction_requests(due_at, interaction_id)
    WHERE status IN ('open','accepted','in_progress');

CREATE TABLE IF NOT EXISTS public.governance_interaction_request_events (
    id BIGSERIAL PRIMARY KEY,
    interaction_id UUID NOT NULL REFERENCES public.governance_interaction_requests(interaction_id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (event_type IN ('created','reviewed','accepted','in_progress','responded','declined','overdue','escalated','closed')),
    actor_id TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_interaction_request_events_history
    ON public.governance_interaction_request_events(interaction_id, created_at, id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_governance_interaction_request_event_type
    ON public.governance_interaction_request_events(interaction_id, event_type);
CREATE OR REPLACE FUNCTION public.governance_interaction_request_event_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'Governance interaction request events are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_interaction_request_event_immutable
    ON public.governance_interaction_request_events;
CREATE TRIGGER trg_governance_interaction_request_event_immutable
    BEFORE UPDATE OR DELETE ON public.governance_interaction_request_events
    FOR EACH ROW EXECUTE FUNCTION public.governance_interaction_request_event_immutable();
