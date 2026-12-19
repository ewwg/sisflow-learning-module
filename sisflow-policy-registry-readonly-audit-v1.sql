-- SisFlow Policy Registry: read-only runtime audit.
-- Safe to run against the target database; this script performs SELECTs only.

WITH
published AS (
    SELECT d.policy_id, d.version, d.document
    FROM public.policy_registry_documents d
    WHERE d.policy_id = 'resident-conversation-end'
      AND d.status = 'published'
),
active_set AS (
    SELECT rs.*
    FROM public.policy_registry_rule_sets rs
    JOIN published p
      ON p.policy_id = rs.policy_id
     AND p.version = rs.policy_version
    WHERE rs.rule_set_id = 'resident-conversation-end.default'
),
expected_rules AS (
    SELECT
        p.version AS policy_version,
        item.value->>'id' AS rule_id,
        COALESCE((item.value->>'priority')::integer, 0) AS priority,
        (item.ordinality - 1)::integer AS rule_order,
        item.value->>'effect' AS effect,
        COALESCE(item.value->'when', '[]'::jsonb) AS conditions,
        COALESCE(item.value->>'rationale', '') AS rationale
    FROM published p
    CROSS JOIN LATERAL jsonb_array_elements(
        CASE WHEN jsonb_typeof(p.document->'rules') = 'array'
             THEN p.document->'rules' ELSE '[]'::jsonb END
    ) WITH ORDINALITY AS item(value, ordinality)
),
actual_rules AS (
    SELECT r.*
    FROM public.policy_registry_rules r
    JOIN active_set s
      ON s.rule_set_id = r.rule_set_id
     AND s.version = r.rule_set_version
),
rule_differences AS (
    SELECT COALESCE(e.rule_id, a.rule_id) AS rule_id
    FROM expected_rules e
    FULL OUTER JOIN actual_rules a ON a.rule_id = e.rule_id
    WHERE e.rule_id IS NULL
       OR a.rule_id IS NULL
       OR e.priority IS DISTINCT FROM a.priority
       OR e.rule_order IS DISTINCT FROM a.rule_order
       OR e.effect IS DISTINCT FROM a.effect
       OR e.conditions IS DISTINCT FROM a.conditions
       OR e.rationale IS DISTINCT FROM a.rationale
),
checks AS (
    SELECT 'migration.rule_order' AS check_name,
           CASE WHEN EXISTS (
               SELECT 1 FROM information_schema.columns
               WHERE table_schema='public' AND table_name='policy_registry_rules'
                 AND column_name='rule_order'
           ) THEN 'PASS' ELSE 'FAIL' END AS status,
           'policy_registry_rules.rule_order exists' AS details
    UNION ALL
    SELECT 'migration.policy_decision_metadata',
           CASE WHEN (
               SELECT COUNT(*) = 3 FROM information_schema.columns
               WHERE table_schema='public' AND table_name='policy_decisions'
                 AND column_name IN ('rule_set_id','rule_set_version','decision_type_id')
           ) THEN 'PASS' ELSE 'FAIL' END,
           'rule_set_id, rule_set_version, decision_type_id are present'
    UNION ALL
    SELECT 'policy.single_published_document',
           CASE WHEN (SELECT COUNT(*) FROM published) = 1 THEN 'PASS' ELSE 'FAIL' END,
           'published document count=' || (SELECT COUNT(*)::text FROM published)
    UNION ALL
    SELECT 'registry.active_rule_set',
           CASE WHEN (SELECT COUNT(*) FROM active_set) = 1 THEN 'PASS' ELSE 'FAIL' END,
           'active normalized Rule Set count=' || (SELECT COUNT(*)::text FROM active_set)
    UNION ALL
    SELECT 'registry.decision_type_contract',
           CASE WHEN EXISTS (
               SELECT 1 FROM active_set s
               JOIN public.policy_registry_decision_types dt
                 ON dt.decision_type_id=s.decision_type_id
               WHERE s.scope='conversation.end'
                 AND s.decision_type_id='conversation.end'
                 AND dt.outcomes @> '["allowed","not_allowed","indeterminate"]'::jsonb
           ) THEN 'PASS' ELSE 'FAIL' END,
           'scope, decision type and all three supported outcomes'
    UNION ALL
    SELECT 'registry.rules_match_published_document',
           CASE WHEN NOT EXISTS (SELECT 1 FROM rule_differences) THEN 'PASS' ELSE 'FAIL' END,
           'difference count=' || (SELECT COUNT(*)::text FROM rule_differences)
             || CASE WHEN EXISTS (SELECT 1 FROM rule_differences)
                     THEN '; rule ids=' || (SELECT string_agg(rule_id, ', ' ORDER BY rule_id) FROM rule_differences)
                     ELSE '' END
    UNION ALL
    SELECT 'registry.rule_relations_not_used',
           CASE WHEN NOT EXISTS (
               SELECT 1 FROM public.policy_registry_rule_relations rel
               JOIN active_set s ON s.rule_set_id=rel.rule_set_id AND s.version=rel.rule_set_version
           ) THEN 'PASS' ELSE 'WARN' END,
           'the current runtime deliberately rejects Rule Sets with relations'
    UNION ALL
    SELECT 'audit.current_policy_metadata_complete',
           CASE WHEN NOT EXISTS (
               SELECT 1 FROM public.policy_decisions pd
               WHERE pd.policy_id='resident-conversation-end'
                 AND (pd.rule_set_id IS NULL OR pd.rule_set_version IS NULL OR pd.decision_type_id IS NULL)
           ) THEN 'PASS' ELSE 'FAIL' END,
           'incomplete decision rows=' || (
               SELECT COUNT(*)::text FROM public.policy_decisions pd
               WHERE pd.policy_id='resident-conversation-end'
                 AND (pd.rule_set_id IS NULL OR pd.rule_set_version IS NULL OR pd.decision_type_id IS NULL)
           )
    UNION ALL
    SELECT 'audit.current_policy_metadata_consistent',
           CASE WHEN NOT EXISTS (
               SELECT 1 FROM public.policy_decisions pd
               LEFT JOIN public.policy_registry_rule_sets rs
                 ON rs.rule_set_id=pd.rule_set_id AND rs.version=pd.rule_set_version
               WHERE pd.policy_id='resident-conversation-end'
                 AND pd.rule_set_id IS NOT NULL
                 AND (rs.policy_id IS DISTINCT FROM pd.policy_id
                   OR rs.policy_version IS DISTINCT FROM pd.policy_version
                   OR rs.decision_type_id IS DISTINCT FROM pd.decision_type_id)
           ) THEN 'PASS' ELSE 'FAIL' END,
           'decision audit references match the exact Rule Set contract'
)
SELECT check_name, status, details
FROM checks
ORDER BY check_name;

