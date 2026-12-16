-- Returned assignments are held until the assignee explicitly starts rework.
ALTER TABLE public.governance_assignment_dispatch
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_status_check;

ALTER TABLE public.governance_assignment_dispatch
    ADD CONSTRAINT governance_assignment_dispatch_status_check
    CHECK (status IN (
        'pending',
        'processing',
        'awaiting_user',
        'awaiting_rework',
        'awaiting_review',
        'waiting_resolution',
        'not_dispatchable',
        'completed',
        'failed',
        'execution_started'
    ));
