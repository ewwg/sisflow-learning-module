BEGIN;

-- Governance Policy Graph v24 / Organization Graph v10.
-- This release uses a new Registry policy/rule-set identity so the already
-- published Registry v9 document and Rule Set v9 remain untouched.
-- Department membership facts must be resolved by the server from the exact
-- Organization Graph pinned to each process; this migration does not fabricate
-- their runtime values.

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_graph_definitions
    WHERE graph_type='organization' AND graph_id='sisflow-organization'
      AND version=10 AND status='published'
  ) THEN
    RAISE EXCEPTION 'published sisflow-organization@10 is required; run governance-bootstrap first';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_graph_definitions
    WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
      AND version=24 AND status='published'
      AND jsonb_array_length(definition->'definition'->'rules')=192
  ) THEN
    RAISE EXCEPTION 'published sisflow-ai-governance-policy@24 (192 rules) is required; run governance-bootstrap first';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=9 AND status='published'
  ) THEN
    RAISE EXCEPTION 'published Governance Registry document v9 is required as the historical baseline';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=23
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=9
  ) THEN
    RAISE EXCEPTION 'historical Policy Graph v23 -> Rule Set v9 pin is required';
  END IF;
  IF EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access-v24'
  ) OR EXISTS (
    SELECT 1 FROM public.policy_registry_rule_sets
    WHERE rule_set_id='sisflow-governance-access-v24.default'
  ) OR EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=24
  ) THEN
    RAISE EXCEPTION 'Registry v24 artifacts already exist; refusing to overwrite or reinterpret them';
  END IF;
END $$;

DO $$
DECLARE head_rule_count integer; specialist_management_allows integer;
BEGIN
  SELECT count(*) INTO head_rule_count
  FROM public.governance_graph_definitions g,
       LATERAL jsonb_array_elements(g.definition->'definition'->'rules') r(value)
  WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=24
    AND r.value->>'subject_role' IN ('methodology_head','regime_control_head','profile_block_head','administrative_apparatus_head')
    AND r.value->>'command' IN ('directive.issue','assignment.create','assignment.review_result',
      'assignment.resolve_blocker','assignment.resolve_clarification')
    AND r.value->>'effect'='allow';
  IF head_rule_count<>20 THEN
    RAISE EXCEPTION 'Policy v24 expected 20 department-head management rules, found %',head_rule_count;
  END IF;

  SELECT count(*) INTO specialist_management_allows
  FROM public.governance_graph_definitions g,
       LATERAL jsonb_array_elements(g.definition->'definition'->'rules') r(value)
  WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=24
    AND r.value->>'subject_role' IN ('curator','trainer','psychologist','content_provider')
    AND r.value->>'command' IN ('directive.issue','assignment.create','assignment.review_result')
    AND r.value->>'effect'='allow';
  IF specialist_management_allows<>0 THEN
    RAISE EXCEPTION 'Policy v24 still contains % specialist management allow rules',specialist_management_allows;
  END IF;

  IF EXISTS (
    SELECT 1 FROM public.governance_graph_definitions g,
      LATERAL jsonb_array_elements(g.definition->'definition'->'rules') r(value)
    WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=24
      AND r.value->>'id'='owner-can-assign-ai-roles'
  ) THEN
    RAISE EXCEPTION 'Policy v24 retains the broad Owner-to-any-agent assignment rule';
  END IF;

  IF (SELECT count(*) FROM public.governance_graph_definitions g,
      LATERAL jsonb_array_elements(g.definition->'definition'->'rules') r(value)
    WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=24
      AND r.value->>'subject_role'='owner'
      AND r.value->>'command'='assignment.create'
      AND r.value->>'effect'='allow'
      AND r.value->>'target_role' IN ('methodology_head','regime_control_head','profile_block_head','administrative_apparatus_head')) <> 4 THEN
    RAISE EXCEPTION 'Policy v24 must allow Owner assignment to exactly the four department heads (plus separate learner rule)';
  END IF;
END $$;

-- Fact contracts describe trusted, process-pinned membership facts. A missing
-- provider result remains indeterminate; the Registry must never infer false.
INSERT INTO public.policy_registry_fact_definitions(
  fact_key,value_type,description,owner,source_document_id,source_document_version,
  normative_status,status,metadata
)
SELECT key,'boolean',description,'governance-department-membership-resolver',
  'sisflow-organization','8','approved','active',
  jsonb_build_object('server_resolved',true,'source_graph_id','sisflow-organization',
    'source_graph_version','process-pinned','fail_closed',true,'provider_implementation_required',true)
