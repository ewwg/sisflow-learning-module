-- Separate conversation lifecycle from the legacy storage/archive status.
-- No timeout, automatic conduct classification or penalty calculation is introduced.
ALTER TABLE public.ai_conversations
    ADD COLUMN IF NOT EXISTS lifecycle_status text;

-- Existing open conversations are active. Legacy archived rows retain an
-- unknown lifecycle state rather than being incorrectly labelled completed.
UPDATE public.ai_conversations
SET lifecycle_status='active'
WHERE status='active' AND lifecycle_status IS NULL;

ALTER TABLE public.ai_conversations
    ALTER COLUMN lifecycle_status SET DEFAULT 'active';

ALTER TABLE public.ai_conversations
    DROP CONSTRAINT IF EXISTS ai_conversations_lifecycle_status_check;

ALTER TABLE public.ai_conversations
    ADD CONSTRAINT ai_conversations_lifecycle_status_check
    CHECK (lifecycle_status IS NULL OR lifecycle_status IN ('active','completed','interrupted'));

COMMENT ON COLUMN public.ai_conversations.status IS
    'Legacy storage state (active/archived); it is not the contact lifecycle.';
COMMENT ON COLUMN public.ai_conversations.lifecycle_status IS
    'Contact lifecycle: active, completed, interrupted. NULL is retained for legacy archived records whose terminal outcome is unknown.';
