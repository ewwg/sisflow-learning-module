-- SisFlow Stage 7 — user-operation authorization readiness audit.
-- READ ONLY. Run only after migrations 20261227_03 and 20261227_04 in an
-- isolated test database. This script does not mutate constraints, policies or pins.

WITH checks AS (
    SELECT 'access constraint tables'::text AS check_name,
           (to_regclass('public.access_control_constraints') IS NOT NULL
            AND to_regclass('public.access_control_constraint_rules') IS NOT NULL
            AND to_regclass('public.access_control_constraint_events') IS NOT NULL) AS passed,
           'constraints, rules and append-only event tables exist'::text AS details
    UNION ALL
    SELECT 'atomic supersession guard',
           to_regclass('public.access_control_constraints_one_active_replacement_idx') IS NOT NULL
           AND EXISTS (
               SELECT 1 FROM pg_trigger
               WHERE tgname='trg_access_control_constraints_close_predecessor'
                 AND NOT tgisinternal
           ),
           'partial unique index and predecessor-closing trigger exist'
    UNION ALL
    SELECT 'exact selector constraint',
           EXISTS (
               SELECT 1 FROM pg_constraint
               WHERE conrelid=to_regclass('public.access_control_constraint_rules')
                 AND conname='access_control_constraint_rules_exact_selector'
           ),
           'exact selector cannot use the reserved wildcard value'
    UNION ALL
    SELECT 'published user-operation policy',
           EXISTS (
               SELECT 1 FROM public.policy_registry_documents
               WHERE policy_id='sisflow-user-operation-access'
                 AND version=1 AND status='published'
                 AND document->>'scope'='user.operation.access'
           ),
           'dedicated Stage 7 policy v1 is published'
    UNION ALL
    SELECT 'approved access-control facts',
           (SELECT count(*)=3
            FROM public.policy_registry_fact_definitions
            WHERE fact_key IN (
                'access_control.explicit_deny',
                'access_control.allowlist_applies',
                'access_control.in_allowlist'
            ) AND value_type='boolean'
              AND owner='access-control-constraint-provider'
              AND normative_status='approved' AND status='active'),
           'all three server-owned facts are active and approved'
    UNION ALL
    SELECT 'normalized Rule Set',
           EXISTS (
               SELECT 1 FROM public.policy_registry_rule_sets
               WHERE rule_set_id='sisflow-user-operation-access.default'
                 AND version=1
                 AND policy_id='sisflow-user-operation-access'
                 AND policy_version=1
                 AND decision_type_id='user.operation.access'
                 AND scope='user.operation.access'
           ) AND (
               SELECT count(*)=4 FROM public.policy_registry_rules
               WHERE rule_set_id='sisflow-user-operation-access.default'
                 AND rule_set_version=1
           ),
           'published Rule Set v1 has its four normalized rules'
)
SELECT check_name,
       CASE WHEN passed THEN 'PASS' ELSE 'FAIL' END AS status,
       details
FROM checks
ORDER BY check_name;
