-- Separate role identity from user-facing and Governance execution instructions.
-- Governance Policy Graph remains authoritative for permissions and decisions.
BEGIN;

ALTER TABLE public.ai_roles
    ADD COLUMN IF NOT EXISTS chat_instructions text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS governance_instructions text NOT NULL DEFAULT '';

-- Preserve the existing complete prompt as chat instructions. The Owner's
-- Governance section is split using the exact heading in owner_governance.md.
DO $migration$
DECLARE
    governance_heading constant text := E'\n\n## Обязательный порядок Governance-делегирования';
BEGIN
    UPDATE public.ai_roles
    SET
        chat_instructions = CASE
            WHEN btrim(chat_instructions) <> '' THEN chat_instructions
            WHEN role_id = 'owner' AND strpos(description, governance_heading) > 0
                THEN btrim(left(description, strpos(description, governance_heading) - 1))
            ELSE description
        END,
        governance_instructions = CASE
            WHEN btrim(governance_instructions) <> '' THEN governance_instructions
            WHEN role_id = 'owner' AND strpos(description, governance_heading) > 0
                THEN btrim(substr(description, strpos(description, governance_heading) + 2))
            ELSE governance_instructions
        END,
        description = 'Роль «' || name || '» в SisFlow.'
    WHERE btrim(chat_instructions) = '';
END
$migration$;

COMMENT ON COLUMN public.ai_roles.description IS
    'Human-readable description of role identity; not executable instructions.';
COMMENT ON COLUMN public.ai_roles.chat_instructions IS
    'Instructions used only in user-facing AI chat.';
COMMENT ON COLUMN public.ai_roles.governance_instructions IS
    'Optional role-specific instructions used only by Governance AI execution. The shared Governance execution contract applies when this field is empty.';

COMMIT;
