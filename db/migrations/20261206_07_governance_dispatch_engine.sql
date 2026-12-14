-- Durable outbox/lease state for Governance Assignment dispatch.
CREATE TABLE IF NOT EXISTS public.governance_assignment_dispatch (
    assignment_id UUID PRIMARY KEY REFERENCES public.governance_assignments(id) ON DELETE RESTRICT,
    execution_id UUID NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','processing','awaiting_review','waiting_resolution','not_dispatchable','failed')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_assignment_dispatch_ready
    ON public.governance_assignment_dispatch(status, available_at, locked_until);

CREATE TABLE IF NOT EXISTS public.governance_assignment_dispatch_events (
    id BIGSERIAL PRIMARY KEY,
    assignment_id UUID NOT NULL REFERENCES public.governance_assignments(id) ON DELETE RESTRICT,
    execution_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('dispatch_awaiting_review','dispatch_waiting_resolution','dispatch_not_dispatchable','dispatch_failed','dispatch_retry_scheduled')),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_assignment_dispatch_events
    ON public.governance_assignment_dispatch_events(assignment_id, created_at, id);
CREATE OR REPLACE FUNCTION public.governance_assignment_dispatch_event_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance assignment dispatch events are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_assignment_dispatch_event_immutable ON public.governance_assignment_dispatch_events;
CREATE TRIGGER trg_governance_assignment_dispatch_event_immutable
    BEFORE UPDATE OR DELETE ON public.governance_assignment_dispatch_events
    FOR EACH ROW EXECUTE FUNCTION public.governance_assignment_dispatch_event_immutable();

-- Every newly created assignment receives one durable dispatch item in the
-- same transaction. Existing assignments are intentionally not auto-dispatched.
CREATE OR REPLACE FUNCTION public.governance_enqueue_assignment_dispatch()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO public.governance_assignment_dispatch(assignment_id) VALUES(NEW.id)
    ON CONFLICT (assignment_id) DO NOTHING;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_enqueue_assignment_dispatch ON public.governance_assignments;
CREATE TRIGGER trg_governance_enqueue_assignment_dispatch
    AFTER INSERT ON public.governance_assignments
    FOR EACH ROW EXECUTE FUNCTION public.governance_enqueue_assignment_dispatch();
