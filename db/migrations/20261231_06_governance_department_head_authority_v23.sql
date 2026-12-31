BEGIN;

-- Governance Policy Graph v23 / Organization Graph v8.
-- Department heads receive operational directive and assignment authority.
-- Specialists cannot issue directives, create assignments, or review/accept
-- their own assignment results. Department heads review assignments they created.
-- Assignment creation is limited to active agents who are members of the
-- actor's department in the process-pinned Organization Graph. Existing
-- published versions, historical pins, decisions and process snapshots remain immutable.

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_graph_definitions
    WHERE graph_type='organization' AND graph_id='sisflow-organization'
      AND version=8 AND status='published'
  ) THEN
    RAISE EXCEPTION 'published sisflow-organization@8 is required; run governance-bootstrap first';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_graph_definitions
    WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
      AND version=23 AND status='published'
      AND jsonb_array_length(definition->'definition'->'rules')=189
  ) THEN
    RAISE EXCEPTION 'published sisflow-ai-governance-policy@23 (189 rules) is required; run governance-bootstrap first';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=8 AND status='published'
  ) THEN
    RAISE EXCEPTION 'published Governance Registry document v8 is required';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=22
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=8
  ) THEN
    RAISE EXCEPTION 'immutable Policy Graph v22 -> Rule Set v8 pin is required';
  END IF;
  IF EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=23
  ) THEN
    RAISE EXCEPTION 'Policy Graph v23 already has a Registry pin; refusing to replace it';
  END IF;
END $$;

DO $$
DECLARE head_rule_count integer; specialist_management_allows integer;
BEGIN
  SELECT count(*) INTO head_rule_count
  FROM public.governance_graph_definitions g,
       LATERAL jsonb_array_elements(g.definition->'definition'->'rules') r(value)
  WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=23
    AND r.value->>'subject_role' IN ('methodology_head','regime_control_head','profile_block_head','administrative_apparatus_head')
    AND r.value->>'command' IN ('directive.issue','assignment.create','assignment.review_result',
      'assignment.resolve_blocker','assignment.resolve_clarification')
    AND r.value->>'effect'='allow';
  IF head_rule_count<>20 THEN
    RAISE EXCEPTION 'Policy v23 expected 20 department-head management rules, found %',head_rule_count;
  END IF;

  SELECT count(*) INTO specialist_management_allows
  FROM public.governance_graph_definitions g,
       LATERAL jsonb_array_elements(g.definition->'definition'->'rules') r(value)
  WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=23
    AND r.value->>'subject_role' IN ('curator','trainer','psychologist','content_provider')
    AND r.value->>'command' IN ('directive.issue','assignment.create','assignment.review_result')
    AND r.value->>'effect'='allow';
  IF specialist_management_allows<>0 THEN
    RAISE EXCEPTION 'Policy v23 still contains % specialist management allow rules',specialist_management_allows;
  END IF;
END $$;

-- Register only the trusted department-membership facts produced by the
-- resolver from the process-pinned Organization Graph.
INSERT INTO public.policy_registry_fact_definitions(
  fact_key,value_type,description,owner,source_document_id,source_document_version,
  normative_status,status,metadata
)
SELECT key,'boolean',description,'governance-department-membership-resolver',
  'sisflow-organization','8','approved','active',
  jsonb_build_object('server_resolved',true,'source_graph_id','sisflow-organization',
    'source_graph_version',8,'fail_closed',true)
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
    ) AND (value_type<>'boolean' OR owner<>'governance-department-membership-resolver' OR normative_status<>'approved' OR status<>'active')
  ) THEN
    RAISE EXCEPTION 'department membership fact definitions conflict with the reviewed server resolver contract';
  END IF;
END $$;

