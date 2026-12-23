BEGIN;

-- Governance v15 is imported into the universal Policy Registry.
-- The Governance graph is retained only as migration provenance and as the
-- immutable process-version selector; it is no longer evaluated at runtime.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM public.governance_graph_definitions
        WHERE graph_type = 'policy'
          AND graph_id = 'sisflow-ai-governance-policy'
          AND version = 15
          AND status = 'published'
    ) THEN
        RAISE EXCEPTION 'published Governance Policy Graph sisflow-ai-governance-policy@15 is required';
    END IF;
    IF EXISTS (
        SELECT 1
        FROM public.governance_graph_definitions
        WHERE graph_type = 'policy'
          AND graph_id = 'sisflow-ai-governance-policy'
          AND version = 15
          AND jsonb_array_length(definition->'definition'->'rules') <> 179
    ) THEN
        RAISE EXCEPTION 'Governance Policy Graph v15 rule count differs from the reviewed baseline (179)';
    END IF;
END;
$$;

INSERT INTO public.policy_registry_decision_types (
    decision_type_id, description, outcomes
)
VALUES (
    'governance.action',
    'Решение о выполнении операции Governance над объектом в заданном организационном контексте.',
    '["allowed","not_allowed","indeterminate"]'::jsonb
)
ON CONFLICT (decision_type_id) DO NOTHING;

-- Convert the immutable v15 graph to the generic condition namespace.
-- Roles and recipient constraints become trusted subject/resource attributes.
-- Resource patterns are resolved by the server-side Governance resource resolver.
WITH source AS (
    SELECT definition->'definition' AS graph
    FROM public.governance_graph_definitions
    WHERE graph_type = 'policy'
      AND graph_id = 'sisflow-ai-governance-policy'
      AND version = 15
      AND status = 'published'
),
normalized_rules AS (
    SELECT
        r.value AS source_rule,
        r.ordinality,
        jsonb_build_array(
            jsonb_build_object(
                'path', CASE
                    WHEN r.value->>'subject_role' = '*' THEN 'subject.role.any'
                    ELSE 'subject.role.' || (r.value->>'subject_role')
                END,
                'operator', 'equals',
                'value', true
            ),
            jsonb_build_object(
                'path', 'operation.name',
                'operator', 'equals',
                'value', r.value->>'command'
            ),
            jsonb_build_object(
                'path', 'resource.matches.' || (r.value->>'resource'),
                'operator', 'equals',
                'value', true
            )
        )
        || CASE
            WHEN NULLIF(r.value->>'target_kind', '') IS NULL THEN '[]'::jsonb
            ELSE jsonb_build_array(jsonb_build_object(
                'path', 'resource.target.kind',
                'operator', 'equals',
                'value', r.value->>'target_kind'
            ))
        END
        || CASE
            WHEN NULLIF(r.value->>'target_role', '') IS NULL THEN '[]'::jsonb
            ELSE jsonb_build_array(jsonb_build_object(
                'path', 'resource.target.role.' || (r.value->>'target_role'),
                'operator', 'equals',
                'value', true
            ))
        END
        || COALESCE((
            SELECT jsonb_agg(
                jsonb_build_object(
                    'path', CASE c.value->>'path'
                        WHEN 'created_by' THEN 'resource.created_by'
                        WHEN 'actor.kind' THEN 'subject.kind'
                        ELSE c.value->>'path'
                    END,
                    'operator', c.value->>'operator',
                    'value', c.value->'value'
                )
                ORDER BY c.ordinality
            )
            FROM jsonb_array_elements(
                COALESCE(r.value->'conditions', '[]'::jsonb)
            ) WITH ORDINALITY AS c(value, ordinality)
        ), '[]'::jsonb) AS conditions
    FROM source
    CROSS JOIN LATERAL
        jsonb_array_elements(source.graph->'rules')
        WITH ORDINALITY AS r(value, ordinality)
),
policy_document AS (
    SELECT jsonb_build_object(
        'policy_id', 'sisflow-governance-access',
        'version', 1,
        'scope', 'governance',
        'source', 'Imported from published Governance Policy Graph sisflow-ai-governance-policy@15',
        'source_graph_id', 'sisflow-ai-governance-policy',
        'source_graph_version', 15,
        'source_organization_graph_id', 'sisflow-organization',
        'source_organization_graph_version', 7,
        'rules', jsonb_agg(
            jsonb_build_object(
                'id', source_rule->>'id',
                'effect', CASE source_rule->>'effect'
                    WHEN 'allow' THEN 'allowed'
                    WHEN 'deny' THEN 'not_allowed'
                    ELSE NULL
                END,
                'priority', COALESCE((source_rule->>'priority')::integer, 0),
                'when', conditions,
                'rationale', 'Governance Policy Graph v15 rule: ' || (source_rule->>'id'),
                'metadata', jsonb_build_object('source_rule', source_rule)
            )
            ORDER BY ordinality
        )
    ) AS document
    FROM normalized_rules
)
INSERT INTO public.policy_registry_documents (
    policy_id, version, status, document, created_by, published_by, published_at
)
SELECT
    'sisflow-governance-access', 1, 'published', document,
    'system-bootstrap', 'system-bootstrap', now()
FROM policy_document
ON CONFLICT (policy_id, version) DO NOTHING;

DO $$
DECLARE
    actual_count integer;
    source_count integer;
    stored_document jsonb;
