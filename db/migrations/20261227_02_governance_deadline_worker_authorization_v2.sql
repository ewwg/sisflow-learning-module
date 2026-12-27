-- Corrective additive release: Governance Policy Graph v21 -> normalized Registry Rule Set v7.
-- v6 and the immutable v20 -> v6 pin are intentionally preserved as published history.
-- The source Governance Graph uses allow/deny; normalized Registry effects use allowed/not_allowed.
BEGIN;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_graph_definitions
    WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
      AND version=21 AND status='published'
      AND jsonb_array_length(definition->'definition'->'rules')=240
  ) THEN
    RAISE EXCEPTION 'published sisflow-ai-governance-policy@21 (240 rules) is required; run governance-bootstrap first';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=6
  ) THEN RAISE EXCEPTION 'Registry source document v6 is required'; END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=20
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=6
  ) THEN RAISE EXCEPTION 'immutable Policy Graph v20 -> Rule Set v6 pin is required'; END IF;
  IF EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=21
  ) THEN RAISE EXCEPTION 'Policy Graph v21 already has a pin; refusing to replace it'; END IF;
END $$;

INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT 'sisflow-governance-access',7,'draft',
  jsonb_set(
    jsonb_set(d.document,'{version}','7'::jsonb),
    '{source_graph_version}','21'::jsonb
  ) || jsonb_build_object('source','Normalized-effect corrective release from published Governance Policy Graph sisflow-ai-governance-policy@21; additive deadline-worker escalation rule'),
  'system-bootstrap'
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-governance-access' AND d.version=6
ON CONFLICT(policy_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rule_sets(rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata)
VALUES('sisflow-governance-access.default',7,'sisflow-governance-access',7,'governance.action','governance',
  jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',21,
    'migration','20261227_02_governance_deadline_worker_authorization_v2.sql',
    'effect_mapping',jsonb_build_object('allow','allowed','deny','not_allowed'),
    'relation_projection','same_operation_conflicting_effects_only'))
ON CONFLICT(rule_set_id,version) DO NOTHING;

-- Translate legacy Governance graph effects to the Authorization Engine vocabulary.
INSERT INTO public.policy_registry_rules(rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata)
SELECT 'sisflow-governance-access.default',7,r.value->>'id',COALESCE((r.value->>'priority')::integer,0),
       (r.ordinality-1)::integer,
       CASE r.value->>'effect'
         WHEN 'allow' THEN 'allowed'
         WHEN 'deny' THEN 'not_allowed'
         ELSE r.value->>'effect'
       END,
       COALESCE(r.value->'when','[]'::jsonb),
       COALESCE(r.value->>'rationale',''),COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=7
ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO NOTHING;

WITH rules AS (
  SELECT r.rule_id,r.effect,r.priority,
    (SELECT c.value->>'value' FROM jsonb_array_elements(r.conditions) c(value)
     WHERE c.value->>'path'='operation.name' AND c.value->>'operator'='equals' LIMIT 1) AS operation_name
  FROM public.policy_registry_rules r
  WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=7
)
INSERT INTO public.policy_registry_rule_relations(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata)
SELECT 'sisflow-governance-access.default',7,higher.rule_id,lower.rule_id,'overrides',
  jsonb_build_object('semantics','same_operation_priority_conflict','operation_name',higher.operation_name,
    'source_priority',higher.priority,'target_priority',lower.priority,
    'source_effect',higher.effect,'target_effect',lower.effect)
FROM rules higher JOIN rules lower
  ON lower.operation_name=higher.operation_name AND lower.operation_name IS NOT NULL AND lower.rule_id<>higher.rule_id
WHERE higher.effect<>lower.effect AND
  (higher.priority>lower.priority OR (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'))
ON CONFLICT(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type) DO NOTHING;

DO $$
DECLARE n integer; distinct_orders integer; min_order integer; max_order integer;
BEGIN
  SELECT count(*),count(DISTINCT rule_order),min(rule_order),max(rule_order)
    INTO n,distinct_orders,min_order,max_order
  FROM public.policy_registry_rules
  WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=7;
  IF n<>240 OR distinct_orders<>240 OR min_order<>0 OR max_order<>239 THEN
    RAISE EXCEPTION 'Registry v7 rule-order invariant failed: count %, distinct %, min %, max %',n,distinct_orders,min_order,max_order;
  END IF;
  IF EXISTS (
    SELECT 1 FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=7
      AND effect NOT IN ('allowed','not_allowed')
  ) THEN RAISE EXCEPTION 'Registry v7 contains a non-normalized authorization effect'; END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=7
      AND rule_id='governance-deadline-worker-can-escalate-overdue-request'
      AND effect='allowed'
      AND conditions @> '[{"path":"operation.name","operator":"equals","value":"governance.request.deadline_escalate"},{"path":"subject.role.governance-deadline-worker","operator":"equals","value":true},{"path":"resource.target.role.owner","operator":"equals","value":true}]'::jsonb
  ) THEN RAISE EXCEPTION 'normalized deadline-worker allow rule is missing or malformed'; END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins(policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by)
VALUES('sisflow-ai-governance-policy',21,'sisflow-governance-access.default',7,'system-bootstrap');

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',7,'document_registered','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v21','rule_count',240,'rule_set_version',7,
         'effect_mapping',jsonb_build_object('allow','allowed','deny','not_allowed'))
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access' AND policy_version=7 AND event_type='document_registered');

-- Keep prior document JSON, normalized rows, audit history and pins untouched.
-- Only its current publication status is retired as part of normal version publication.
WITH retired AS (
  UPDATE public.policy_registry_documents SET status='retired'
  WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>7
  RETURNING version
)
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',version,'retired','system-bootstrap',jsonb_build_object('replaced_by_version',7)
FROM retired
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history h
  WHERE h.policy_id='sisflow-governance-access' AND h.policy_version=retired.version AND h.event_type='retired');

UPDATE public.policy_registry_documents
SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access' AND version=7 AND status='draft';

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',7,'published','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v21','rule_count',240,'rule_set_version',7)
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access' AND policy_version=7 AND event_type='published');

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.policy_registry_documents
      WHERE policy_id='sisflow-governance-access' AND version=7 AND status='published') THEN
    RAISE EXCEPTION 'Governance Registry document v7 was not published';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins
      WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=21
        AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=7) THEN
    RAISE EXCEPTION 'Policy Graph v21 -> Rule Set v7 pin is missing';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins
      WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=20
        AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=6) THEN
    RAISE EXCEPTION 'historical Policy Graph v20 -> Rule Set v6 pin changed or missing';
  END IF;
END $$;

COMMIT;
