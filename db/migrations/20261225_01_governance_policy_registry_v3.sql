-- Governance Registry Rule Set v3: restore source rule order and provenance.
-- Source: published sisflow-ai-governance-policy@17 (same normative rules as v16).
-- Existing v1/v2 Rule Sets and process pins are retained unchanged.
BEGIN;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.governance_graph_definitions
        WHERE graph_type='policy'
          AND graph_id='sisflow-ai-governance-policy'
          AND version=17 AND status='published'
          AND jsonb_array_length(definition->'definition'->'rules')=179
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy@17 (179 rules) is required; run governance-bootstrap first';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND version=2 AND status='published'
    ) THEN
        RAISE EXCEPTION 'published Governance Policy Registry document v2 is required';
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

-- v17 is a versioned source snapshot. It intentionally does not alter policy
-- semantics: v16 already contains the process-access fact exactly once in
-- both process-read rules. Refresh the embedded source_rule provenance from
-- the exact v17 graph while preserving the normalized v2 conditions.
INSERT INTO public.policy_registry_documents (
    policy_id,version,status,document,created_by
)
SELECT
    d.policy_id,3,'draft',
    jsonb_set(
      jsonb_set(
        d.document,
        '{version}','3'::jsonb
      ),
      '{source_graph_version}','17'::jsonb
    ) || jsonb_build_object(
      'source','Imported from published Governance Policy Graph sisflow-ai-governance-policy@17',
      'rules',(
        SELECT jsonb_agg(
          jsonb_set(rule_item.value,'{metadata,source_rule}',source_rule.value,true)
          ORDER BY rule_item.ordinality
        )
        FROM jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS rule_item(value,ordinality)
        JOIN LATERAL jsonb_array_elements(g.definition->'definition'->'rules') AS source_rule(value)
          ON source_rule.value->>'id'=rule_item.value->>'id'
      )
    ),
    'system-bootstrap'
FROM public.policy_registry_documents d
JOIN public.governance_graph_definitions g
  ON g.graph_type='policy'
 AND g.graph_id='sisflow-ai-governance-policy'
 AND g.version=17 AND g.status='published'
WHERE d.policy_id='sisflow-governance-access' AND d.version=2 AND d.status='published'
ON CONFLICT (policy_id,version) DO NOTHING;

DO $$
DECLARE n integer;
BEGIN
    SELECT jsonb_array_length(document->'rules') INTO n
    FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=3;
    IF n IS DISTINCT FROM 179 THEN
        RAISE EXCEPTION 'Governance Registry document v3 expected 179 rules, found %',n;
    END IF;
    IF EXISTS (
        SELECT 1
        FROM public.policy_registry_documents d
        CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') r(value)
        WHERE d.policy_id='sisflow-governance-access' AND d.version=3
          AND (r.value->'metadata'->'source_rule') IS NULL
    ) THEN
        RAISE EXCEPTION 'Governance Registry v3 has missing source_rule provenance';
    END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata
) VALUES (
    'sisflow-governance-access.default',3,'sisflow-governance-access',3,
    'governance.action','governance',
    jsonb_build_object(
      'source_graph_id','sisflow-ai-governance-policy',
      'source_graph_version',17,
      'source_organization_graph_id','sisflow-organization',
      'source_organization_graph_version',7,
      'migration','20261225_01_governance_policy_registry_v3.sql',
      'rule_order_source','source_document_array_ordinality'
    )
) ON CONFLICT (rule_set_id,version) DO NOTHING;

-- Unlike v2, v3 explicitly persists rule_order from the document's ordinality.
INSERT INTO public.policy_registry_rules (
    rule_set_id,rule_set_version,rule_id,priority,rule_order,
    effect,conditions,rationale,metadata
)
SELECT
    'sisflow-governance-access.default',3,
    r.value->>'id',
    COALESCE((r.value->>'priority')::integer,0),
    (r.ordinality-1)::integer,
    r.value->>'effect',
    COALESCE(r.value->'when','[]'::jsonb),
    COALESCE(r.value->>'rationale',''),
    COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=3
ON CONFLICT (rule_set_id,rule_set_version,rule_id) DO NOTHING;

INSERT INTO public.policy_registry_rule_relations (
    rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata
)
SELECT
    rule_set_id,3,source_rule_id,target_rule_id,relation_type,metadata
