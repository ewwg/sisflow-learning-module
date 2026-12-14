-- Governance execution-cycle hardening.
-- A return or blocker resolution starts a new execution_id; retain an explicit
-- append-only dispatch event for the new cycle.
ALTER TABLE public.governance_assignment_dispatch_events
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_events_event_type_check;

ALTER TABLE public.governance_assignment_dispatch_events
    ADD CONSTRAINT governance_assignment_dispatch_events_event_type_check
    CHECK (event_type IN (
        'dispatch_execution_started',
        'dispatch_awaiting_review',
        'dispatch_waiting_resolution',
        'dispatch_not_dispatchable',
        'dispatch_failed',
        'dispatch_retry_scheduled',
        'dispatch_execution_restarted'
    ));

CREATE INDEX IF NOT EXISTS idx_governance_assignment_dispatch_events_execution
    ON public.governance_assignment_dispatch_events(execution_id, created_at, id);
