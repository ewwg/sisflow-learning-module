-- SisFlow Governance authorization release:
-- Policy Graph v22 -> normalized Registry Rule Set v8.
-- Removes the synthetic local-user / owner-superuser authorization path.
-- Policy v21 -> Rule Set v7 and all older pins remain immutable.
BEGIN;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_graph_definitions
    WHERE graph_type='policy'
      AND graph_id='sisflow-ai-governance-policy'
      AND version=22 AND status='published'
      AND jsonb_array_length(definition->'definition'->'rules')=184
      AND NOT EXISTS (
        SELECT 1
        FROM jsonb_array_elements(definition->'definition'->'rules') r(value)
        WHERE r.value->>'subject_role'='owner-superuser'
      )
  ) THEN
    RAISE EXCEPTION 'published sisflow-ai-governance-policy@22 (184 rules, no owner-superuser) is required; run governance-bootstrap first';
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=7 AND status='published'
  ) THEN
    RAISE EXCEPTION 'published Governance Registry document v7 is required';
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy'
      AND policy_graph_version=21
      AND rule_set_id='sisflow-governance-access.default'
      AND rule_set_version=7
  ) THEN
    RAISE EXCEPTION 'immutable Policy Graph v21 -> Rule Set v7 pin is required';
  END IF;

  IF EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=22
  ) THEN
    RAISE EXCEPTION 'Policy Graph v22 already has a Registry pin; refusing to replace it';
  END IF;
END $$;

-- Build a new source document from v7, but retain only rules still present in
-- Policy Graph v22. Refresh each source_rule provenance from that exact graph.
INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT
  'sisflow-governance-access',
  8,
  'draft',
  jsonb_set(
    jsonb_set(d.document,'{version}','8'::jsonb),
    '{source_graph_version}','22'::jsonb
  ) || jsonb_build_object(
    'source','Normalized-effect release from published Governance Policy Graph sisflow-ai-governance-policy@22; synthetic owner-superuser grants removed',
    'rules',(
      SELECT jsonb_agg(
        jsonb_set(
          rule_item.value,
          '{metadata}',
          jsonb_set(COALESCE(rule_item.value->'metadata','{}'::jsonb),'{source_rule}',source_rule.value,true),
          true
        )
        ORDER BY rule_item.ordinality
      )
      FROM jsonb_array_elements(d.document->'rules')
        WITH ORDINALITY AS rule_item(value,ordinality)
      JOIN public.governance_graph_definitions g
        ON g.graph_type='policy'
       AND g.graph_id='sisflow-ai-governance-policy'
       AND g.version=22 AND g.status='published'
      CROSS JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules')
        AS source_rule(value)
      WHERE source_rule.value->>'id'=rule_item.value->>'id'
        AND source_rule.value->>'subject_role' IS DISTINCT FROM 'owner-superuser'
    )
  ),
  'system-bootstrap'
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-governance-access' AND d.version=7 AND d.status='published'
ON CONFLICT(policy_id,version) DO NOTHING;

