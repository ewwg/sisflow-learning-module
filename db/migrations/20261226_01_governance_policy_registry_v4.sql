-- SisFlow Governance Policy Registry v4: complete active runtime operation coverage.
-- Source: immutable Governance Policy Graph sisflow-ai-governance-policy@18.
-- Existing v1-v3 documents, Rule Sets, graph versions and process pins remain unchanged.
BEGIN;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.governance_graph_definitions
        WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
          AND version=18 AND status='published'
          AND jsonb_array_length(definition->'definition'->'rules')=239
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy@18 (239 rules) is required; run governance-bootstrap first';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND version=3 AND status='published'
    ) THEN
        RAISE EXCEPTION 'published Governance Policy Registry document v3 is required';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_fact_definitions
        WHERE fact_key='resource.process.access' AND value_type='boolean'
          AND owner='governance-process-access-fact-provider'
          AND normative_status='approved' AND status='active'
    ) THEN
        RAISE EXCEPTION 'approved active resource.process.access fact definition is required';
    END IF;
END $$;

INSERT INTO public.policy_registry_fact_definitions (
    fact_key,value_type,description,owner,source_document_id,source_document_version,
    normative_status,status,metadata
) VALUES (
    'resource.target.is_subject','boolean',
    'Whether the server-resolved resource target is exactly the authenticated Governance subject.',
    'governance-target-binding-resolver','sisflow-ai-governance-policy','18',
    'approved','active',
    jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',18,
                       'fail_closed',true,'server_resolved_only',true)
) ON CONFLICT (fact_key) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_fact_definitions
        WHERE fact_key='resource.target.is_subject' AND value_type='boolean'
          AND owner='governance-target-binding-resolver'
          AND normative_status='approved' AND status='active'
    ) THEN
        RAISE EXCEPTION 'resource.target.is_subject Fact Registry definition conflicts with the trusted resolver contract';
    END IF;
END $$;

-- Preserve all normalized v3 rules and their process-access fact. Refresh source
-- provenance from v18, then append only the newly reviewed v18 source rules.
WITH source AS (
    SELECT definition->'definition' AS graph
    FROM public.governance_graph_definitions
    WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
      AND version=18 AND status='published'
),
source_rules AS (
    SELECT r.value AS source_rule,r.ordinality
    FROM source CROSS JOIN LATERAL jsonb_array_elements(source.graph->'rules')
      WITH ORDINALITY AS r(value,ordinality)
),
existing_rules AS (
    SELECT jsonb_agg(
        jsonb_set(rule_item.value,'{metadata,source_rule}',source_rule.source_rule,true)
        ORDER BY rule_item.ordinality
    ) AS rules
    FROM public.policy_registry_documents d
    CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules')
      WITH ORDINALITY AS rule_item(value,ordinality)
    JOIN source_rules source_rule ON source_rule.source_rule->>'id'=rule_item.value->>'id'
    WHERE d.policy_id='sisflow-governance-access' AND d.version=3
),
new_rules AS (
    SELECT jsonb_agg(
        jsonb_build_object(
            'id',source_rule->>'id',
            'effect',CASE source_rule->>'effect' WHEN 'allow' THEN 'allowed' WHEN 'deny' THEN 'not_allowed' ELSE NULL END,
            'priority',COALESCE((source_rule->>'priority')::integer,0),
            'when',
              jsonb_build_array(
                jsonb_build_object('path',CASE WHEN source_rule->>'subject_role'='*' THEN 'subject.role.any' ELSE 'subject.role.'||(source_rule->>'subject_role') END,'operator','equals','value',true),
                jsonb_build_object('path','operation.name','operator','equals','value',source_rule->>'command'),
                jsonb_build_object('path','resource.matches.'||(source_rule->>'resource'),'operator','equals','value',true)
              )
              || CASE WHEN NULLIF(source_rule->>'target_kind','') IS NULL THEN '[]'::jsonb ELSE jsonb_build_array(jsonb_build_object('path','resource.target.kind','operator','equals','value',source_rule->>'target_kind')) END
              || CASE WHEN NULLIF(source_rule->>'target_role','') IS NULL THEN '[]'::jsonb ELSE jsonb_build_array(jsonb_build_object('path','resource.target.role.'||(source_rule->>'target_role'),'operator','equals','value',true)) END
              || COALESCE((SELECT jsonb_agg(jsonb_build_object('path',CASE c.value->>'path' WHEN 'created_by' THEN 'resource.created_by' WHEN 'actor.kind' THEN 'subject.kind' ELSE c.value->>'path' END,'operator',c.value->>'operator','value',c.value->'value') ORDER BY c.ordinality)
                          FROM jsonb_array_elements(COALESCE(source_rule->'conditions','[]'::jsonb)) WITH ORDINALITY AS c(value,ordinality)),'[]'::jsonb),
            'rationale','Governance Policy Graph v18 rule: '||(source_rule->>'id'),
            'metadata',jsonb_build_object('source_rule',source_rule)
        ) ORDER BY ordinality
    ) AS rules
    FROM source_rules WHERE ordinality>179
),
new_document AS (
    SELECT jsonb_set(
        jsonb_set(d.document,'{version}','4'::jsonb),
        '{source_graph_version}','18'::jsonb
    ) || jsonb_build_object(
        'source','Imported from published Governance Policy Graph sisflow-ai-governance-policy@18',
        'rules',existing_rules.rules || COALESCE(new_rules.rules,'[]'::jsonb)
    ) AS document
    FROM public.policy_registry_documents d CROSS JOIN existing_rules CROSS JOIN new_rules
    WHERE d.policy_id='sisflow-governance-access' AND d.version=3
)
INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT 'sisflow-governance-access',4,'draft',document,'system-bootstrap' FROM new_document
ON CONFLICT(policy_id,version) DO NOTHING;