-- Supplemental read-only view: latest decisions and the exact policy contract recorded.
SELECT
    id,
    decision,
    policy_id,
    policy_version,
    rule_set_id,
    rule_set_version,
    decision_type_id,
    resource_id AS conversation_id,
    source_message_id,
    matched_rule_ids,
    missing_context,
    created_at
FROM public.policy_decisions
WHERE policy_id='resident-conversation-end'
ORDER BY id DESC
LIMIT 20;

-- Supplemental read-only view: server-maintained fact snapshots and provenance.
SELECT
    user_id,
    representative_role,
    facts,
    source,
    source_ref,
    updated_by,
    updated_at
FROM public.resident_policy_context
ORDER BY updated_at DESC
LIMIT 50;

-- Supplemental read-only view: active conversations eligible for a live check.
-- Select the intended test conversation and use its real user-authored message id
-- as SISFLOW_POLICY_TEST_SOURCE_MESSAGE_ID for the opt-in integration test.
SELECT
    c.id::text AS conversation_id,
    c.user_id,
    c.active_role AS representative_role,
    c.lifecycle_status,
    COALESCE(rpc.facts, '{}'::jsonb) AS current_policy_facts,
    COALESCE(rpc.source, '') AS facts_source,
    COALESCE(rpc.source_ref, '') AS facts_source_ref,
    rpc.updated_at AS facts_updated_at
FROM public.ai_conversations c
LEFT JOIN public.resident_policy_context rpc
  ON rpc.user_id=c.user_id
 AND rpc.representative_role=c.active_role
WHERE c.lifecycle_status='active'
ORDER BY c.id
LIMIT 50;
