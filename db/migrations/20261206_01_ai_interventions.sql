-- Durable, user-visible proposals from the AI Initiation Engine.
-- Pending proposals are deduplicated per conversation/role/trigger.
CREATE TABLE IF NOT EXISTS public.ai_interventions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id text NOT NULL,
    conversation_id uuid NULL REFERENCES public.ai_conversations(id) ON DELETE SET NULL,
    trigger_code text NOT NULL,
    role text NOT NULL CHECK (role IN ('curator','trainer','psychologist','owner')),
    priority text NOT NULL CHECK (priority IN ('low','normal','high')),
    title text NOT NULL,
    message text NOT NULL,
    reason text NOT NULL,
    evidence jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','accepted','dismissed','completed')),
    fingerprint text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_interventions_pending_fingerprint
    ON public.ai_interventions(fingerprint) WHERE status='pending';
CREATE INDEX IF NOT EXISTS idx_ai_interventions_user_created
    ON public.ai_interventions(user_id,created_at DESC);
