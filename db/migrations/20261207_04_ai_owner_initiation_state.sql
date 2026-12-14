CREATE TABLE IF NOT EXISTS public.ai_owner_initiation_state (
    user_id text PRIMARY KEY,
    last_initiated_at timestamptz NULL,
    last_reason text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE public.ai_owner_initiation_state IS
    'Cooldown and last successful autonomous conversation initiation by AI Owner';
