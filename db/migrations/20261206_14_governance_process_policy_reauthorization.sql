-- Controlled Policy-pin reauthorization. Workflow and Organization pins remain
-- immutable; only the Policy pin can change inside the matching transaction.
CREATE OR REPLACE FUNCTION public.governance_process_graph_version_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    reauthorization_process_id TEXT;
BEGIN
    reauthorization_process_id := current_setting('sisflow.governance_policy_reauthorization_process_id', true);
    IF OLD.graph_type IS DISTINCT FROM NEW.graph_type
       OR OLD.graph_id IS DISTINCT FROM NEW.graph_id
       OR OLD.graph_version IS DISTINCT FROM NEW.graph_version
       OR OLD.organization_graph_type IS DISTINCT FROM NEW.organization_graph_type
       OR OLD.organization_graph_id IS DISTINCT FROM NEW.organization_graph_id
       OR OLD.organization_version IS DISTINCT FROM NEW.organization_version
       OR OLD.created_by IS DISTINCT FROM NEW.created_by
       OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
        RAISE EXCEPTION 'governance process graph identity/version is immutable';
    END IF;
    IF (OLD.policy_graph_type IS DISTINCT FROM NEW.policy_graph_type
        OR OLD.policy_graph_id IS DISTINCT FROM NEW.policy_graph_id
        OR OLD.policy_version IS DISTINCT FROM NEW.policy_version)
       AND reauthorization_process_id IS DISTINCT FROM OLD.id::text THEN
        RAISE EXCEPTION 'governance process Policy pin can only change through authorized reauthorization';
    END IF;
    IF OLD.status IN ('completed','cancelled') AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'completed/cancelled governance process cannot be reopened';
    END IF;
    RETURN NEW;
END;
$$;

ALTER TABLE public.governance_process_events DROP CONSTRAINT IF EXISTS governance_process_events_event_type_check;
ALTER TABLE public.governance_process_events ADD CONSTRAINT governance_process_events_event_type_check
    CHECK (event_type IN ('process_started','transition_resolved','process_completed','process_blocked','clarification_requested','result_submitted','process_policy_reauthorized'));
