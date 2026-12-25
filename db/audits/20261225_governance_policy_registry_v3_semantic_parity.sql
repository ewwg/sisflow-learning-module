-- READ ONLY: Governance Policy Graph v17 -> Registry Rule Set v3 semantic parity.
-- Run after governance-bootstrap publishes graph v17 and migration 20261225_01.
BEGIN TRANSACTION READ ONLY;

\echo '1. Source graph, published Registry document, Rule Set and immutable pin'
SELECT g.graph_id,g.version AS source_graph_version,g.status AS source_status,
       jsonb_array_length(g.definition->'definition'->'rules') AS source_rules,
       d.policy_id,d.version AS policy_version,d.status AS policy_status,
       rs.rule_set_id,rs.version AS rule_set_version,rs.decision_type_id,rs.scope,
       p.rule_set_id AS pinned_rule_set_id,p.rule_set_version AS pinned_rule_set_version
FROM public.governance_graph_definitions g
LEFT JOIN public.governance_policy_registry_pins p
  ON p.policy_graph_id=g.graph_id AND p.policy_graph_version=g.version
LEFT JOIN public.policy_registry_rule_sets rs
  ON rs.rule_set_id=p.rule_set_id AND rs.version=p.rule_set_version
LEFT JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=17;

\echo '2. Rule-by-rule semantic parity: expected zero rows'
WITH source AS (
 SELECT r.value AS source_rule,r.ordinality,r.value->>'id' AS rule_id,
        CASE r.value->>'effect' WHEN 'allow' THEN 'allowed' WHEN 'deny' THEN 'not_allowed' END AS effect,
        COALESCE((r.value->>'priority')::integer,0) AS priority,
        (r.ordinality-1)::integer AS rule_order,
        jsonb_build_array(
          jsonb_build_object('path',CASE WHEN r.value->>'subject_role'='*' THEN 'subject.role.any' ELSE 'subject.role.'||(r.value->>'subject_role') END,'operator','equals','value',true),
          jsonb_build_object('path','operation.name','operator','equals','value',r.value->>'command'),
          jsonb_build_object('path','resource.matches.'||(r.value->>'resource'),'operator','equals','value',true)
        )
        || CASE WHEN NULLIF(r.value->>'target_kind','') IS NULL THEN '[]'::jsonb ELSE jsonb_build_array(jsonb_build_object('path','resource.target.kind','operator','equals','value',r.value->>'target_kind')) END
        || CASE WHEN NULLIF(r.value->>'target_role','') IS NULL THEN '[]'::jsonb ELSE jsonb_build_array(jsonb_build_object('path','resource.target.role.'||(r.value->>'target_role'),'operator','equals','value',true)) END
        || COALESCE((
             SELECT jsonb_agg(jsonb_build_object(
               'path',CASE c.value->>'path' WHEN 'created_by' THEN 'resource.created_by' WHEN 'actor.kind' THEN 'subject.kind' ELSE c.value->>'path' END,
               'operator',c.value->>'operator','value',c.value->'value'
             ) ORDER BY c.ordinality)
             FROM jsonb_array_elements(COALESCE(r.value->'conditions','[]'::jsonb)) WITH ORDINALITY c(value,ordinality)
           ),'[]'::jsonb) AS expected_conditions
 FROM public.governance_graph_definitions g
 CROSS JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules') WITH ORDINALITY r(value,ordinality)
 WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=17
), actual AS (
 SELECT rule_id,effect,priority,rule_order,conditions,metadata
 FROM public.policy_registry_rules
 WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=3
)
SELECT COALESCE(e.rule_id,a.rule_id) AS rule_id,'semantic_mismatch' AS problem,
       e.effect AS expected_effect,a.effect AS actual_effect,
       e.priority AS expected_priority,a.priority AS actual_priority,
       e.rule_order AS expected_order,a.rule_order AS actual_order,
       e.expected_conditions,a.conditions AS actual_conditions
FROM source e FULL JOIN actual a USING(rule_id)
WHERE e.rule_id IS NULL OR a.rule_id IS NULL
   OR (e.effect,e.priority,e.rule_order,e.expected_conditions)
      IS DISTINCT FROM (a.effect,a.priority,a.rule_order,a.conditions)
