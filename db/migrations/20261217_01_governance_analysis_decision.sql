-- Explicit, immutable Owner analysis decisions for Governance Workflow v4.
ALTER TABLE public.governance_process_events
    DROP CONSTRAINT IF EXISTS governance_process_events_event_type_check;
ALTER TABLE public.governance_process_events
    ADD CONSTRAINT governance_process_events_event_type_check
    CHECK (event_type IN (
        'process_started','transition_resolved','process_completed',
        'process_blocked','clarification_requested','result_submitted',
        'process_policy_reauthorized','analysis_decision_recorded'
    ));

-- The role catalog is an additional allowlist; the pinned Policy Graph remains
-- authoritative and independently evaluates analysis.decide.
UPDATE public.ai_roles
SET permissions = CASE
    WHEN permissions ? 'analysis.decide' THEN permissions
    ELSE permissions || '["analysis.decide"]'::jsonb
END,
updated_at = now()
WHERE role_id = 'owner' AND enabled = TRUE;