FROM (VALUES
  ('subject.department.methodology','Whether the acting participant belongs to the Methodology Department.'),
  ('subject.department.regime_control','Whether the acting participant belongs to the Regime and Control Department.'),
  ('subject.department.profile_block','Whether the acting participant belongs to the Profile Block.'),
  ('subject.department.administrative_apparatus','Whether the acting participant belongs to the Administrative Apparatus.'),
  ('resource.target.department.methodology','Whether the target participant belongs to the Methodology Department.'),
  ('resource.target.department.regime_control','Whether the target participant belongs to the Regime and Control Department.'),
  ('resource.target.department.profile_block','Whether the target participant belongs to the Profile Block.'),
  ('resource.target.department.administrative_apparatus','Whether the target participant belongs to the Administrative Apparatus.')
) AS facts(key,description)
ON CONFLICT(fact_key) DO NOTHING;

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM public.policy_registry_fact_definitions
    WHERE fact_key IN (
      'subject.department.methodology','subject.department.regime_control',
      'subject.department.profile_block','subject.department.administrative_apparatus',
      'resource.target.department.methodology','resource.target.department.regime_control',
      'resource.target.department.profile_block','resource.target.department.administrative_apparatus'
    ) AND (value_type<>'boolean' OR owner<>'governance-department-membership-resolver'
      OR normative_status<>'approved' OR status<>'active')
  ) THEN
    RAISE EXCEPTION 'department membership fact definitions conflict with the trusted resolver contract';
  END IF;
END $$;

-- Create an independent Registry document identity. Do not retire, update, or
-- otherwise mutate sisflow-governance-access@9.
WITH source AS (
  SELECT definition->'definition' AS graph
  FROM public.governance_graph_definitions
  WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
    AND version=24 AND status='published'
), normalized AS (
  SELECT r.value AS source_rule, r.ordinality,
    jsonb_build_array(
      jsonb_build_object('path',CASE WHEN r.value->>'subject_role'='*'
        THEN 'subject.role.any' ELSE 'subject.role.'||(r.value->>'subject_role') END,
        'operator','equals','value',true),
      jsonb_build_object('path','operation.name','operator','equals','value',r.value->>'command'),
      jsonb_build_object('path','resource.matches.'||(r.value->>'resource'),'operator','equals','value',true)
    )
    || CASE WHEN NULLIF(r.value->>'target_kind','') IS NULL THEN '[]'::jsonb
      ELSE jsonb_build_array(jsonb_build_object('path','resource.target.kind','operator','equals','value',r.value->>'target_kind')) END
    || CASE WHEN NULLIF(r.value->>'target_role','') IS NULL THEN '[]'::jsonb
      ELSE jsonb_build_array(jsonb_build_object('path','resource.target.role.'||(r.value->>'target_role'),'operator','equals','value',true)) END
    || COALESCE((
      SELECT jsonb_agg(jsonb_build_object(
        'path',CASE c.value->>'path' WHEN 'created_by' THEN 'resource.created_by'
          WHEN 'actor.kind' THEN 'subject.kind' ELSE c.value->>'path' END,
        'operator',c.value->>'operator','value',c.value->'value') ORDER BY c.ordinality)
      FROM jsonb_array_elements(COALESCE(r.value->'conditions','[]'::jsonb))
        WITH ORDINALITY AS c(value,ordinality)
    ),'[]'::jsonb) AS conditions
  FROM source CROSS JOIN LATERAL jsonb_array_elements(source.graph->'rules')
    WITH ORDINALITY AS r(value,ordinality)
), document AS (
  SELECT jsonb_build_object(
    'policy_id','sisflow-governance-access-v24','version',1,'scope','governance',
    'source','Assignment authority release from Governance Policy Graph v24 and Organization Graph v10',
    'source_graph_id','sisflow-ai-governance-policy','source_graph_version',24,
    'source_organization_graph_id','sisflow-organization','source_organization_graph_version',10,
    'rules',jsonb_agg(jsonb_build_object(
      'id',source_rule->>'id',
      'effect',CASE source_rule->>'effect' WHEN 'allow' THEN 'allowed' WHEN 'deny' THEN 'not_allowed' END,
      'priority',COALESCE((source_rule->>'priority')::integer,0),
      'when',conditions,
      'rationale','Governance Policy Graph v24 rule: '||(source_rule->>'id'),
      'metadata',jsonb_build_object('source_rule',source_rule)
    ) ORDER BY ordinality)
  ) AS value
  FROM normalized
)
INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT 'sisflow-governance-access-v24',1,'draft',value,'system-bootstrap' FROM document;

