-- Policy v11 must be published before enabling the explicit Owner review retry.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM public.governance_graph_definitions
        WHERE graph_type = 'policy'
          AND graph_id = 'sisflow-ai-governance-policy'
          AND version = 11
          AND status = 'published'
          AND EXISTS (
              SELECT 1
              FROM jsonb_array_elements(    COALESCE(definition->'definition'->'rules', '[]'::jsonb)) AS rule(value)
              WHERE rule.value->>'subject_role' = 'owner'
                AND rule.value->>'command' = 'assignment.retry_review'
                AND rule.value->>'effect' = 'allow'
          )
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy@v11 with owner assignment.retry_review allow rule is required';
    END IF;
END $$;

-- Bound Owner review handoff retries independently from assignment execution.
ALTER TABLE public.governance_assignment_dispatch
    ADD COLUMN IF NOT EXISTS review_attempts INTEGER NOT NULL DEFAULT 0;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'governance_assignment_dispatch_review_attempts_check'
          AND conrelid = 'public.governance_assignment_dispatch'::regclass
    ) THEN
        ALTER TABLE public.governance_assignment_dispatch
            ADD CONSTRAINT governance_assignment_dispatch_review_attempts_check
            CHECK (review_attempts >= 0);
    END IF;
END $$;

ALTER TABLE public.governance_assignment_dispatch
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_status_check;
ALTER TABLE public.governance_assignment_dispatch
    ADD CONSTRAINT governance_assignment_dispatch_status_check
    CHECK (status IN (
        'pending', 'processing', 'awaiting_user', 'awaiting_rework',
        'awaiting_review', 'review_failed', 'waiting_resolution',
        'not_dispatchable', 'completed', 'failed', 'execution_started'
    ));

ALTER TABLE public.governance_assignment_dispatch_events
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_events_event_type_check;
ALTER TABLE public.governance_assignment_dispatch_events
    ADD CONSTRAINT governance_assignment_dispatch_events_event_type_check
    CHECK (event_type IN (
        'dispatch_execution_started', 'dispatch_awaiting_review',
        'dispatch_waiting_resolution', 'dispatch_not_dispatchable',
        'dispatch_failed', 'dispatch_retry_scheduled',
        'dispatch_execution_restarted', 'dispatch_resumed_after_interaction',
        'dispatch_review_retry_scheduled', 'dispatch_review_failed',
        'dispatch_review_restarted'
    ));

UPDATE public.ai_roles
SET permissions = CASE
        WHEN permissions ? 'assignment.retry_review' THEN permissions
        ELSE permissions || '["assignment.retry_review"]'::jsonb
    END,
    updated_at = now()
WHERE role_id = 'owner' AND enabled = TRUE;
