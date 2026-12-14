-- A Governance assignment is not executable until the assigned participant
-- explicitly acknowledges it and presses Start.
ALTER TABLE public.governance_assignments
    ADD COLUMN IF NOT EXISTS started_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS started_by TEXT;

ALTER TABLE public.governance_assignment_events
    DROP CONSTRAINT IF EXISTS governance_assignment_events_event_type_check;
ALTER TABLE public.governance_assignment_events
    ADD CONSTRAINT governance_assignment_events_event_type_check
    CHECK (event_type IN (
        'assignment_created',
        'assignment_acknowledged',
        'assignment_started',
        'assignment_accepted',
        'assignment_blocked',
        'assignment_unblocked',
        'clarification_requested',
        'assignment_clarification_resolved',
        'result_submitted',
        'result_accepted',
        'result_returned',
        'assignment_cancelled'
    ));

ALTER TABLE public.governance_assignment_dispatch
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_status_check;
ALTER TABLE public.governance_assignment_dispatch
    ADD CONSTRAINT governance_assignment_dispatch_status_check
    CHECK (status IN (
        'awaiting_user', 'pending', 'processing', 'execution_started',
        'awaiting_review', 'waiting_resolution', 'not_dispatchable',
        'failed', 'completed'
    ));
ALTER TABLE public.governance_assignment_dispatch
    ALTER COLUMN status SET DEFAULT 'awaiting_user';

-- Preserve sessions that the legacy worker had already launched before this
-- gate existed. New UI links can resume those stable execution IDs.
UPDATE public.governance_assignments a
SET started_at=COALESCE((
        SELECT MIN(e.created_at)
        FROM public.governance_assignment_dispatch_events e
        WHERE e.assignment_id=a.id AND e.event_type='dispatch_execution_started'
    ), a.updated_at),
    started_by='legacy_dispatch'
FROM public.governance_assignment_dispatch d
WHERE d.assignment_id=a.id
  AND d.status='execution_started'
  AND a.started_at IS NULL;

-- Stop the old Dispatch worker before applying this migration. Not-yet-started
-- pending/processing rows are gated; the new worker also checks started_at.
UPDATE public.governance_assignment_dispatch d
SET status='awaiting_user', locked_until=NULL, updated_at=now()
FROM public.governance_assignments a
WHERE a.id=d.assignment_id
  AND a.started_at IS NULL
  AND d.status IN ('pending','processing');

CREATE INDEX IF NOT EXISTS idx_governance_assignment_dispatch_user_gate
    ON public.governance_assignment_dispatch(status, available_at)
    WHERE status IN ('awaiting_user','pending');