DO $$
DECLARE n integer; source_n integer; provenance_errors integer;
BEGIN
    SELECT jsonb_array_length(document->'rules') INTO n
    FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND version=4;
    SELECT jsonb_array_length(definition->'definition'->'rules') INTO source_n
    FROM public.governance_graph_definitions WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy' AND version=18 AND status='published';
    IF n IS DISTINCT FROM 239 OR source_n IS DISTINCT FROM 239 THEN
        RAISE EXCEPTION 'Governance Registry v4 source/import count mismatch: source %, imported %, expected 239',source_n,n;
    END IF;
    SELECT count(*) INTO provenance_errors
    FROM public.policy_registry_documents d
    CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') r(value)
    LEFT JOIN LATERAL jsonb_array_elements((SELECT g.definition->'definition'->'rules' FROM public.governance_graph_definitions g WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy' AND g.version=18 AND g.status='published')) s(value)
      ON s.value->>'id'=r.value->>'id'
    WHERE d.policy_id='sisflow-governance-access' AND d.version=4
      AND (s.value IS NULL OR r.value->'metadata'->'source_rule' IS DISTINCT FROM s.value);
    IF provenance_errors<>0 THEN RAISE EXCEPTION 'Governance Registry v4 has % source provenance mismatches',provenance_errors; END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets(rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata)
VALUES('sisflow-governance-access.default',4,'sisflow-governance-access',4,'governance.action','governance',
       jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',18,
                          'source_organization_graph_id','sisflow-organization','source_organization_graph_version',7,
                          'migration','20261226_01_governance_policy_registry_v4.sql',
                          'rule_order_source','source_document_array_ordinality'))
ON CONFLICT(rule_set_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rules(rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata)
SELECT 'sisflow-governance-access.default',4,r.value->>'id',COALESCE((r.value->>'priority')::integer,0),
       (r.ordinality-1)::integer,r.value->>'effect',COALESCE(r.value->'when','[]'::jsonb),
       COALESCE(r.value->>'rationale',''),COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=4
ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO NOTHING;

INSERT INTO public.policy_registry_rule_relations(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata)
SELECT higher.rule_set_id,4,higher.rule_id,lower.rule_id,'overrides',
       jsonb_build_object('semantics','legacy_governance_priority','source_priority',higher.priority,
                          'target_priority',lower.priority,'source_effect',higher.effect,'target_effect',lower.effect,
                          'tie_break',CASE WHEN higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed' THEN 'deny_over_allow' ELSE 'higher_priority' END)
FROM public.policy_registry_rules higher
JOIN public.policy_registry_rules lower ON lower.rule_set_id=higher.rule_set_id AND lower.rule_set_version=higher.rule_set_version
WHERE higher.rule_set_id='sisflow-governance-access.default' AND higher.rule_set_version=4
  AND higher.rule_id<>lower.rule_id
  AND (higher.priority>lower.priority OR (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'))
ON CONFLICT(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type) DO NOTHING;

DO $$
DECLARE n integer; distinct_orders integer; min_order integer; max_order integer; expected_relations integer; actual_relations integer;
BEGIN
    SELECT count(*),count(DISTINCT rule_order),min(rule_order),max(rule_order)
      INTO n,distinct_orders,min_order,max_order
    FROM public.policy_registry_rules WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4;
    IF n<>239 OR distinct_orders<>239 OR min_order<>0 OR max_order<>238 THEN
        RAISE EXCEPTION 'Governance Registry v4 rule-order invariant failed: count %, distinct %, min %, max %',n,distinct_orders,min_order,max_order;
    END IF;
    SELECT count(*) INTO expected_relations FROM public.policy_registry_rules higher
    JOIN public.policy_registry_rules lower ON lower.rule_set_id=higher.rule_set_id AND lower.rule_set_version=higher.rule_set_version
    WHERE higher.rule_set_id='sisflow-governance-access.default' AND higher.rule_set_version=4 AND higher.rule_id<>lower.rule_id
      AND (higher.priority>lower.priority OR (higher.priority=lower.priority AND higher.effect='not_allowed' AND lower.effect='allowed'));
    SELECT count(*) INTO actual_relations FROM public.policy_registry_rule_relations
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4 AND relation_type='overrides';
    IF actual_relations<>expected_relations THEN RAISE EXCEPTION 'Governance Registry v4 override relation count mismatch: expected %, found %',expected_relations,actual_relations; END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_rules WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4 AND rule_id='participant-can-create-own-assignment-schedule' AND conditions @> '[{"path":"resource.target.is_subject","operator":"equals","value":true}]'::jsonb) THEN
        RAISE EXCEPTION 'assignment.schedule.create same-subject condition is missing';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_rules WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=4 AND rule_id='local-user-superuser-can-workflow-start' AND effect='allowed' AND priority=1000) THEN
        RAISE EXCEPTION 'trusted local-user workflow.start superuser rule is missing';
    END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins(policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by)
VALUES('sisflow-ai-governance-policy',18,'sisflow-governance-access.default',4,'system-bootstrap')
ON CONFLICT(policy_graph_id,policy_graph_version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=17 AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=3) THEN
        RAISE EXCEPTION 'historical Policy Graph v17 -> Rule Set v3 pin was changed or is missing';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.governance_policy_registry_pins WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=18 AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=4) THEN
        RAISE EXCEPTION 'Policy Graph v18 -> Rule Set v4 pin is missing';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',4,'document_registered','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v18','rule_count',239,'rule_set_version',4)
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history WHERE policy_id='sisflow-governance-access' AND policy_version=4 AND event_type='document_registered');

WITH retired AS (
    UPDATE public.policy_registry_documents SET status='retired'
    WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>4
    RETURNING version
)
INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',version,'retired','system-bootstrap',jsonb_build_object('replaced_by_version',4,'source','Governance Policy Graph v18')
FROM retired
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history h WHERE h.policy_id='sisflow-governance-access' AND h.policy_version=retired.version AND h.event_type='retired');

UPDATE public.policy_registry_documents SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access' AND version=4 AND status='draft';

INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details)
SELECT 'sisflow-governance-access',4,'published','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v18','rule_count',239,'rule_set_version',4)
WHERE NOT EXISTS (SELECT 1 FROM public.policy_registry_publication_history WHERE policy_id='sisflow-governance-access' AND policy_version=4 AND event_type='published');

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND version=4 AND status='published') THEN
        RAISE EXCEPTION 'Governance Policy Registry document v4 was not published';
    END IF;
    IF (SELECT count(*) FROM public.policy_registry_documents WHERE policy_id='sisflow-governance-access' AND status='published')<>1 THEN
        RAISE EXCEPTION 'Governance Policy Registry must have exactly one published document';
    END IF;
END $$;

COMMIT;
