CREATE TABLE IF NOT EXISTS public.ai_role_initiation_state (
    user_id text NOT NULL DEFAULT 'local-user',
    role text NOT NULL CHECK (role IN ('owner','curator','trainer','psychologist')),
    last_initiated_at timestamptz NULL,
    last_reason text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role)
);

COMMENT ON TABLE public.ai_role_initiation_state IS
    'Per-role cooldown and last successful autonomous conversation initiation';
