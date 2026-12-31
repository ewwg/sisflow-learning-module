-- SisFlow Stage 7.1 user-operation subject binding readiness audit.
-- READ ONLY. Does not modify policies, constraints, data scopes or audit records.
WITH checks AS (
    SELECT 'historical v1 remains published'::text AS check_name,
           EXISTS (SELECT 1 FROM public.policy_registry_documents
                   WHERE policy_id='sisflow-user-operation-access' AND version=1 AND status='retired') AS passed,
           'v1 document is retained unchanged with retired lifecycle status'::text AS details
    UNION ALL
    SELECT 'sissy policy v2 published',
           EXISTS (SELECT 1 FROM public.policy_registry_documents d
                   WHERE d.policy_id='sisflow-user-operation-access' AND d.version=2
                     AND d.status='published' AND d.document->>'version'='2'
                     AND d.document::text LIKE '%sissy%' AND d.document::text NOT LIKE '%local-user%'),
           'v2 binds user-operation baseline rules to user/sissy'
    UNION ALL
    SELECT 'exact Rule Set v2',
           EXISTS (SELECT 1 FROM public.policy_registry_rule_sets
                   WHERE rule_set_id='sisflow-user-operation-access.default' AND version=2
                     AND policy_id='sisflow-user-operation-access' AND policy_version=2
                     AND decision_type_id='user.operation.access' AND scope='user.operation.access')
           AND (SELECT count(*)=4 FROM public.policy_registry_rules
                WHERE rule_set_id='sisflow-user-operation-access.default' AND rule_set_version=2),
           'four normalized rules are pinned to policy v2'
    UNION ALL
    SELECT 'no subject alias in v2 normalized rules',
           NOT EXISTS (SELECT 1 FROM public.policy_registry_rules
                       WHERE rule_set_id='sisflow-user-operation-access.default' AND rule_set_version=2
                         AND conditions::text LIKE '%local-user%'),
           'local-user is not an authorization subject in v2'
    UNION ALL
    SELECT 'no active local-user constraints',
           NOT EXISTS (SELECT 1 FROM public.access_control_constraints
                       WHERE subject_kind='user' AND subject_id='local-user' AND status='active'
                         AND valid_from<=now() AND (valid_until IS NULL OR valid_until>now())),
           'legacy subject has no currently effective constraints; no migration is performed'
)
SELECT check_name, CASE WHEN passed THEN 'PASS' ELSE 'FAIL' END AS status, details
FROM checks ORDER BY check_name;
