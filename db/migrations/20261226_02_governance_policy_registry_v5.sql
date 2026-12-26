-- SisFlow Governance Policy Registry v5.
-- Source: immutable Governance Policy Graph sisflow-ai-governance-policy@19.
-- v5 fixes v4's over-broad priority relation projection:
--   * an override can only relate rules for the same operation.name;
--   * same-effect rules are not linked by overrides;
--   * the direction/effect/priority precedence is preserved for conflicting rules.
-- Existing v1-v4 documents, Rule Sets, graph versions and process pins are retained.
BEGIN;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.governance_graph_definitions
        WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
          AND version=19 AND status='published'
          AND jsonb_array_length(definition->'definition'->'rules')=239
    ) THEN
        RAISE EXCEPTION 'published sisflow-ai-governance-policy@19 (239 rules) is required; run governance-bootstrap first';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND version=4 AND status='published'
    ) THEN
        RAISE EXCEPTION 'published Governance Policy Registry document v4 is required';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rule_sets
        WHERE rule_set_id='sisflow-governance-access.default' AND version=4
    ) THEN
        RAISE EXCEPTION 'Governance Registry Rule Set v4 is required';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.governance_policy_registry_pins
        WHERE policy_graph_id='sisflow-ai-governance-policy'
          AND policy_graph_version=18
          AND rule_set_id='sisflow-governance-access.default'
          AND rule_set_version=4
    ) THEN
        RAISE EXCEPTION 'historical Policy Graph v18 -> Rule Set v4 pin is required and must remain unchanged';
    END IF;
END $$;

-- Build a new immutable Policy Registry document from v4. Only version and
-- source provenance change; all 239 normalized rule definitions are retained.
INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by)
SELECT
    'sisflow-governance-access',
    5,
    'draft',
    jsonb_set(
      jsonb_set(
        d.document,
        '{version}',
        '5'::jsonb
      ),
      '{source_graph_version}',
      '19'::jsonb
    ) || jsonb_build_object(
      'source','Imported from published Governance Policy Graph sisflow-ai-governance-policy@19; normalized relation projection v5'
    ),
    'system-bootstrap'
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-governance-access' AND d.version=4
ON CONFLICT(policy_id,version) DO NOTHING;

DO $$
DECLARE n integer; source_n integer;
BEGIN
    SELECT jsonb_array_length(document->'rules') INTO n
    FROM public.policy_registry_documents
    WHERE policy_id='sisflow-governance-access' AND version=5;
    SELECT jsonb_array_length(definition->'definition'->'rules') INTO source_n
    FROM public.governance_graph_definitions
    WHERE graph_type='policy' AND graph_id='sisflow-ai-governance-policy'
      AND version=19 AND status='published';
    IF n IS DISTINCT FROM 239 OR source_n IS DISTINCT FROM 239 THEN
        RAISE EXCEPTION 'Governance Registry v5 rule count mismatch: source %, imported %, expected 239',source_n,n;
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-governance-access' AND version=5
          AND document->>'source_graph_version'='19'
    ) THEN
        RAISE EXCEPTION 'Governance Registry v5 source graph version is not 19';
    END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets(
    rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata
)
VALUES(
    'sisflow-governance-access.default',5,
    'sisflow-governance-access',5,'governance.action','governance',
    jsonb_build_object(
      'source_graph_id','sisflow-ai-governance-policy',
      'source_graph_version',19,
      'source_organization_graph_id','sisflow-organization',
      'source_organization_graph_version',7,
      'migration','20261226_02_governance_policy_registry_v5.sql',
      'relation_projection','same_operation_conflicting_effects_only',
      'rule_order_source','source_document_array_ordinality'
    )
)
ON CONFLICT(rule_set_id,version) DO NOTHING;

INSERT INTO public.policy_registry_rules(
    rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale,metadata
)
SELECT
    'sisflow-governance-access.default',5,
    r.value->>'id',
    COALESCE((r.value->>'priority')::integer,0),
    (r.ordinality-1)::integer,
    r.value->>'effect',
    COALESCE(r.value->'when','[]'::jsonb),
    COALESCE(r.value->>'rationale',''),
    COALESCE(r.value->'metadata','{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules')
  WITH ORDINALITY AS r(value,ordinality)
WHERE d.policy_id='sisflow-governance-access' AND d.version=5
ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO NOTHING;

-- Extract each rule's canonical operation. Only a higher-precedence rule
-- with the opposite effect can suppress a lower-precedence rule, and only
-- inside the same command domain. Same-effect grants/denials are independent.
WITH rules AS (
    SELECT r.rule_id,r.effect,r.priority,
           (
             SELECT c.value->>'value'
             FROM jsonb_array_elements(r.conditions) AS c(value)
             WHERE c.value->>'path'='operation.name'
               AND c.value->>'operator'='equals'
             LIMIT 1
           ) AS operation_name
    FROM public.policy_registry_rules r
    WHERE r.rule_set_id='sisflow-governance-access.default'
      AND r.rule_set_version=5
)
INSERT INTO public.policy_registry_rule_relations(
    rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type,metadata
)
SELECT
    'sisflow-governance-access.default',5,
    higher.rule_id,lower.rule_id,'overrides',
    jsonb_build_object(
      'semantics','same_operation_priority_conflict',
      'operation_name',higher.operation_name,
      'source_priority',higher.priority,
      'target_priority',lower.priority,
      'source_effect',higher.effect,
      'target_effect',lower.effect,
      'tie_break',CASE
        WHEN higher.priority=lower.priority
         AND higher.effect='not_allowed'
         AND lower.effect='allowed'
        THEN 'deny_over_allow'
        ELSE 'higher_priority_conflicting_effect'
      END
    )
