-- Scheduling is deliberately separated from immutable assignment identity.
ALTER TABLE public.governance_assignments
    ADD COLUMN IF NOT EXISTS deadline_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS estimated_duration_minutes INTEGER;

ALTER TABLE public.governance_assignments
    DROP CONSTRAINT IF EXISTS governance_assignments_estimated_duration_check;
ALTER TABLE public.governance_assignments
    ADD CONSTRAINT governance_assignments_estimated_duration_check
    CHECK (estimated_duration_minutes IS NULL OR estimated_duration_minutes BETWEEN 1 AND 10080);

CREATE TABLE IF NOT EXISTS public.governance_assignment_schedule_slots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    assignment_id UUID NOT NULL REFERENCES public.governance_assignments(id) ON DELETE RESTRICT,
    starts_at TIMESTAMPTZ NOT NULL,
    duration_minutes INTEGER NOT NULL CHECK (duration_minutes BETWEEN 1 AND 1440),
    schedule_mode TEXT NOT NULL DEFAULT 'recommended' CHECK (schedule_mode IN ('fixed','recommended')),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (starts_at + make_interval(mins => duration_minutes) > starts_at)
);
CREATE INDEX IF NOT EXISTS idx_governance_assignment_slots_start
    ON public.governance_assignment_schedule_slots(starts_at, assignment_id);
CREATE INDEX IF NOT EXISTS idx_governance_assignment_slots_assignment
    ON public.governance_assignment_schedule_slots(assignment_id, starts_at);

CREATE TABLE IF NOT EXISTS public.governance_assignment_schedule_events (
    id BIGSERIAL PRIMARY KEY,
    assignment_id UUID NOT NULL REFERENCES public.governance_assignments(id) ON DELETE RESTRICT,
    slot_id UUID REFERENCES public.governance_assignment_schedule_slots(id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (event_type IN ('slot_created','slot_cancelled','deadline_changed')),
    actor_id TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_assignment_schedule_events
    ON public.governance_assignment_schedule_events(assignment_id, created_at, id);

CREATE OR REPLACE FUNCTION public.governance_assignment_schedule_event_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance assignment schedule events are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_assignment_schedule_event_immutable
    ON public.governance_assignment_schedule_events;
CREATE TRIGGER trg_governance_assignment_schedule_event_immutable
    BEFORE UPDATE OR DELETE ON public.governance_assignment_schedule_events
    FOR EACH ROW EXECUTE FUNCTION public.governance_assignment_schedule_event_immutable();
