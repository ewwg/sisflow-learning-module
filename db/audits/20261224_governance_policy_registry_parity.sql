-- SisFlow Governance -> Policy Registry parity audit (READ ONLY).
-- Run after migrations 20261223_03 and 20261223_04.
-- This script does not change policy, pins, rules, relations, or audit records.

BEGIN TRANSACTION READ ONLY;

\echo '1. Source graph, imported policy, Rule Set and immutable pin'
SELECT
    (SELECT COUNT(*) FROM jsonb_array_elements(g.definition->'definition'->'rules')) AS source_rules,
    (SELECT COUNT(*) FROM public.policy_registry_rules r
      WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=1) AS registry_rules,
    rs.rule_set_id, rs.version AS rule_set_version, rs.policy_id, rs.policy_version,
    p.policy_graph_id, p.policy_graph_version
FROM public.governance_graph_definitions g
JOIN public.governance_policy_registry_pins p
  ON p.policy_graph_id=g.graph_id AND p.policy_graph_version=g.version
JOIN public.policy_registry_rule_sets rs
  ON rs.rule_set_id=p.rule_set_id AND rs.version=p.rule_set_version
WHERE g.graph_type='policy'
  AND g.graph_id='sisflow-ai-governance-policy'
  AND g.version=15
  AND rs.rule_set_id='sisflow-governance-access.default';

\echo '2. Rule-by-rule source/import parity (expected: zero rows)'
WITH source AS (
    SELECT
        x.value->>'id' AS rule_id,
        CASE x.value->>'effect' WHEN 'allow' THEN 'allowed' WHEN 'deny' THEN 'not_allowed' END AS effect,
        COALESCE((x.value->>'priority')::integer,0) AS priority,
        (x.ordinality-1)::integer AS rule_order
    FROM public.governance_graph_definitions g
    CROSS JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules')
      WITH ORDINALITY AS x(value, ordinality)
    WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=15
), imported AS (
    SELECT rule_id,effect,priority,rule_order
    FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=1
)
SELECT 'missing_or_changed_in_registry' AS problem, s.*
FROM source s LEFT JOIN imported i USING(rule_id)
WHERE i.rule_id IS NULL OR (s.effect,s.priority,s.rule_order) IS DISTINCT FROM (i.effect,i.priority,i.rule_order)
UNION ALL
SELECT 'unexpected_registry_rule', i.*
FROM imported i LEFT JOIN source s USING(rule_id)
WHERE s.rule_id IS NULL;

\echo '3. Relation totals (expected: overrides=9175; higher_priority=9143; deny_over_allow=32)'
SELECT relation_type, COUNT(*) AS relations,
       COUNT(*) FILTER (WHERE metadata->>'tie_break'='higher_priority') AS higher_priority,
       COUNT(*) FILTER (WHERE metadata->>'tie_break'='deny_over_allow') AS deny_over_allow
FROM public.policy_registry_rule_relations
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=1
GROUP BY relation_type
ORDER BY relation_type;

\echo '4. Owner policy coverage; this is explicit role policy, not superuser bypass'
SELECT rule_id, effect, priority, rule_order, conditions
FROM public.policy_registry_rules
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=1
  AND conditions @> '[{"path":"subject.role.owner","operator":"equals","value":true}]'::jsonb
ORDER BY priority DESC, rule_order;

\echo '5. Process read rules and conditions; inspect assignment/initiator restriction separately'
SELECT rule_id, effect, priority, conditions
FROM public.policy_registry_rules
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=1
  AND rule_id IN ('agent-can-read-assigned-process','agent-can-read-events-of-assigned-process');

\echo '6. Source condition paths and operators; currently expected paths: actor.kind, created_by'
SELECT c.value->>'path' AS source_path, c.value->>'operator' AS operator, COUNT(*) AS occurrences
FROM public.governance_graph_definitions g
CROSS JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules') r(value)
CROSS JOIN LATERAL jsonb_array_elements(COALESCE(r.value->'conditions','[]'::jsonb)) c(value)
WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=15
GROUP BY c.value->>'path', c.value->>'operator'
ORDER BY 1,2;

ROLLBACK;
