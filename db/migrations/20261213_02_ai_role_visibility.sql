-- Separate role visibility from the three-field role definition.
-- Technical roles such as Content Provider are not offered as direct chat roles.
BEGIN;

ALTER TABLE public.ai_roles
    ADD COLUMN IF NOT EXISTS is_user_facing boolean NOT NULL DEFAULT true;

UPDATE public.ai_roles
SET is_user_facing = false,
    updated_at = now()
WHERE role_id = 'content_provider';

COMMENT ON COLUMN public.ai_roles.is_user_facing IS
    'Whether the role is offered as a direct user-facing chat role. This is separate system configuration, not part of the three-field role card.';

COMMIT;
