-- Keep one ordinary AI conversation per Governance assignment across execution cycles.
-- Backfill the currently active dispatch cycle before adding the unique key.
UPDATE public.ai_conversations c
SET state = jsonb_set(
    COALESCE(c.state, '{}'::jsonb),
    '{governance_assignment,assignment_id}',
    to_jsonb(d.assignment_id::text),
    true
)
FROM public.governance_assignment_dispatch d
WHERE c.state->'governance_assignment'->>'execution_id' = d.execution_id::text
  AND NOT (COALESCE(c.state, '{}'::jsonb)->'governance_assignment' ? 'assignment_id');

CREATE UNIQUE INDEX IF NOT EXISTS uq_ai_conversations_governance_assignment
ON public.ai_conversations ((state->'governance_assignment'->>'assignment_id'))
WHERE state->'governance_assignment' ? 'assignment_id';

-- A resume is a new dispatch cycle, not a change to the immutable assignment.
ALTER TABLE public.governance_assignment_dispatch_events
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_events_event_type_check;
ALTER TABLE public.governance_assignment_dispatch_events
    ADD CONSTRAINT governance_assignment_dispatch_events_event_type_check
    CHECK (event_type IN (
        'dispatch_execution_started', 'dispatch_awaiting_review',
        'dispatch_waiting_resolution', 'dispatch_not_dispatchable',
        'dispatch_failed', 'dispatch_retry_scheduled',
        'dispatch_execution_restarted', 'dispatch_resumed_after_interaction'
    ));