FROM rules higher
JOIN rules lower
  ON lower.operation_name=higher.operation_name
 AND lower.operation_name IS NOT NULL
 AND lower.rule_id<>higher.rule_id
WHERE (
    higher.priority>lower.priority
    OR (
       higher.priority=lower.priority
       AND higher.effect='not_allowed'
       AND lower.effect='allowed'
    )
)
AND higher.effect<>lower.effect
ON CONFLICT(rule_set_id,rule_set_version,source_rule_id,target_rule_id,relation_type) DO NOTHING;

DO $$
DECLARE
    n integer;
    distinct_orders integer;
    min_order integer;
    max_order integer;
    expected_relations integer;
    actual_relations integer;
    cross_operation_relations integer;
    same_effect_relations integer;
    malformed_rules integer;
BEGIN
    SELECT count(*),count(DISTINCT rule_order),min(rule_order),max(rule_order)
      INTO n,distinct_orders,min_order,max_order
    FROM public.policy_registry_rules
    WHERE rule_set_id='sisflow-governance-access.default' AND rule_set_version=5;

    IF n<>239 OR distinct_orders<>239 OR min_order<>0 OR max_order<>238 THEN
        RAISE EXCEPTION 'Governance Registry v5 rule-order invariant failed: count %, distinct %, min %, max %',
          n,distinct_orders,min_order,max_order;
    END IF;

    WITH rules AS (
      SELECT r.rule_id,r.effect,r.priority,
             (SELECT c.value->>'value'
              FROM jsonb_array_elements(r.conditions) c(value)
              WHERE c.value->>'path'='operation.name'
                AND c.value->>'operator'='equals'
              LIMIT 1) AS operation_name
      FROM public.policy_registry_rules r
      WHERE r.rule_set_id='sisflow-governance-access.default'
        AND r.rule_set_version=5
    )
    SELECT count(*) INTO expected_relations
    FROM rules higher
    JOIN rules lower
      ON lower.operation_name=higher.operation_name
     AND lower.operation_name IS NOT NULL
     AND lower.rule_id<>higher.rule_id
    WHERE higher.effect<>lower.effect
      AND (
        higher.priority>lower.priority
        OR (higher.priority=lower.priority
            AND higher.effect='not_allowed'
            AND lower.effect='allowed')
      );

    SELECT count(*) INTO actual_relations
    FROM public.policy_registry_rule_relations
    WHERE rule_set_id='sisflow-governance-access.default'
      AND rule_set_version=5 AND relation_type='overrides';

    IF actual_relations<>expected_relations THEN
      RAISE EXCEPTION 'Governance Registry v5 override count mismatch: expected %, found %',
        expected_relations,actual_relations;
    END IF;

    WITH relation_ops AS (
      SELECT rel.source_rule_id,rel.target_rule_id,
             (SELECT c.value->>'value' FROM jsonb_array_elements(src.conditions) c(value)
              WHERE c.value->>'path'='operation.name' AND c.value->>'operator'='equals' LIMIT 1) AS source_operation,
             (SELECT c.value->>'value' FROM jsonb_array_elements(dst.conditions) c(value)
              WHERE c.value->>'path'='operation.name' AND c.value->>'operator'='equals' LIMIT 1) AS target_operation,
             src.effect AS source_effect,dst.effect AS target_effect
      FROM public.policy_registry_rule_relations rel
      JOIN public.policy_registry_rules src
        ON src.rule_set_id=rel.rule_set_id AND src.rule_set_version=rel.rule_set_version
       AND src.rule_id=rel.source_rule_id
      JOIN public.policy_registry_rules dst
        ON dst.rule_set_id=rel.rule_set_id AND dst.rule_set_version=rel.rule_set_version
       AND dst.rule_id=rel.target_rule_id
      WHERE rel.rule_set_id='sisflow-governance-access.default'
        AND rel.rule_set_version=5 AND rel.relation_type='overrides'
    )
    SELECT count(*) FILTER (WHERE source_operation IS DISTINCT FROM target_operation),
           count(*) FILTER (WHERE source_effect=target_effect)
      INTO cross_operation_relations,same_effect_relations
    FROM relation_ops;

    IF cross_operation_relations<>0 OR same_effect_relations<>0 THEN
      RAISE EXCEPTION 'Governance Registry v5 invalid overrides: cross-operation %, same-effect %',
        cross_operation_relations,same_effect_relations;
    END IF;

    SELECT count(*) INTO malformed_rules
    FROM public.policy_registry_rules r
    WHERE r.rule_set_id='sisflow-governance-access.default'
      AND r.rule_set_version=5
      AND (
        SELECT count(*)
        FROM jsonb_array_elements(r.conditions) c(value)
        WHERE c.value->>'path'='operation.name'
          AND c.value->>'operator'='equals'
          AND jsonb_typeof(c.value->'value')='string'
      )<>1;

    IF malformed_rules<>0 THEN
      RAISE EXCEPTION 'Governance Registry v5 contains % rules without exactly one canonical operation.name condition',
        malformed_rules;
    END IF;

    IF NOT EXISTS (
      SELECT 1 FROM public.policy_registry_rules
      WHERE rule_set_id='sisflow-governance-access.default'
        AND rule_set_version=5
        AND rule_id='participant-can-create-own-assignment-schedule'
        AND conditions @> '[{"path":"resource.target.is_subject","operator":"equals","value":true}]'::jsonb
    ) THEN
      RAISE EXCEPTION 'v5 lost participant-can-create-own-assignment-schedule same-subject condition';
    END IF;

    IF NOT EXISTS (
      SELECT 1 FROM public.policy_registry_rules
      WHERE rule_set_id='sisflow-governance-access.default'
        AND rule_set_version=5
        AND rule_id='local-user-superuser-can-workflow-start'
        AND effect='allowed' AND priority=1000
    ) THEN
      RAISE EXCEPTION 'v5 lost trusted local-user workflow.start rule';
    END IF;
