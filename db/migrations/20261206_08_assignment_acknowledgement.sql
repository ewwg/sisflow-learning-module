-- Assignment acknowledgement is an audit event, not a lifecycle state transition.
ALTER TABLE public.governance_assignments
    ADD COLUMN IF NOT EXISTS acknowledged_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS acknowledged_by TEXT;

ALTER TABLE public.governance_assignment_events
    DROP CONSTRAINT IF EXISTS governance_assignment_events_event_type_check;
ALTER TABLE public.governance_assignment_events
    ADD CONSTRAINT governance_assignment_events_event_type_check
    CHECK (event_type IN (
        'assignment_created',
        'assignment_acknowledged',
        'assignment_accepted', -- retained only for historical rows
        'assignment_blocked',
        'assignment_unblocked',
        'clarification_requested',
        'assignment_clarification_resolved',
        'result_submitted',
        'result_accepted',
        'result_returned',
        'assignment_cancelled'
    ));

-- New lifecycle path does not enter the legacy `accepted` state.
-- Keep legacy accepted transitions readable for rows created by v1.
CREATE OR REPLACE FUNCTION public.governance_assignment_transition_guard()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status IS NOT DISTINCT FROM OLD.status THEN RETURN NEW; END IF;
    IF OLD.status = 'assigned' AND NEW.status IN ('blocked','clarification_requested','result_submitted','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'accepted' AND NEW.status IN ('blocked','clarification_requested','result_submitted','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'blocked' AND NEW.status IN ('assigned','accepted','clarification_requested','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'clarification_requested' AND NEW.status IN ('assigned','accepted','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'result_submitted' AND NEW.status IN ('completed','assigned','accepted') THEN RETURN NEW; END IF;
    RAISE EXCEPTION 'invalid governance assignment transition: % -> %', OLD.status, NEW.status;
END;
$$;