BEGIN
    SELECT jsonb_array_length(document->'rules')
      INTO actual_count
      FROM public.policy_registry_documents
     WHERE policy_id = 'sisflow-governance-access'
       AND version = 1
       AND status = 'published';

    SELECT jsonb_array_length(definition->'definition'->'rules')
      INTO source_count
      FROM public.governance_graph_definitions
     WHERE graph_type = 'policy'
       AND graph_id = 'sisflow-ai-governance-policy'
       AND version = 15
       AND status = 'published';

    IF actual_count IS DISTINCT FROM 179 OR source_count IS DISTINCT FROM 179 THEN
        RAISE EXCEPTION 'Governance Registry import incomplete: source %, imported %', source_count, actual_count;
    END IF;

    SELECT document INTO stored_document
      FROM public.policy_registry_documents
     WHERE policy_id = 'sisflow-governance-access' AND version = 1;

    IF stored_document->>'source_graph_id' <> 'sisflow-ai-governance-policy'
       OR (stored_document->>'source_graph_version')::integer <> 15 THEN
        RAISE EXCEPTION 'Governance Registry policy v1 does not match the reviewed v15 source';
    END IF;
END;
$$;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id, version, policy_id, policy_version, decision_type_id, scope, metadata
)
VALUES (
    'sisflow-governance-access.default', 1, 'sisflow-governance-access', 1,
    'governance.action', 'governance',
    jsonb_build_object(
        'source_graph_id', 'sisflow-ai-governance-policy',
        'source_graph_version', 15,
        'source_organization_graph_id', 'sisflow-organization',
        'source_organization_graph_version', 7,
        'migration', '20261223_03_governance_policy_authorization.sql'
    )
)
ON CONFLICT (rule_set_id, version) DO NOTHING;

INSERT INTO public.policy_registry_rules (
    rule_set_id, rule_set_version, rule_id, priority, rule_order,
    effect, conditions, rationale, metadata
)
SELECT
    'sisflow-governance-access.default',
    1,
    r.value->>'id',
    COALESCE((r.value->>'priority')::integer, 0),
    (r.ordinality - 1)::integer,
    r.value->>'effect',
    r.value->'when',
    r.value->>'rationale',
    COALESCE(r.value->'metadata', '{}'::jsonb)
FROM public.policy_registry_documents d
CROSS JOIN LATERAL
    jsonb_array_elements(d.document->'rules')
    WITH ORDINALITY AS r(value, ordinality)
WHERE d.policy_id = 'sisflow-governance-access'
  AND d.version = 1
ON CONFLICT (rule_set_id, rule_set_version, rule_id) DO NOTHING;

DO $$
DECLARE
    normalized_count integer;
BEGIN
    SELECT COUNT(*) INTO normalized_count
    FROM public.policy_registry_rules
    WHERE rule_set_id = 'sisflow-governance-access.default'
      AND rule_set_version = 1;

    IF normalized_count <> 179 THEN
        RAISE EXCEPTION 'Expected 179 normalized Governance rules, found %', normalized_count;
    END IF;
END;
$$;

-- An immutable mapping binds each existing process Policy Graph version to
-- the exact Registry Rule Set version used for authorization. Runtime resolvers
-- must fail closed when no mapping exists; they must not silently select latest.
CREATE TABLE IF NOT EXISTS public.governance_policy_registry_pins (
    graph_type text NOT NULL DEFAULT 'policy' CHECK (graph_type = 'policy'),
    policy_graph_id text NOT NULL,
    policy_graph_version integer NOT NULL CHECK (policy_graph_version > 0),
    rule_set_id text NOT NULL,
    rule_set_version integer NOT NULL CHECK (rule_set_version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL,
    PRIMARY KEY (policy_graph_id, policy_graph_version),
    FOREIGN KEY (graph_type, policy_graph_id, policy_graph_version)
        REFERENCES public.governance_graph_definitions(graph_type, graph_id, version),
    FOREIGN KEY (rule_set_id, rule_set_version)
        REFERENCES public.policy_registry_rule_sets(rule_set_id, version),
    CHECK (length(btrim(policy_graph_id)) > 0),
    CHECK (length(btrim(created_by)) > 0)
);

CREATE OR REPLACE FUNCTION public.reject_governance_policy_registry_pin_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'Governance Policy Registry pins are immutable; create a new graph-version mapping';
END;
$$;

DROP TRIGGER IF EXISTS trg_governance_policy_registry_pins_immutable
    ON public.governance_policy_registry_pins;
CREATE TRIGGER trg_governance_policy_registry_pins_immutable
    BEFORE UPDATE OR DELETE ON public.governance_policy_registry_pins
    FOR EACH ROW
    EXECUTE FUNCTION public.reject_governance_policy_registry_pin_mutation();

INSERT INTO public.governance_policy_registry_pins (
    policy_graph_id, policy_graph_version, rule_set_id, rule_set_version, created_by
)
VALUES (
    'sisflow-ai-governance-policy', 15,
    'sisflow-governance-access.default', 1,
    'system-bootstrap'
)
ON CONFLICT (policy_graph_id, policy_graph_version) DO NOTHING;

-- Append-only history uses the same publication ledger as every other policy.
INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'document_registered', d.created_by,
       jsonb_build_object('source', 'Governance Policy Graph v15', 'rule_count', 179)
FROM public.policy_registry_documents d
WHERE d.policy_id = 'sisflow-governance-access'
  AND d.version = 1
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id = d.policy_id
        AND h.policy_version = d.version
        AND h.event_type = 'document_registered'
  );

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'published', COALESCE(d.published_by, d.created_by),
       jsonb_build_object('source', 'Governance Policy Graph v15', 'rule_count', 179)
FROM public.policy_registry_documents d
WHERE d.policy_id = 'sisflow-governance-access'
  AND d.version = 1
  AND d.status = 'published'
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id = d.policy_id
        AND h.policy_version = d.version
        AND h.event_type = 'published'
  );

COMMIT;