FROM public.policy_registry_rule_relations
WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=2
ON CONFLICT DO NOTHING;

DO $$
DECLARE n integer; distinct_orders integer; min_order integer; max_order integer;
        process_fact_rules integer; provenance_errors integer; relation_count integer;
BEGIN
    SELECT count(*),count(DISTINCT rule_order),min(rule_order),max(rule_order)
      INTO n,distinct_orders,min_order,max_order
    FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=3;
    IF n<>179 OR distinct_orders<>179 OR min_order<>0 OR max_order<>178 THEN
        RAISE EXCEPTION 'Rule Set v3 order invariant failed: count %, distinct %, min %, max %',n,distinct_orders,min_order,max_order;
    END IF;

    SELECT count(*) INTO process_fact_rules
    FROM public.policy_registry_rules r
    WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=3
      AND r.rule_id IN ('agent-can-read-assigned-process','agent-can-read-events-of-assigned-process')
      AND (SELECT count(*) FROM jsonb_array_elements(r.conditions) c(value)
           WHERE c.value->>'path'='resource.process.access') = 1
      AND r.conditions @> '[{"path":"resource.process.access","operator":"equals","value":true}]'::jsonb;
    IF process_fact_rules<>2 THEN
        RAISE EXCEPTION 'Expected exactly one resource.process.access condition on each process-read rule; found %',process_fact_rules;
    END IF;

    SELECT count(*) INTO provenance_errors
    FROM public.policy_registry_rules r
    LEFT JOIN LATERAL jsonb_array_elements((
        SELECT g.definition->'definition'->'rules'
        FROM public.governance_graph_definitions g
        WHERE g.graph_type='policy' AND g.graph_id='sisflow-ai-governance-policy'
          AND g.version=17 AND g.status='published'
    )) source_rule(value) ON source_rule.value->>'id'=r.rule_id
    WHERE r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=3
      AND (source_rule.value IS NULL OR r.metadata->'source_rule' IS DISTINCT FROM source_rule.value);
    IF provenance_errors<>0 THEN
        RAISE EXCEPTION 'Governance Registry v3 has % source_rule provenance mismatches',provenance_errors;
    END IF;

    SELECT count(*) INTO relation_count
    FROM public.policy_registry_rule_relations
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=3;
    IF relation_count<>9175 THEN
        RAISE EXCEPTION 'Expected 9175 Governance override relations in v3, found %',relation_count;
    END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins (
    policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by
) VALUES (
    'sisflow-ai-governance-policy',17,'sisflow-governance-access.default',3,'system-bootstrap'
) ON CONFLICT (policy_graph_id,policy_graph_version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.governance_policy_registry_pins
        WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version=17
          AND rule_set_id='sisflow-governance-access.default' AND rule_set_version=3
    ) THEN
        RAISE EXCEPTION 'Governance Policy Graph v17 is not pinned to Registry Rule Set v3';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history (
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',3,'document_registered','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v17','rule_count',179,'rule_set_version',3)
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history
    WHERE policy_id='sisflow-governance-access' AND policy_version=3
      AND event_type='document_registered'
);

-- Keep the one-published-document invariant. Older immutable documents and
-- Rule Sets remain available for historical process pins.
WITH retired AS (
    UPDATE public.policy_registry_documents
       SET status='retired'
     WHERE policy_id='sisflow-governance-access' AND status='published' AND version<>3
     RETURNING version
)
INSERT INTO public.policy_registry_publication_history (
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',version,'retired','system-bootstrap',
       jsonb_build_object('replaced_by_version',3,'source','Governance Policy Graph v17')
FROM retired
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history h
    WHERE h.policy_id='sisflow-governance-access' AND h.policy_version=retired.version
      AND h.event_type='retired'
);

UPDATE public.policy_registry_documents
   SET status='published',published_by='system-bootstrap',published_at=now()
 WHERE policy_id='sisflow-governance-access' AND version=3 AND status='draft';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND version=3 AND status='published'
    ) THEN
        RAISE EXCEPTION 'Governance Registry document v3 was not published';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history (
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',3,'published','system-bootstrap',
       jsonb_build_object('source','Governance Policy Graph v17','rule_count',179,'rule_set_version',3)
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history
    WHERE policy_id='sisflow-governance-access' AND policy_version=3
      AND event_type='published'
);

COMMIT;
