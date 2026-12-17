-- Owner-only retry of a terminally failed Governance assignment execution.
-- Publish sisflow-ai-governance-policy@v10 before applying this migration.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM public.governance_graph_definitions
        WHERE graph_type = 'policy'
          AND graph_id = 'sisflow-ai-governance-policy'
          AND version = 10
          AND status = 'published'
          AND EXISTS (
              SELECT 1
              FROM jsonb_array_elements(    COALESCE(definition->'definition'->'rules', '[]'::jsonb)) AS rule(value)
              
              WHERE rule.value->>'subject_role' = 'owner'
                AND rule.value->>'command' = 'assignment.retry_execution'
                AND rule.value->>'effect' = 'allow'
          )
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy@v10 with owner assignment.retry_execution allow rule is required';
    END IF;
END $$;

UPDATE public.ai_roles
SET permissions = CASE
        WHEN permissions ? 'assignment.retry_execution' THEN permissions
        ELSE permissions || '["assignment.retry_execution"]'::jsonb
    END,
    updated_at = now()
WHERE role_id = 'owner' AND enabled = TRUE;
