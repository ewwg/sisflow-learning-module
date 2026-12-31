-- SisFlow full access-matrix audit (READ ONLY)
-- Run against the target database with psql. No INSERT/UPDATE/DELETE/DDL.
-- Output sections: published policies, all Rule Sets, normalized rules,
-- flattened conditions, rule relations, Governance pins, fact contracts, active constraints.

\pset pager off
\echo '=== 1. Published policy documents ==='
SELECT policy_id, version, status, document->>'scope' AS document_scope,
       jsonb_array_length(COALESCE(document->'rules','[]'::jsonb)) AS document_rule_count,
       published_by, published_at
FROM public.policy_registry_documents
ORDER BY policy_id, version DESC;

\echo '=== 2. All registered Rule Sets and normalized rule counts ==='
SELECT rs.rule_set_id, rs.version AS rule_set_version,
       rs.policy_id, rs.policy_version, d.status AS policy_status,
       rs.decision_type_id, dt.outcomes, rs.scope, rs.metadata,
       count(r.rule_id) AS normalized_rule_count,
       count(*) FILTER (WHERE r.effect IN ('allowed','allow')) AS allow_rule_count,
       count(*) FILTER (WHERE r.effect IN ('not_allowed','deny')) AS deny_rule_count,
       count(*) FILTER (WHERE r.effect NOT IN ('allowed','allow','not_allowed','deny')) AS other_effect_count
FROM public.policy_registry_rule_sets rs
JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
LEFT JOIN public.policy_registry_decision_types dt
  ON dt.decision_type_id=rs.decision_type_id
LEFT JOIN public.policy_registry_rules r
  ON r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version
GROUP BY rs.rule_set_id,rs.version,rs.policy_id,rs.policy_version,d.status,
         rs.decision_type_id,dt.outcomes,rs.scope,rs.metadata
ORDER BY rs.rule_set_id,rs.version;

\echo '=== 3. Complete normalized rule inventory ==='
SELECT rs.rule_set_id, rs.version AS rule_set_version,
       rs.policy_id, rs.policy_version, d.status AS policy_status,
       rs.decision_type_id, rs.scope,
       r.rule_order, r.priority, r.rule_id, r.effect,
       r.conditions, r.rationale, r.metadata
FROM public.policy_registry_rule_sets rs
JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
JOIN public.policy_registry_rules r
  ON r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version
ORDER BY rs.rule_set_id,rs.version,r.priority DESC,r.rule_order NULLS LAST,r.rule_id;

\echo '=== 4. Flattened condition inventory (role/resource/operation/fact predicates) ==='
SELECT rs.rule_set_id,rs.version AS rule_set_version,r.rule_id,r.effect,
       c.ordinality AS condition_index,
       c.value->>'path' AS fact_path,
       c.value->>'operator' AS operator,
       c.value->'value' AS expected_value,
       r.priority,r.rule_order
FROM public.policy_registry_rule_sets rs
JOIN public.policy_registry_rules r
  ON r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version
CROSS JOIN LATERAL jsonb_array_elements(r.conditions) WITH ORDINALITY AS c(value,ordinality)
ORDER BY rs.rule_set_id,rs.version,r.priority DESC,r.rule_order NULLS LAST,r.rule_id,c.ordinality;

\echo '=== 5. Rule precedence/relationship inventory ==='
SELECT rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata
FROM public.policy_registry_rule_relations
ORDER BY rule_set_id,rule_set_version,relation_type,source_rule_id,target_rule_id;

\echo '=== 5. Governance Policy Graph -> Registry Rule Set pins ==='
SELECT p.graph_type,p.policy_graph_id,p.policy_graph_version,
       p.rule_set_id,p.rule_set_version,rs.policy_id,rs.policy_version,
       d.status AS policy_status,p.created_by,p.created_at
FROM public.governance_policy_registry_pins p
LEFT JOIN public.policy_registry_rule_sets rs
  ON rs.rule_set_id=p.rule_set_id AND rs.version=p.rule_set_version
LEFT JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
ORDER BY p.policy_graph_id,p.policy_graph_version;

\echo '=== 7. Fact contracts referenced by normalized rules ==='
WITH referenced AS (
  SELECT DISTINCT c.value->>'path' AS fact_key
  FROM public.policy_registry_rules r
  CROSS JOIN LATERAL jsonb_array_elements(r.conditions) c(value)
  WHERE c.value ? 'path'
)
SELECT x.fact_key,
       f.value_type,f.owner,f.normative_status,f.status,
       f.source_document_id,f.source_document_version,f.metadata,
       CASE WHEN f.fact_key IS NULL THEN 'UNREGISTERED'
            WHEN f.status<>'active' THEN 'RETIRED'
            WHEN f.normative_status<>'approved' THEN 'NOT_APPROVED'
            ELSE 'REGISTERED_APPROVED_ACTIVE' END AS contract_state
FROM referenced x
LEFT JOIN public.policy_registry_fact_definitions f ON f.fact_key=x.fact_key
ORDER BY x.fact_key;

\echo '=== 8. Individual access constraints (current state, not historical decisions) ==='
SELECT c.id,c.subject_kind,c.subject_id,c.issued_by,c.status,
       c.valid_from,c.valid_until,c.reason,
       count(r.id) AS rule_count,
       jsonb_agg(jsonb_build_object(
         'operation_id',r.operation_id,'resource_type',r.resource_type,
         'selector_type',r.selector_type,'selector_value',r.selector_value,
         'effect',r.effect
       ) ORDER BY r.operation_id,r.resource_type,r.selector_type,r.selector_value)
       FILTER (WHERE r.id IS NOT NULL) AS rules
FROM public.access_control_constraints c
LEFT JOIN public.access_control_constraint_rules r ON r.constraint_id=c.id
GROUP BY c.id,c.subject_kind,c.subject_id,c.issued_by,c.status,
         c.valid_from,c.valid_until,c.reason
ORDER BY c.subject_kind,c.subject_id,c.created_at,c.id;

\echo '=== 9. Coverage summary by Rule Set and operation-like condition paths ==='
SELECT rs.rule_set_id,rs.version,
       count(DISTINCT r.rule_id) AS rules,
       count(DISTINCT c.value->>'path') AS distinct_fact_paths,
       count(*) FILTER (WHERE c.value->>'path' ILIKE '%operation%') AS operation_predicates,
       count(*) FILTER (WHERE c.value->>'path' ILIKE '%resource%') AS resource_predicates,
       count(*) FILTER (WHERE c.value->>'path' ILIKE '%role%') AS role_predicates
FROM public.policy_registry_rule_sets rs
LEFT JOIN public.policy_registry_rules r
  ON r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version
LEFT JOIN LATERAL jsonb_array_elements(COALESCE(r.conditions,'[]'::jsonb)) c(value) ON true
GROUP BY rs.rule_set_id,rs.version
ORDER BY rs.rule_set_id,rs.version;