END $$;

INSERT INTO public.governance_policy_registry_pins(
    policy_graph_id,policy_graph_version,rule_set_id,rule_set_version,created_by
)
VALUES(
    'sisflow-ai-governance-policy',19,
    'sisflow-governance-access.default',5,'system-bootstrap'
)
ON CONFLICT(policy_graph_id,policy_graph_version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
      SELECT 1 FROM public.governance_policy_registry_pins
      WHERE policy_graph_id='sisflow-ai-governance-policy'
        AND policy_graph_version=18
        AND rule_set_id='sisflow-governance-access.default'
        AND rule_set_version=4
    ) THEN
      RAISE EXCEPTION 'historical Policy Graph v18 -> Rule Set v4 pin was changed or is missing';
    END IF;
    IF NOT EXISTS (
      SELECT 1 FROM public.governance_policy_registry_pins
      WHERE policy_graph_id='sisflow-ai-governance-policy'
        AND policy_graph_version=19
        AND rule_set_id='sisflow-governance-access.default'
        AND rule_set_version=5
    ) THEN
      RAISE EXCEPTION 'Policy Graph v19 -> Rule Set v5 pin is missing';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history(
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',5,'document_registered','system-bootstrap',
       jsonb_build_object(
         'source','Governance Policy Graph v19',
         'rule_count',239,
         'rule_set_version',5,
         'relation_projection','same_operation_conflicting_effects_only'
       )
WHERE NOT EXISTS (
  SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access'
    AND policy_version=5 AND event_type='document_registered'
);

-- Retire only the previous document's publication status. Its JSON, normalized
-- rules, relation rows, audit history and process pins remain unchanged.
WITH retired AS (
    UPDATE public.policy_registry_documents
    SET status='retired'
    WHERE policy_id='sisflow-governance-access'
      AND status='published' AND version<>5
    RETURNING version
)
INSERT INTO public.policy_registry_publication_history(
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',retired.version,'retired','system-bootstrap',
       jsonb_build_object('replaced_by_version',5,'source','Governance Policy Graph v19')
FROM retired
WHERE NOT EXISTS (
  SELECT 1 FROM public.policy_registry_publication_history h
  WHERE h.policy_id='sisflow-governance-access'
    AND h.policy_version=retired.version AND h.event_type='retired'
);

UPDATE public.policy_registry_documents
SET status='published',published_by='system-bootstrap',published_at=now()
WHERE policy_id='sisflow-governance-access' AND version=5 AND status='draft';

INSERT INTO public.policy_registry_publication_history(
    policy_id,policy_version,event_type,actor,details
)
SELECT 'sisflow-governance-access',5,'published','system-bootstrap',
       jsonb_build_object(
         'source','Governance Policy Graph v19',
         'rule_count',239,
         'rule_set_version',5,
         'relation_projection','same_operation_conflicting_effects_only'
       )
WHERE NOT EXISTS (
  SELECT 1 FROM public.policy_registry_publication_history
  WHERE policy_id='sisflow-governance-access'
    AND policy_version=5 AND event_type='published'
);

DO $$
BEGIN
    IF NOT EXISTS (
      SELECT 1 FROM public.policy_registry_documents
      WHERE policy_id='sisflow-governance-access'
        AND version=5 AND status='published'
    ) THEN
      RAISE EXCEPTION 'Governance Policy Registry document v5 was not published';
    END IF;
    IF (
      SELECT count(*) FROM public.policy_registry_documents
      WHERE policy_id='sisflow-governance-access' AND status='published'
    )<>1 THEN
      RAISE EXCEPTION 'Governance Policy Registry must have exactly one published document';
    END IF;
END $$;

COMMIT;