ORDER BY 1;

\echo '3. Document-to-normalized projection parity: expected zero rows'
SELECT r.rule_id,'document_projection_mismatch' AS problem
FROM public.policy_registry_rules r
JOIN public.policy_registry_rule_sets rs ON rs.rule_set_id=r.rule_set_id AND rs.version=r.rule_set_version
JOIN public.policy_registry_documents d ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
LEFT JOIN LATERAL (SELECT x.value FROM jsonb_array_elements(d.document->'rules') x(value) WHERE x.value->>'id'=r.rule_id) doc ON true
WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=3
  AND (doc.value IS NULL OR (doc.value->>'effect',(doc.value->>'priority')::integer,doc.value->'when') IS DISTINCT FROM (r.effect,r.priority,r.conditions));

\echo '4. Order and provenance: expected 179 distinct positions, 0 provenance errors'
SELECT count(*) AS rules,count(DISTINCT rule_order) AS distinct_orders,
       min(rule_order) AS min_order,max(rule_order) AS max_order,
       count(*) FILTER (WHERE metadata->'source_rule' IS NULL) AS missing_source_rule
FROM public.policy_registry_rules
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=3;

\echo '5. Source provenance parity: expected zero rows'
SELECT r.rule_id,'source_rule_provenance_mismatch' AS problem,
       r.metadata->'source_rule' AS registry_source_rule,s.value AS graph_source_rule
FROM public.policy_registry_rules r
LEFT JOIN LATERAL jsonb_array_elements((
  SELECT g.definition->'definition'->'rules'
  FROM public.governance_graph_definitions g
  WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy'
    AND g.version=17 AND g.status='published'
)) s(value) ON s.value->>'id'=r.rule_id
WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=3
  AND (s.value IS NULL OR r.metadata->'source_rule' IS DISTINCT FROM s.value);

\echo '6. Process access fact: exactly one occurrence in each of two rules'
SELECT rule_id,
       (SELECT count(*) FROM jsonb_array_elements(conditions) c(value) WHERE c.value->>'path'='resource.process.access') AS fact_occurrences
FROM public.policy_registry_rules
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=3
  AND rule_id IN ('agent-can-read-assigned-process','agent-can-read-events-of-assigned-process')
ORDER BY rule_id;

\echo '7. Priority relations: expected 9175 (9143 higher priority, 32 deny-over-allow)'
WITH expected AS (
 SELECT h.rule_id AS source_rule_id,l.rule_id AS target_rule_id,
        CASE WHEN h.priority=l.priority THEN 'deny_over_allow' ELSE 'higher_priority' END AS tie_break
 FROM public.policy_registry_rules h JOIN public.policy_registry_rules l
  ON l.rule_set_id=h.rule_set_id AND l.rule_set_version=h.rule_set_version
 WHERE h.rule_set_id='sisflow-governance-access.default' AND h.rule_set_version=3
   AND h.rule_id<>l.rule_id
   AND (h.priority>l.priority OR (h.priority=l.priority AND h.effect='not_allowed' AND l.effect='allowed'))
), actual AS (
 SELECT source_rule_id,target_rule_id,metadata->>'tie_break' AS tie_break
 FROM public.policy_registry_rule_relations
 WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=3 AND relation_type='overrides'
)
SELECT 'missing_or_changed_relation' AS problem,e.* FROM expected e LEFT JOIN actual a USING(source_rule_id,target_rule_id)
WHERE a.source_rule_id IS NULL OR e.tie_break IS DISTINCT FROM a.tie_break
UNION ALL
SELECT 'unexpected_relation',a.* FROM actual a LEFT JOIN expected e USING(source_rule_id,target_rule_id)
WHERE e.source_rule_id IS NULL;

SELECT relation_type,count(*) AS relation_count,
       count(*) FILTER (WHERE metadata->>'tie_break'='higher_priority') AS higher_priority,
       count(*) FILTER (WHERE metadata->>'tie_break'='deny_over_allow') AS deny_over_allow
FROM public.policy_registry_rule_relations
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=3
GROUP BY relation_type ORDER BY relation_type;

ROLLBACK;
