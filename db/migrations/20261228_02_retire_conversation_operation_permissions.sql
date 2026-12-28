BEGIN;

-- Retire the parallel conversation-operation permission registry.
-- Preserve every currently effective administrative denial by translating it
-- into the canonical access-constraint domain, which is evaluated by the
-- published user.operation.access Rule Set. Historical permission and audit
-- rows are intentionally retained unchanged.

DO $$
BEGIN
    IF to_regclass('public.conversation_operation_permissions') IS NULL THEN
        RAISE EXCEPTION 'conversation_operation_permissions is missing; refusing an incomplete retirement';
    END IF;
    IF to_regclass('public.access_control_constraints') IS NULL
       OR to_regclass('public.access_control_constraint_rules') IS NULL THEN
        RAISE EXCEPTION 'Stage 7 access-control constraint tables are required before retiring conversation permissions';
    END IF;
END $$;

SELECT set_config('sisflow.actor_id', 'migration-conversation-permission-retirement', true);

CREATE TEMP TABLE _sisflow_legacy_conversation_denials ON COMMIT DROP AS
SELECT operation_id,
       'Imported legacy conversation operation denial: ' || operation_id AS reason
FROM public.conversation_operation_permissions
WHERE decision = 'not_allowed';

-- Create one immutable-after-activation constraint per denied operation.
-- It applies to both AI-role and conversation resources, matching the scope
-- of the retired global operation toggle.
INSERT INTO public.access_control_constraints
    (subject_kind, subject_id, issued_by, reason, valid_from)
SELECT 'user', 'local-user', 'migration-conversation-permission-retirement', d.reason, now()
FROM _sisflow_legacy_conversation_denials d
WHERE NOT EXISTS (
    SELECT 1
    FROM public.access_control_constraints c
    WHERE c.subject_kind = 'user'
      AND c.subject_id = 'local-user'
      AND c.issued_by = 'migration-conversation-permission-retirement'
      AND c.reason = d.reason
);

CREATE TEMP TABLE _sisflow_imported_conversation_constraints ON COMMIT DROP AS
SELECT d.operation_id, c.id AS constraint_id
FROM _sisflow_legacy_conversation_denials d
JOIN public.access_control_constraints c
  ON c.subject_kind = 'user'
 AND c.subject_id = 'local-user'
 AND c.issued_by = 'migration-conversation-permission-retirement'
 AND c.reason = d.reason;

INSERT INTO public.access_control_constraint_rules
    (constraint_id, operation_id, resource_type, selector_type, selector_value, effect)
SELECT imported.constraint_id, imported.operation_id, resource_type, 'all', '*', 'deny'
FROM _sisflow_imported_conversation_constraints imported
CROSS JOIN (VALUES ('ai_role'), ('conversation')) AS resources(resource_type)
ON CONFLICT (constraint_id, operation_id, resource_type, selector_type, selector_value, effect) DO NOTHING;

UPDATE public.access_control_constraints c
SET status = 'active', activated_at = now()
WHERE c.id IN (SELECT constraint_id FROM _sisflow_imported_conversation_constraints)
  AND c.status = 'draft';

DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM _sisflow_legacy_conversation_denials d
        WHERE NOT EXISTS (
            SELECT 1
            FROM public.access_control_constraints c
            JOIN public.access_control_constraint_rules r ON r.constraint_id = c.id
            WHERE c.subject_kind = 'user'
              AND c.subject_id = 'local-user'
              AND c.issued_by = 'migration-conversation-permission-retirement'
              AND c.reason = d.reason
              AND c.status = 'active'
              AND r.operation_id = d.operation_id
              AND r.effect = 'deny'
              AND r.selector_type = 'all'
              AND r.selector_value = '*'
              AND r.resource_type IN ('ai_role', 'conversation')
            GROUP BY c.id
            HAVING count(DISTINCT r.resource_type) = 2
        )
    ) THEN
        RAISE EXCEPTION 'one or more legacy conversation denials were not imported as active access constraints';
    END IF;
END $$;

COMMENT ON TABLE public.conversation_operation_permissions IS
    'Retired legacy registry. Runtime authorization is evaluated by Policy Registry/AuthorizationService; historical rows are retained and current denials were imported into access_control_constraints by migration 20261228_02.';
COMMENT ON TABLE public.conversation_operation_permission_audit IS
    'Historical append-only audit for the retired conversation-operation registry; retained unchanged and no longer consulted by runtime authorization.';

COMMIT;