DO $$
DECLARE n integer; superuser_rules integer; source_n integer; provenance_missing integer;
BEGIN
  SELECT jsonb_array_length(document->'rules'), count(*) FILTER (
    WHERE r.value->'metadata'->'source_rule'->>'subject_role'='owner-superuser'
  )
  INTO n,superuser_rules
  FROM public.policy_registry_documents d
  CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') r(value)
  WHERE d.policy_id='sisflow-governance-access' AND d.version=8
  GROUP BY d.document;

  SELECT jsonb_array_length(definition->'definition'->'rules')
  INTO source_n
  FROM public.governance_graph_definitions
  WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
    AND version=22 AND status='published';

  SELECT count(*) INTO provenance_missing
  FROM public.policy_registry_documents d
  CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') r(value)
  WHERE d.policy_id='sisflow-governance-access' AND d.version=8
    AND r.value->'metadata'->'source_rule' IS NULL;

  IF n IS DISTINCT FROM 184 OR superuser_rules IS DISTINCT FROM 0
     OR source_n IS DISTINCT FROM 184 OR provenance_missing<>0 THEN
    RAISE EXCEPTION 'Registry v8 source invariant failed: source %, imported %, owner-superuser rules %, missing provenance %',
      source_n,n,superuser_rules,provenance_missing;
  END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets(
  rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata
)
VALUES(
  'sisflow-governance-access.default',8,'sisflow-governance-access',8,
  'governance.action','governance',
  jsonb_build_object(
    'source_graph_id','sisflow-ai-governance-policy',
    'source_graph_version',22,
    'source_organization_graph_id','sisflow-organization',
    'source_organization_graph_version',7,
    'migration','20261229_01_governance_remove_local_user_superuser.sql',
    'effect_mapping',jsonb_build_object('allow','allowed','deny','not_allowed'),
    'relation_projection','retained-v7-same-operation-conflicting-effect-relations',
    'rule_order_source','filtered-source-document-array-ordinality'
  )
) ON CONFLICT(rule_set_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rules(
  rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata
)
SELECT
  'sisflow-governance-access.default',8,
  r.value->>'id',
  COALESCE((r.value->>'priority')::integer,0),
  (r.ordinality-1)::integer,
  CASE r.value->>'effect'
    WHEN 'allow' THEN 'allowed'
    WHEN 'deny' THEN 'not_allowed'
    ELSE r.value->>'effect'
  END,
  COALESCE(r.value->'when','[]'::jsonb),
  COALESCE(r.value->>'rationale',''),
  COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules')
  WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=8
ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO NOTHING;

-- Keep only v7 override relations whose source and target rules both survive.
INSERT INTO public.policy_registry_rule_relations(
  rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata
)
SELECT
  'sisflow-governance-access.default',8,rel.source_rule_id,rel.target_rule_id,
  rel.relation_type,rel.metadata
FROM public.policy_registry_rule_relations rel
JOIN public.policy_registry_rules src
  ON src.rule_set_id='sisflow-governance-access.default'
 AND src.rule_set_version=8 AND src.rule_id=rel.source_rule_id
JOIN public.policy_registry_rules dst
  ON dst.rule_set_id='sisflow-governance-access.default'
 AND dst.rule_set_version=8 AND dst.rule_id=rel.target_rule_id
WHERE rel.rule_set_id='sisflow-governance-access.default'
  AND rel.rule_set_version=7
ON CONFLICT(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type) DO NOTHING;

DO $$
DECLARE n integer; distinct_orders integer; min_order integer; max_order integer;
    relations_count integer; expected_relations integer; owner_superuser_conditions integer;
BEGIN
  SELECT count(*),count(DISTINCT rule_order),min(rule_order),max(rule_order)
  INTO n,distinct_orders,min_order,max_order
  FROM public.policy_registry_rules
  WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=8;

  IF n<>184 OR distinct_orders<>184 OR min_order<>0 OR max_order<>183 THEN
    RAISE EXCEPTION 'Registry v8 rule-order invariant failed: count %, distinct %, min %, max %',
      n,distinct_orders,min_order,max_order;
  END IF;

  IF EXISTS (
    SELECT 1 FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=8
      AND effect NOT IN ('allowed','not_allowed')
  ) THEN
    RAISE EXCEPTION 'Registry v8 contains a non-normalized authorization effect';
  END IF;

  SELECT count(*) INTO owner_superuser_conditions
  FROM public.policy_registry_rules r
  CROSS JOIN LATERAL jsonb_array_elements(r.conditions) c(value)
  WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=8
    AND c.value->>'path'='subject.role.owner-superuser';

  IF owner_superuser_conditions<>0 THEN
    RAISE EXCEPTION 'Registry v8 unexpectedly contains % owner-superuser conditions',owner_superuser_conditions;
  END IF;

  SELECT count(*) INTO relations_count
  FROM public.policy_registry_rule_relations
  WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=8;
  SELECT count(*) INTO expected_relations
  FROM public.policy_registry_rule_relations rel
  JOIN public.policy_registry_rules src
    ON src.rule_set_id='sisflow-governance-access.default' AND src.rule_set_version=8
   AND src.rule_id=rel.source_rule_id
  JOIN public.policy_registry_rules dst
    ON dst.rule_set_id='sisflow-governance-access.default' AND dst.rule_set_version=8
   AND dst.rule_id=rel.target_rule_id
  WHERE rel.rule_set_id='sisflow-governance-access.default' AND rel.rule_set_version=7;

  IF relations_count<>expected_relations THEN
    RAISE EXCEPTION 'Registry v8 retained relation projection is incomplete: expected %, found %',
      expected_relations,relations_count;
  END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins(
  policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by
)
VALUES(
  'sisflow-ai-governance-policy',22,'sisflow-governance-access.default',8,'system-bootstrap'
);

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',8,'document_registered','system-bootstrap',
  jsonb_build_object('source','Governance Policy Graph v22','rule_count',184,'rule_set_version',8,
    'removed_subject_role','owner-superuser','removed_rule_count',56)
WHERE NOT EXISTS (
  SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access' AND policy_version=8
    AND event_type='document_registered'
);

-- Retire only the current publication status of v7. Its document, Rule Set,
-- graph pin, audit decisions, and all historical process pins remain intact.
WITH retired AS (
  UPDATE public.policy_registry_documents
  SET status='retired'
  WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>8
  RETURNING version
)
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',version,'retired','system-bootstrap',
  jsonb_build_object('replaced_by_version',8)
FROM retired
WHERE NOT EXISTS (
  SELECT 1 FROM public.policy_registry_publication_history h
  WHERE h.policy_id='sisflow-governance-access'
    AND h.policy_version=retired.version AND h.event_type='retired'
);

UPDATE public.policy_registry_documents
SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access' AND version=8 AND status='draft';

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',8,'published','system-bootstrap',
  jsonb_build_object('source','Governance Policy Graph v22','rule_count',184,'rule_set_version',8)
WHERE NOT EXISTS (
  SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access' AND policy_version=8
    AND event_type='published'
);

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=8 AND status='published'
  ) THEN
    RAISE EXCEPTION 'Governance Registry document v8 was not published';
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=22
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=8
  ) THEN
    RAISE EXCEPTION 'Policy Graph v22 -> Rule Set v8 pin is missing';
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=21
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=7
  ) THEN
    RAISE EXCEPTION 'historical Policy Graph v21 -> Rule Set v7 pin changed or missing';
  END IF;
END $$;

COMMIT;
