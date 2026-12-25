-- SisFlow Stage 6.6 — Rule Set v2 ordering and ai_roles.permissions diagnostics (READ ONLY)
-- Run against the TEST database first. This script makes no changes.
BEGIN;
SET TRANSACTION READ ONLY;
SET LOCAL statement_timeout = '60s';

-- 1. Confirm the exact origin and extent of the v2 ordering defect.
-- Migration 20261224_01_governance_process_access_fact.sql omitted rule_order
-- from its INSERT, so the column DEFAULT 0 was applied to all 179 v2 rows.
SELECT rs.version AS rule_set_version,
       d.status AS document_status,
       count(r.rule_id) AS rule_count,
       count(DISTINCT r.rule_order) AS distinct_rule_orders,
       min(r.rule_order) AS min_rule_order,
       max(r.rule_order) AS max_rule_order
FROM public.policy_registry_rule_sets rs
JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
LEFT JOIN public.policy_registry_rules r
  ON r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version
WHERE rs.rule_set_id='sisflow-governance-access.default'
  AND rs.version IN (1,2,3)
GROUP BY rs.version,d.status
ORDER BY rs.version;

-- 2. Compare the source Graph v16 order with the order the runtime actually
-- evaluates for Rule Set v2 (priority DESC, rule_order ASC, rule_id ASC).
WITH source_rules AS (
  SELECT r.value->>'id' AS rule_id,
         coalesce((r.value->>'priority')::integer,0) AS priority,
         (r.ordinality-1)::integer AS source_order
  FROM public.governance_graph_definitions g
  CROSS JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules')
       WITH ORDINALITY AS r(value,ordinality)
  WHERE g.graph_type='policy'
    AND g.graph_id='sisflow-ai-governance-policy'
    AND g.version=16
), v2 AS (
  SELECT rule_id,priority,rule_order,
         row_number() OVER (ORDER BY priority DESC,rule_order ASC,rule_id ASC) AS runtime_position
  FROM public.policy_registry_rules
  WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=2
), expected AS (
  SELECT rule_id,
         row_number() OVER (ORDER BY priority DESC,source_order ASC) AS source_runtime_position
  FROM source_rules
), comparison AS (
  SELECT s.rule_id,s.priority,s.source_order,v.rule_order,
         e.source_runtime_position,v.runtime_position,
         (e.source_runtime_position<>v.runtime_position) AS position_differs
  FROM source_rules s
  JOIN v2 v USING(rule_id,priority)
  JOIN expected e USING(rule_id)
)
SELECT count(*) AS compared_rules,
       count(*) FILTER (WHERE position_differs) AS rules_with_different_runtime_position,
       min(source_runtime_position) AS min_source_position,
       max(source_runtime_position) AS max_source_position,
       min(runtime_position) AS min_v2_runtime_position,
       max(runtime_position) AS max_v2_runtime_position
FROM comparison;

-- 3. Count same-priority pairs whose relative order is reversed by v2's
-- rule_id tie-break compared with the source Graph's stable array order.
WITH source_rules AS (
  SELECT r.value->>'id' AS rule_id,
         coalesce((r.value->>'priority')::integer,0) AS priority,
         (r.ordinality-1)::integer AS source_order
  FROM public.governance_graph_definitions g
  CROSS JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules')
       WITH ORDINALITY AS r(value,ordinality)
  WHERE g.graph_type='policy'
    AND g.graph_id='sisflow-ai-governance-policy'
    AND g.version=16
), pairs AS (
  SELECT a.priority,a.rule_id AS earlier_source_rule,b.rule_id AS later_source_rule,
         a.source_order AS earlier_source_order,b.source_order AS later_source_order
  FROM source_rules a
  JOIN source_rules b
    ON b.priority=a.priority AND a.source_order<b.source_order
)
SELECT count(*) AS same_priority_source_order_pairs,
       count(*) FILTER (WHERE earlier_source_rule>later_source_rule)
         AS pairs_reversed_by_v2_rule_id_tiebreak
FROM pairs;

-- 4. Show the concrete v2/v3 runtime-position differences (first 100 rows).
WITH source_rules AS (
  SELECT r.value->>'id' AS rule_id,
         coalesce((r.value->>'priority')::integer,0) AS priority,
         (r.ordinality-1)::integer AS source_order
  FROM public.governance_graph_definitions g
  CROSS JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules')
       WITH ORDINALITY AS r(value,ordinality)
  WHERE g.graph_type='policy'
    AND g.graph_id='sisflow-ai-governance-policy'
    AND g.version=16
), positions AS (
  SELECT s.rule_id,s.priority,s.source_order,v2.rule_order AS v2_rule_order,
         row_number() OVER (ORDER BY s.priority DESC,s.source_order ASC) AS source_position,
         row_number() OVER (ORDER BY v2.priority DESC,v2.rule_order ASC,v2.rule_id ASC) AS v2_runtime_position
  FROM source_rules s
  JOIN public.policy_registry_rules v2
    ON v2.rule_id=s.rule_id
   AND v2.rule_set_id='sisflow-governance-access.default'
   AND v2.rule_set_version=2
)
SELECT * FROM positions
WHERE source_position<>v2_runtime_position
ORDER BY source_position
LIMIT 100;

-- 5. Verify the currently running process population pinned to v2.
-- Pins are immutable: this diagnostic does not rewrite or reassign them.
SELECT p.status, count(*) AS processes
FROM public.governance_process_instances p
JOIN public.governance_policy_registry_pins pin
  ON pin.graph_type='policy'
 AND pin.policy_graph_id=p.policy_graph_id
 AND pin.policy_graph_version=p.policy_version
WHERE p.policy_graph_id='sisflow-ai-governance-policy'
  AND p.policy_version=16
  AND pin.rule_set_id='sisflow-governance-access.default'
  AND pin.rule_set_version=2
GROUP BY p.status
ORDER BY p.status;

-- 6. Role-catalog permission identifiers and number of roles carrying each.
WITH role_permissions AS (
  SELECT a.role_id,permission
  FROM public.ai_roles a
  CROSS JOIN LATERAL jsonb_array_elements_text(
    CASE WHEN jsonb_typeof(a.permissions)='array' THEN a.permissions ELSE '[]'::jsonb END
  ) AS p(permission)
), registry_commands AS (
  SELECT DISTINCT c.value->>'path' AS condition_path,
         c.value->>'value' AS command
  FROM public.policy_registry_rules r
  CROSS JOIN LATERAL jsonb_array_elements(r.conditions) c(value)
  WHERE r.rule_set_id='sisflow-governance-access.default'
    AND r.rule_set_version=3
    AND c.value->>'path'='operation.name'
)
SELECT rp.permission,
       count(DISTINCT rp.role_id) AS roles_with_permission,
       count(DISTINCT rc.command) AS matching_registry_command_count,
       CASE WHEN count(DISTINCT rc.command)>0 THEN 'registry_operation_present'
            ELSE 'no_matching_registry_operation_found' END AS registry_coverage
FROM role_permissions rp
LEFT JOIN registry_commands rc ON rc.command=rp.permission
GROUP BY rp.permission
ORDER BY rp.permission;

-- 7. Role-level inventory (including enabled state and number of entries).
SELECT role_id,enabled,
       CASE WHEN jsonb_typeof(permissions)='array'
            THEN jsonb_array_length(permissions) ELSE NULL END AS permission_count,
       permissions
FROM public.ai_roles
ORDER BY role_id;

ROLLBACK;
