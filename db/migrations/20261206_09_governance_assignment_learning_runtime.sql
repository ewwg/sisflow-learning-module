-- Learning Runtime hand-off for Governance assignments.
ALTER TABLE public.governance_assignments
    ADD COLUMN IF NOT EXISTS execution_spec JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE OR REPLACE FUNCTION public.governance_assignment_identity_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.directive_id IS DISTINCT FROM NEW.directive_id
       OR OLD.process_id IS DISTINCT FROM NEW.process_id
       OR OLD.assigned_to IS DISTINCT FROM NEW.assigned_to
       OR OLD.title IS DISTINCT FROM NEW.title
       OR OLD.instructions IS DISTINCT FROM NEW.instructions
       OR OLD.execution_spec IS DISTINCT FROM NEW.execution_spec
       OR OLD.created_by IS DISTINCT FROM NEW.created_by
       OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
        RAISE EXCEPTION 'governance assignment identity/content is immutable';
    END IF;
    IF OLD.status IN ('completed','cancelled') AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'completed/cancelled assignment cannot be reopened';
    END IF;
    RETURN NEW;
END;
$$;

ALTER TABLE public.governance_assignment_dispatch
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_status_check;
ALTER TABLE public.governance_assignment_dispatch
    ADD CONSTRAINT governance_assignment_dispatch_status_check
    CHECK (status IN ('pending','processing','execution_started','awaiting_review','waiting_resolution','not_dispatchable','failed','completed'));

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
        'dispatch_retry_scheduled'
    ));


-- Assignment state transitions are resolved by the process-pinned Workflow Graph.
-- Remove the legacy SQL transition matrix so it cannot contradict the graph.
DROP TRIGGER IF EXISTS trg_governance_assignment_transition_guard ON public.governance_assignments;
