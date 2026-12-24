-- Governance Policy v16: process-level access becomes a trusted Policy Engine fact.
-- Requires published Governance Policy Graph v16 (see policy-v16.example.json).
BEGIN;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.governance_graph_definitions
        WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
          AND version=16 AND status='published'
          AND jsonb_array_length(definition->'definition'->'rules')=179
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy@16 (179 rules) is required';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rule_sets
        WHERE rule_set_id='sisflow-governance-access.default' AND version=1
          AND policy_id='sisflow-governance-access' AND policy_version=1
    ) THEN
        RAISE EXCEPTION 'Governance Registry baseline Rule Set v1 is required';
    END IF;
END $$;

INSERT INTO public.policy_registry_fact_definitions (
    fact_key,value_type,description,owner,source_document_id,source_document_version,
    normative_status,status,metadata
) VALUES (
    'resource.process.access','boolean',
    'Whether the trusted Governance assignment/process-origin resolver confirms that this actor may read this exact process.',
    'governance-process-access-fact-provider','sisflow-ai-governance-policy','16',
    'approved','active',
    jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',16,
                         'fail_closed',true,'server_resolved_only',true)
) ON CONFLICT (fact_key) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_fact_definitions
                   WHERE fact_key='resource.process.access' AND value_type='boolean'
                     AND owner='governance-process-access-fact-provider'
                     AND normative_status='approved' AND status='active') THEN
        RAISE EXCEPTION 'resource.process.access Fact Registry definition conflicts with the Governance provider contract';
    END IF;
END $$;

-- Preserve the exact v1 document and all 179 source rules, changing only the
-- two process-read rules by adding the trusted resource.process.access fact.
-- Register v2 as a draft first. The Registry permits only one published
-- document per policy_id; publication happens atomically after all projections
-- and validation below have succeeded.
INSERT INTO public.policy_registry_documents (
    policy_id,version,status,document,created_by
)
SELECT d.policy_id,2,'draft',
       jsonb_set(
         jsonb_set(d.document,'{version}','2'::jsonb),
         '{source_graph_version}','16'::jsonb
       ) || jsonb_build_object('rules',(
          SELECT jsonb_agg(
             CASE WHEN r->>'id' IN ('agent-can-read-assigned-process','agent-can-read-events-of-assigned-process')
                  THEN jsonb_set(r,'{when}',COALESCE(r->'when','[]'::jsonb) ||
                       jsonb_build_array(jsonb_build_object('path','resource.process.access','operator','equals','value',true)))
                  ELSE r END ORDER BY ord
          ) FROM jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS x(r,ord)
       )),
       'system-bootstrap'
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-governance-access' AND d.version=1 AND d.status='published'
ON CONFLICT (policy_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata
) VALUES (
    'sisflow-governance-access.default',2,'sisflow-governance-access',2,
    'governance.action','governance',
    jsonb_build_object('source_graph_id','sisflow-ai-governance-policy','source_graph_version',16,
                       'source_organization_graph_id','sisflow-organization','source_organization_graph_version',7,
                       'migration','20261224_01_governance_process_access_fact.sql')
) ON CONFLICT (rule_set_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rules (
    rule_set_id,rule_set_version,rule_id,priority,effect,conditions,rationale,metadata
)
SELECT 'sisflow-governance-access.default',2,r.rule_id,r.priority,r.effect,
       CASE WHEN r.rule_id IN ('agent-can-read-assigned-process','agent-can-read-events-of-assigned-process')
            THEN r.conditions || jsonb_build_array(jsonb_build_object(
                 'path','resource.process.access','operator','equals','value',true))
            ELSE r.conditions END,
       r.rationale,r.metadata
FROM public.policy_registry_rules r
WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=1
ON CONFLICT (rule_set_id,rule_set_version,rule_id) DO NOTHING;

INSERT INTO public.policy_registry_rule_relations (
    rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata
)
SELECT rule_set_id,2,source_rule_id,target_rule_id,relation_type,metadata
FROM public.policy_registry_rule_relations
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=1
ON CONFLICT DO NOTHING;

DO $$
DECLARE n integer;
BEGIN
    SELECT count(*) INTO n FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=2;
    IF n<>179 THEN RAISE EXCEPTION 'Expected 179 Governance v16 rules, found %',n; END IF;
    IF NOT EXISTS (
       SELECT 1 FROM public.policy_registry_rules
       WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=2
         AND rule_id='agent-can-read-assigned-process'
         AND conditions @> '[{"path":"resource.process.access","operator":"equals","value":true}]'::jsonb
    ) THEN RAISE EXCEPTION 'Process access fact was not added to agent-can-read-assigned-process'; END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins (
    policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by
) VALUES (
    'sisflow-ai-governance-policy',16,'sisflow-governance-access.default',2,'system-bootstrap'
) ON CONFLICT (policy_graph_id,policy_graph_version) DO NOTHING;

-- Record registration without duplicating audit events on a safe rerun.
INSERT INTO public.policy_registry_publication_history (
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',2,'document_registered','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v16','rule_count',179)
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history
    WHERE policy_id='sisflow-governance-access' AND policy_version=2
      AND event_type='document_registered'
);

-- Retire the previously published version before publishing v2. Both changes
-- are in this transaction, so readers never observe a partially switched state.
WITH retired AS (
    UPDATE public.policy_registry_documents
       SET status='retired'
     WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>2
     RETURNING version
)
INSERT INTO public.policy_registry_publication_history (
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',version,'retired','system-bootstrap',
       jsonb_build_object('replaced_by_version',2,'source','Governance Policy Graph v16')
FROM retired
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history h
    WHERE h.policy_id='sisflow-governance-access' AND h.policy_version=retired.version
      AND h.event_type='retired'
);

UPDATE public.policy_registry_documents
   SET status='published',published_by='system-bootstrap',published_at=now()
 WHERE policy_id='sisflow-governance-access' AND version=2 AND status='draft';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND version=2 AND status='published'
    ) THEN
        RAISE EXCEPTION 'Governance Access Policy v2 was not published';
    END IF;
    IF EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>2
    ) THEN
        RAISE EXCEPTION 'A previous Governance Access Policy version is still published';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history (
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',2,'published','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v16','rule_count',179)
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history
    WHERE policy_id='sisflow-governance-access' AND policy_version=2
      AND event_type='published'
);

COMMIT;