-- Build Registry v9 directly from immutable Policy Graph v23.
WITH source AS (
  SELECT definition->'definition' AS graph
  FROM public.governance_graph_definitions
  WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
    AND version=23 AND status='published'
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
    'policy_id','sisflow-governance-access','version',9,'scope','governance',
    'source','Department-head authority release from Governance Policy Graph v23 and Organization Graph v8',
    'source_graph_id','sisflow-ai-governance-policy','source_graph_version',23,
    'source_organization_graph_id','sisflow-organization','source_organization_graph_version',8,
    'rules',jsonb_agg(jsonb_build_object(
      'id',source_rule->>'id',
      'effect',CASE source_rule->>'effect' WHEN 'allow' THEN 'allowed' WHEN 'deny' THEN 'not_allowed' END,
      'priority',COALESCE((source_rule->>'priority')::integer,0),
      'when',conditions,
      'rationale','Governance Policy Graph v23 rule: '||(source_rule->>'id'),
      'metadata',jsonb_build_object('source_rule',source_rule)
    ) ORDER BY ordinality)
  ) AS value
  FROM normalized
)
INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT 'sisflow-governance-access',9,'draft',value,'system-bootstrap' FROM document
ON CONFLICT(policy_id,version) DO NOTHING;

DO $$
DECLARE n integer;
BEGIN
  SELECT jsonb_array_length(document->'rules') INTO n
  FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND version=9;
  IF n IS DISTINCT FROM 189 THEN RAISE EXCEPTION 'Governance Registry v9 expected 189 rules, found %',n; END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets(
  rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata
)
VALUES(
  'sisflow-governance-access.default',9,'sisflow-governance-access',9,
  'governance.action','governance',
  jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',23,
    'source_organization_graph_id','sisflow-organization','source_organization_graph_version',8,
    'migration','20261231_06_governance_department_head_authority_v23.sql')
)
ON CONFLICT(rule_set_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rules(
  rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata
)
SELECT 'sisflow-governance-access.default',9,r.value->>'id',
  COALESCE((r.value->>'priority')::integer,0),(r.ordinality-1)::integer,
  r.value->>'effect',r.value->'when',r.value->>'rationale',COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=9
ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO NOTHING;

-- Preserve only relations whose source and target rules both remain in v9.
INSERT INTO public.policy_registry_rule_relations(
  rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata
)
SELECT old.rule_set_id,9,old.source_rule_id,old.target_rule_id,old.relation_type,old.metadata
FROM public.policy_registry_rule_relations old
JOIN public.policy_registry_rules source_rule
  ON source_rule.rule_set_id='sisflow-governance-access.default'
 AND source_rule.rule_set_version=9 AND source_rule.rule_id=old.source_rule_id
JOIN public.policy_registry_rules target_rule
  ON target_rule.rule_set_id='sisflow-governance-access.default'
 AND target_rule.rule_set_version=9 AND target_rule.rule_id=old.target_rule_id
WHERE old.rule_set_id='sisflow-governance-access.default' AND old.rule_set_version=8
ON CONFLICT DO NOTHING;

INSERT INTO public.governance_policy_registry_pins(
  policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by
)
VALUES('sisflow-ai-governance-policy',23,'sisflow-governance-access.default',9,'system-bootstrap');

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
VALUES('sisflow-governance-access',9,'document_registered','system-bootstrap',
  jsonb_build_object('source_graph_version',23,'organization_graph_version',8,'rule_count',189,
    'removed_specialist_management_allow_rules',15,'added_department_head_rules',20));

UPDATE public.policy_registry_documents
SET status='retired'
WHERE policy_id='sisflow-governance-access' AND version=8 AND status='published';
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
VALUES('sisflow-governance-access',8,'retired','system-bootstrap',jsonb_build_object('replaced_by_version',9));

UPDATE public.policy_registry_documents
SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access' AND version=9 AND status='draft';
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
VALUES('sisflow-governance-access',9,'published','system-bootstrap',
  jsonb_build_object('source_graph_version',23,'organization_graph_version',8,'rule_count',189));

DO $$
DECLARE n integer;
BEGIN
  SELECT count(*) INTO n FROM public.policy_registry_rules
  WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=9;
  IF n<>189 THEN RAISE EXCEPTION 'Governance Rule Set v9 expected 189 normalized rules, found %',n; END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=23
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=9
  ) THEN RAISE EXCEPTION 'Policy Graph v23 -> Rule Set v9 pin missing'; END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=22
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=8
  ) THEN RAISE EXCEPTION 'Historical Policy Graph v22 -> Rule Set v8 pin changed or missing'; END IF;
END $$;

COMMIT;
