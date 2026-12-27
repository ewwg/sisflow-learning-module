-- Governance deadline worker authorization: Policy Graph v20 -> Registry Rule Set v6.
-- Additive only. Existing graph versions, registry versions, pins, processes and audit rows remain untouched.
BEGIN;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_graph_definitions
    WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
      AND version=20 AND status='published'
      AND jsonb_array_length(definition->'definition'->'rules')=240
  ) THEN
    RAISE EXCEPTION 'published sisflow-ai-governance-policy@20 (240 rules) is required; run governance-bootstrap first';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=5 AND status='published'
  ) THEN RAISE EXCEPTION 'published Governance Registry document v5 is required'; END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=19
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=5
  ) THEN RAISE EXCEPTION 'historical Policy Graph v19 -> Rule Set v5 pin is required and must remain unchanged'; END IF;
END $$;

INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT 'sisflow-governance-access',6,'draft',
  jsonb_set(
    jsonb_set(d.document,'{version}','6'::jsonb),
    '{source_graph_version}','20'::jsonb
  ) || jsonb_build_object('source','Imported from published Governance Policy Graph sisflow-ai-governance-policy@20; additive deadline-worker escalation rule'),
  'system-bootstrap'
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-governance-access' AND d.version=5
ON CONFLICT(policy_id,version) DO NOTHING;

-- Append one normalized rule. The document source rule and normalized condition
-- set intentionally bind the system principal, the interaction namespace and
-- an Owner target; no human/AI participant receives this operation.
UPDATE public.policy_registry_documents
SET document=jsonb_set(
  document,'{rules}',
  (document->'rules') || jsonb_build_array(jsonb_build_object(
    'id','governance-deadline-worker-can-escalate-overdue-request',
    'priority',100,
    'effect','allow',
    'when',jsonb_build_array(
      jsonb_build_object('path','operation.name','operator','equals','value','governance.request.deadline_escalate'),
      jsonb_build_object('path','subject.role.governance-deadline-worker','operator','equals','value',true),
      jsonb_build_object('path','resource.target.role.owner','operator','equals','value',true)
    ),
    'rationale','The trusted Governance deadline worker may notify the Owner about an overdue interdepartmental request; this grants no decision, assignment or sanction authority.',
    'metadata',jsonb_build_object('source_rule',jsonb_build_object(
      'id','governance-deadline-worker-can-escalate-overdue-request',
      'subject_role','governance-deadline-worker',
      'command','governance.request.deadline_escalate',
      'resource','interaction.*','effect','allow','priority',100,'target_role','owner',
      'conditions',jsonb_build_array()
    ))
  )),
  true
)
WHERE policy_id='sisflow-governance-access' AND version=6 AND status='draft'
  AND NOT (document->'rules' @> '[{"id":"governance-deadline-worker-can-escalate-overdue-request"}]'::jsonb);

DO $$
DECLARE n integer;
BEGIN
  SELECT jsonb_array_length(document->'rules') INTO n
  FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND version=6;
  IF n<>240 THEN RAISE EXCEPTION 'Registry v6 must contain 240 rules, found %',n; END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=6
      AND document->'rules' @> '[{"id":"governance-deadline-worker-can-escalate-overdue-request"}]'::jsonb
  ) THEN RAISE EXCEPTION 'deadline-worker rule missing from Registry document v6'; END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets(rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata)
VALUES('sisflow-governance-access.default',6,'sisflow-governance-access',6,'governance.action','governance',
  jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',20,
    'migration','20261227_01_governance_deadline_worker_authorization.sql',
    'relation_projection','same_operation_conflicting_effects_only'))
ON CONFLICT(rule_set_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rules(rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata)
SELECT 'sisflow-governance-access.default',6,r.value->>'id',COALESCE((r.value->>'priority')::integer,0),
       (r.ordinality-1)::integer,r.value->>'effect',COALESCE(r.value->'when','[]'::jsonb),
       COALESCE(r.value->>'rationale',''),COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=6
ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO NOTHING;

WITH rules AS (
  SELECT r.rule_id,r.effect,r.priority,
    (SELECT c.value->>'value' FROM jsonb_array_elements(r.conditions) c(value)
     WHERE c.value->>'path'='operation.name' AND c.value->>'operator'='equals' LIMIT 1) AS operation_name
  FROM public.policy_registry_rules r
  WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=6
)
INSERT INTO public.policy_registry_rule_relations(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata)
SELECT 'sisflow-governance-access.default',6,higher.rule_id,lower.rule_id,'overrides',
  jsonb_build_object('semantics','same_operation_priority_conflict','operation_name',higher.operation_name,
    'source_priority',higher.priority,'target_priority',lower.priority,
    'source_effect',higher.effect,'target_effect',lower.effect)
FROM rules higher JOIN rules lower
  ON lower.operation_name=higher.operation_name AND lower.operation_name IS NOT NULL AND lower.rule_id<>higher.rule_id
WHERE higher.effect<>lower.effect AND
  (higher.priority>lower.priority OR (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'))
ON CONFLICT(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type) DO NOTHING;

DO $$
BEGIN
  IF (SELECT count(*) FROM public.policy_registry_rules
      WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=6)<>240 THEN
    RAISE EXCEPTION 'Registry Rule Set v6 must contain exactly 240 normalized rules';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=6
      AND rule_id='governance-deadline-worker-can-escalate-overdue-request'
      AND effect='allow'
      AND conditions @> '[{"path":"operation.name","operator":"equals","value":"governance.request.deadline_escalate"},{"path":"subject.role.governance-deadline-worker","operator":"equals","value":true},{"path":"resource.target.role.owner","operator":"equals","value":true}]'::jsonb
  ) THEN RAISE EXCEPTION 'deadline worker rule conditions were not normalized exactly'; END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins(policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by)
VALUES('sisflow-ai-governance-policy',20,'sisflow-governance-access.default',6,'system-bootstrap')
ON CONFLICT(policy_graph_id,policy_graph_version) DO NOTHING;

WITH retired AS (
  UPDATE public.policy_registry_documents SET status='retired'
  WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>6
  RETURNING version
)
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',version,'retired','system-bootstrap',jsonb_build_object('replaced_by_version',6)
FROM retired
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history h
  WHERE h.policy_id='sisflow-governance-access' AND h.policy_version=retired.version AND h.event_type='retired');

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',6,'document_registered','system-bootstrap',
  jsonb_build_object('source_graph_version',20,'rule_count',240,'rule_set_version',6)
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access' AND policy_version=6 AND event_type='document_registered');

UPDATE public.policy_registry_documents SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access' AND version=6 AND status='draft';
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',6,'published','system-bootstrap',jsonb_build_object('source_graph_version',20,'rule_set_version',6,'rule_count',240)
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access' AND policy_version=6 AND event_type='published');

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=19
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=5) THEN
    RAISE EXCEPTION 'historical v19 -> v5 pin must remain unchanged';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins
    WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=20
      AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=6) THEN
    RAISE EXCEPTION 'new v20 -> v6 pin is missing';
  END IF;
  IF (SELECT count(*) FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND status='published')<>1 THEN
    RAISE EXCEPTION 'Governance Policy Registry must have exactly one published document';
  END IF;
END $$;
COMMIT;
