-- Stage 7: seed the built-in AI-role command allowlists from the latest
-- published SisFlow Governance Policy Graph. This is a one-time migration of
-- empty system-role lists; it does not overwrite administrator configuration.
-- Runtime authorization still requires an independent Policy Graph allow.

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM public.governance_graph_definitions
        WHERE graph_type = 'policy'
          AND graph_id = 'sisflow-ai-governance-policy'
          AND status = 'published'
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy graph is required before stage 7 migration';
    END IF;
END $$;

WITH latest_policy AS (
    SELECT definition
    FROM public.governance_graph_definitions
    WHERE graph_type = 'policy'
      AND graph_id = 'sisflow-ai-governance-policy'
      AND status = 'published'
    ORDER BY version DESC
    LIMIT 1
), role_permissions AS (
    SELECT
        r.role_id,
        COALESCE(
            jsonb_agg(DISTINCT rule.value->>'command' ORDER BY rule.value->>'command')
                FILTER (WHERE rule.value->>'effect' = 'allow'
                    AND NULLIF(rule.value->>'command', '') IS NOT NULL),
            '[]'::jsonb
        ) AS permissions
    FROM public.ai_roles r
    CROSS JOIN latest_policy p
    LEFT JOIN LATERAL jsonb_array_elements(COALESCE(p.definition->'rules', '[]'::jsonb)) AS rule(value)
        ON rule.value->>'subject_role' = r.role_id
    WHERE r.is_system = TRUE
    GROUP BY r.role_id
)
UPDATE public.ai_roles r
SET permissions = rp.permissions,
    updated_at = now()
FROM role_permissions rp
WHERE r.role_id = rp.role_id
  AND r.is_system = TRUE
  AND r.permissions = '[]'::jsonb;

COMMENT ON COLUMN public.ai_roles.permissions IS
    'Additional Governance command allowlist. A command executes only when both this list and the pinned Governance Policy Graph allow it. Empty array denies all Governance commands.';
