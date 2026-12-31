-- SisFlow Stage 7.1 corrected participant/sissy binding readiness audit.
-- READ ONLY. Does not modify Registry, constraints, conversations, or audit rows.
WITH latest_org AS (
    SELECT definition
    FROM public.governance_graph_definitions
    WHERE graph_type='organization'
      AND graph_id='sisflow-organization'
      AND status='published'
    ORDER BY version DESC
    LIMIT 1
),
org_facts AS (
    SELECT
      EXISTS (
        SELECT 1 FROM latest_org g,
             jsonb_array_elements(g.definition->'definition'->'participants') AS participants(p)
        WHERE p->>'id'='sissy' AND p->>'kind'='human' AND p->>'status'='active'
      ) AS participant_active,
      EXISTS (
        SELECT 1 FROM latest_org g,
             jsonb_array_elements(g.definition->'definition'->'roles') AS roles(r)
        WHERE r->>'id'='learner'
      ) AS learner_role_exists,
      EXISTS (
        SELECT 1 FROM latest_org g,
             jsonb_array_elements(g.definition->'definition'->'role_assignments') AS assignments(a)
        WHERE a->>'participant_id'='sissy'
          AND a->>'role_id'='learner'
          AND a->>'status'='active'
      ) AS learner_assignment_active
),
checks AS (
    SELECT 'active human sissy in published Organization Graph'::text AS check_name,
           (SELECT participant_active FROM org_facts) AS passed,
           'latest published sisflow-organization graph contains active human participant sissy'::text AS details
    UNION ALL
    SELECT 'active learner role assignment',
           (SELECT learner_role_exists AND learner_assignment_active FROM org_facts),
           'learner role exists and is actively assigned to sissy'
    UNION ALL
    SELECT 'v3 published and v2 retired',
           EXISTS (SELECT 1 FROM public.policy_registry_documents
                   WHERE policy_id='sisflow-user-operation-access' AND version=3 AND status='published')
           AND EXISTS (SELECT 1 FROM public.policy_registry_documents
                       WHERE policy_id='sisflow-user-operation-access' AND version=2 AND status='retired'),
           'v2 remains historically stored; v3 is the active policy document'
    UNION ALL
    SELECT 'exact Rule Set v3',
           EXISTS (SELECT 1 FROM public.policy_registry_rule_sets
                   WHERE rule_set_id='sisflow-user-operation-access.default'
                     AND version=3 AND policy_id='sisflow-user-operation-access'
                     AND policy_version=3 AND decision_type_id='user.operation.access'
                     AND scope='user.operation.access')
           AND (SELECT count(*)=4 FROM public.policy_registry_rules
                WHERE rule_set_id='sisflow-user-operation-access.default' AND rule_set_version=3),
           'four normalized rules are pinned to policy v3'
    UNION ALL
    SELECT 'v3 subject uses participant/sissy',
           NOT EXISTS (SELECT 1 FROM public.policy_registry_rules
                       WHERE rule_set_id='sisflow-user-operation-access.default'
                         AND rule_set_version=3
                         AND (conditions::text LIKE '%local-user%'
                              OR conditions @> '[{"path":"subject.kind","operator":"equals","value":"user"}]'::jsonb))
           AND EXISTS (SELECT 1 FROM public.policy_registry_rules
                       WHERE rule_set_id='sisflow-user-operation-access.default'
                         AND rule_set_version=3
                         AND rule_id='user-operation-allow-unrestricted-baseline'
                         AND conditions @> '[{"path":"subject.kind","operator":"equals","value":"participant"},{"path":"subject.id","operator":"equals","value":"sissy"}]'::jsonb),
           'v3 does not use local-user or generic user subject kind'
    UNION ALL
    SELECT 'no active generic user/sissy constraints',
           NOT EXISTS (SELECT 1 FROM public.access_control_constraints
                       WHERE subject_kind='user' AND subject_id='sissy' AND status='active'
                         AND valid_from<=now() AND (valid_until IS NULL OR valid_until>now())),
           'v2 user/sissy constraints were not silently abandoned; v3 promotion requires explicit reconciliation'
    UNION ALL
    SELECT 'no active legacy local-user constraints',
           NOT EXISTS (SELECT 1 FROM public.access_control_constraints
                       WHERE subject_kind='user' AND subject_id='local-user' AND status='active'
                         AND valid_from<=now() AND (valid_until IS NULL OR valid_until>now())),
           'legacy local-user is not an active constraint subject'
)
SELECT check_name, CASE WHEN passed THEN 'PASS' ELSE 'FAIL' END AS status, details
FROM checks ORDER BY check_name;
