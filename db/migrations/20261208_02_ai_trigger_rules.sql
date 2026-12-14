-- Configurable Event -> Trigger -> Action -> AI Role relation.
CREATE TABLE IF NOT EXISTS public.ai_trigger_rules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type text NOT NULL,
    trigger_code text NOT NULL UNIQUE,
    conditions jsonb NOT NULL DEFAULT '{}'::jsonb,
    action_type text NOT NULL,
    target_role text NOT NULL CHECK (target_role IN ('curator','trainer','psychologist','owner')),
    priority integer NOT NULL DEFAULT 100,
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- One pilot rule: repeated failures in the same exercise notify the Trainer
-- only after the current answer has been evaluated.
INSERT INTO public.ai_trigger_rules
    (event_type, trigger_code, conditions, action_type, target_role, priority, enabled)
VALUES
    ('learning_attempt_completed', 'repeated_exercise_failure',
     '{"min_evaluations":6,"lookback_minutes":60}'::jsonb,
     'analyze_and_initiate_dialogue', 'trainer', 100, true)
ON CONFLICT (trigger_code) DO UPDATE
SET event_type=EXCLUDED.event_type,
    conditions=EXCLUDED.conditions,
    action_type=EXCLUDED.action_type,
    target_role=EXCLUDED.target_role,
    priority=EXCLUDED.priority,
    enabled=EXCLUDED.enabled,
    updated_at=now();

CREATE INDEX IF NOT EXISTS idx_ai_trigger_rules_event_enabled
    ON public.ai_trigger_rules(event_type, enabled, priority DESC);


-- Idempotency: one trigger execution per exercise and activity session.
CREATE TABLE IF NOT EXISTS public.ai_trigger_dispatch_state (
    session_id text NOT NULL,
    exercise_id text NOT NULL,
    trigger_code text NOT NULL REFERENCES public.ai_trigger_rules(trigger_code) ON DELETE CASCADE,
    dispatched_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, exercise_id, trigger_code)
);
