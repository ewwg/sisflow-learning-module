-- READ-ONLY Stage 7.3 readiness audit.
SELECT
    'access constraint resource types include course, module, exercise and material' AS check_name,
    CASE WHEN EXISTS (
        SELECT 1
        FROM pg_constraint c
        WHERE c.conrelid = 'public.access_control_constraint_rules'::regclass
          AND c.conname = 'access_control_constraint_rules_resource_type_check'
          AND pg_get_constraintdef(c.oid) LIKE '%ai_role%'
          AND pg_get_constraintdef(c.oid) LIKE '%conversation%'
          AND pg_get_constraintdef(c.oid) LIKE '%course%'
          AND pg_get_constraintdef(c.oid) LIKE '%module%'
          AND pg_get_constraintdef(c.oid) LIKE '%exercise%'
          AND pg_get_constraintdef(c.oid) LIKE '%material%'
    ) THEN 'PASS' ELSE 'FAIL' END AS status,
    'Existing resource types are retained; course, module, exercise and material are added' AS details
UNION ALL
SELECT
    'published shared user-operation Rule Set v3 remains authoritative',
    CASE WHEN EXISTS (
        SELECT 1
        FROM public.policy_registry_documents d
        JOIN public.policy_registry_rule_sets rs
          ON rs.policy_id=d.policy_id AND rs.policy_version=d.version
        WHERE d.policy_id='sisflow-user-operation-access'
          AND d.version=3 AND d.status='published'
          AND rs.rule_set_id='sisflow-user-operation-access.default'
          AND rs.version=3 AND rs.decision_type_id='user.operation.access'
          AND rs.scope='user.operation.access'
    ) THEN 'PASS' ELSE 'FAIL' END,
    'No second evaluator or new Policy Registry version is introduced'
UNION ALL
SELECT
    'access constraint append-only audit trigger remains installed',
    CASE WHEN EXISTS (
        SELECT 1
        FROM pg_trigger t
        WHERE t.tgrelid='public.access_control_constraint_events'::regclass
          AND t.tgname='trg_access_control_events_immutable'
          AND NOT t.tgisinternal
          AND t.tgenabled <> 'D'
    ) THEN 'PASS' ELSE 'FAIL' END,
    'Stage 7.3 changes only the resource type CHECK; audit events remain protected';
