-- Durable cooldown and deduplication state for autonomous AI initiatives.
-- Current deployment is single-user: one cooldown per trigger prevents repeat
-- prompts across separate activity sessions.
CREATE TABLE IF NOT EXISTS public.ai_proactivity_state (
    user_id TEXT NOT NULL DEFAULT 'local-user',
    session_id TEXT NOT NULL,
    trigger_code TEXT NOT NULL,
    cooldown_until TIMESTAMPTZ NOT NULL,
    last_candidate_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_event_id TEXT,
    last_intervention_id UUID REFERENCES public.ai_interventions(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, trigger_code)
);

CREATE INDEX IF NOT EXISTS idx_ai_proactivity_state_cooldown
    ON public.ai_proactivity_state (cooldown_until);