DO $$
DECLARE n integer;
BEGIN
  SELECT jsonb_array_length(document->'rules') INTO n
  FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access-v24' AND version=1;
  IF n IS DISTINCT FROM 192 THEN RAISE EXCEPTION 'Governance Registry v24 expected 192 rules, found %',n; END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets(
  rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata
)
VALUES(
  'sisflow-governance-access-v24.default',1,'sisflow-governance-access-v24',1,
  'governance.action','governance',
  jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',24,
    'source_organization_graph_id','sisflow-organization','source_organization_graph_version',10,
    'migration','20270101_01_governance_assignment_authority_matrix_v24.sql')
);

INSERT INTO public.policy_registry_rules(
  rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata
)
SELECT 'sisflow-governance-access-v24.default',1,r.value->>'id',
  COALESCE((r.value->>'priority')::integer,0),(r.ordinality-1)::integer,
  r.value->>'effect',COALESCE(r.value->'when','[]'::jsonb),
  COALESCE(r.value->>'rationale',''),COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access-v24' AND d.version=1;

-- Rebuild the complete override relation projection for the new Rule Set.
-- Historical Rule Set v9 relations are neither updated nor copied in-place.
INSERT INTO public.policy_registry_rule_relations(
  rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata
)
SELECT higher.rule_set_id,1,higher.rule_id,lower.rule_id,'overrides',
  jsonb_build_object('semantics','legacy_governance_priority',
    'source_priority',higher.priority,'target_priority',lower.priority,
    'source_effect',higher.effect,'target_effect',lower.effect,
    'tie_break',CASE WHEN higher.priority=lower.priority
      AND higher.effect='not_allowed' AND lower.effect='allowed'
      THEN 'deny_over_allow' ELSE 'higher_priority' END)
FROM public.policy_registry_rules higher
JOIN public.policy_registry_rules lower
  ON lower.rule_set_id=higher.rule_set_id AND lower.rule_set_version=higher.rule_set_version
WHERE higher.rule_set_id='sisflow-governance-access-v24.default'
  AND higher.rule_set_version=1 AND higher.rule_id<>lower.rule_id
  AND (higher.priority>lower.priority OR
    (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'));

INSERT INTO public.governance_policy_registry_pins(
  policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by
)
VALUES('sisflow-ai-governance-policy',24,'sisflow-governance-access-v24.default',1,'system-bootstrap');

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
VALUES('sisflow-governance-access-v24',1,'document_registered','system-bootstrap',
  jsonb_build_object('source_graph_version',24,'organization_graph_version',10,'rule_count',192,
    'preserved_historical_registry_document','sisflow-governance-access@9'));

UPDATE public.policy_registry_documents
SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access-v24' AND version=1 AND status='draft';
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
VALUES('sisflow-governance-access-v24',1,'published','system-bootstrap',
  jsonb_build_object('source_graph_version',24,'organization_graph_version',10,'rule_count',192));

DO $$
DECLARE n integer; distinct_orders integer; min_order integer; max_order integer;
    expected_relations integer; actual_relations integer;
BEGIN
  SELECT count(*),count(DISTINCT rule_order),min(rule_order),max(rule_order)
    INTO n,distinct_orders,min_order,max_order
  FROM public.policy_registry_rules
  WHERE rule_set_id='sisflow-governance-access-v24.default' AND rule_set_version=1;
  IF n<>192 OR distinct_orders<>192 OR min_order<>0 OR max_order<>191 THEN
    RAISE EXCEPTION 'Governance Rule Set v24 order invariant failed: count %, distinct %, min %, max %',
      n,distinct_orders,min_order,max_order;
  END IF;

  SELECT count(*) INTO expected_relations FROM public.policy_registry_rules higher
  JOIN public.policy_registry_rules lower
    ON lower.rule_set_id=higher.rule_set_id AND lower.rule_set_version=higher.rule_set_version
  WHERE higher.rule_set_id='sisflow-governance-access-v24.default'
    AND higher.rule_set_version=1 AND higher.rule_id<>lower.rule_id
    AND (higher.priority>lower.priority OR
      (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'));
  SELECT count(*) INTO actual_relations FROM public.policy_registry_rule_relations
  WHERE rule_set_id='sisflow-governance-access-v24.default'
    AND rule_set_version=1 AND relation_type='overrides';
  IF actual_relations<>expected_relations THEN
    RAISE EXCEPTION 'Governance Rule Set v24 relation invariant failed: expected %, found %',
      expected_relations,actual_relations;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=24
      AND rule_set_id='sisflow-governance-access-v24.default' AND rule_set_version=1
  ) THEN RAISE EXCEPTION 'Policy Graph v24 -> new Rule Set v1 pin missing'; END IF;

  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=23
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=9
  ) THEN RAISE EXCEPTION 'Historical Policy Graph v23 -> Rule Set v9 pin changed or missing'; END IF;

  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=9 AND status='published'
  ) THEN RAISE EXCEPTION 'Historical Registry document v9 was modified'; END IF;
END $$;

COMMIT;
