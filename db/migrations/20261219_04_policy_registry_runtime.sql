BEGIN;

-- Preserve the source document order for rules with equal priority.
-- The evaluator uses priority DESC, then rule_order ASC, matching the
-- original stable priority sort over the JSON rule array.
ALTER TABLE public.policy_registry_rules
    ADD COLUMN IF NOT EXISTS rule_order integer NOT NULL DEFAULT 0;

WITH source_order AS (
    SELECT
        rs.rule_set_id,
        rs.version AS rule_set_version,
        item.value->>'id' AS rule_id,
        (item.ordinality - 1)::integer AS rule_order
    FROM public.policy_registry_documents d
    JOIN public.policy_registry_rule_sets rs
      ON rs.policy_id = d.policy_id
     AND rs.policy_version = d.version
    CROSS JOIN LATERAL
        jsonb_array_elements(
            CASE WHEN jsonb_typeof(d.document->'rules') = 'array'
                 THEN d.document->'rules' ELSE '[]'::jsonb END
        ) WITH ORDINALITY AS item(value, ordinality)
    WHERE jsonb_typeof(d.document->'rules') = 'array'
)
UPDATE public.policy_registry_rules r
SET rule_order = source_order.rule_order
FROM source_order
WHERE r.rule_set_id = source_order.rule_set_id
  AND r.rule_set_version = source_order.rule_set_version
  AND r.rule_id = source_order.rule_id;

CREATE INDEX IF NOT EXISTS idx_policy_registry_rules_execution_order
    ON public.policy_registry_rules(
        rule_set_id,
        rule_set_version,
        priority DESC,
        rule_order ASC,
        rule_id ASC
    );

-- Persist the exact normalized Rule Set and decision contract used by each
-- decision. Existing decisions are backfilled where the default Rule Set
-- projection is available; unmatched legacy rows remain nullable.
ALTER TABLE public.policy_decisions
    ADD COLUMN IF NOT EXISTS rule_set_id text,
    ADD COLUMN IF NOT EXISTS rule_set_version integer,
    ADD COLUMN IF NOT EXISTS decision_type_id text;

UPDATE public.policy_decisions pd
SET
    rule_set_id = rs.rule_set_id,
    rule_set_version = rs.version,
    decision_type_id = rs.decision_type_id
FROM public.policy_registry_rule_sets rs
WHERE rs.policy_id = pd.policy_id
  AND rs.policy_version = pd.policy_version
  AND rs.rule_set_id = pd.policy_id || '.default'
  AND pd.rule_set_id IS NULL
  AND pd.rule_set_version IS NULL
  AND pd.decision_type_id IS NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'chk_policy_decisions_rule_set_complete'
    ) THEN
        ALTER TABLE public.policy_decisions
            ADD CONSTRAINT chk_policy_decisions_rule_set_complete
            CHECK (
                (rule_set_id IS NULL AND rule_set_version IS NULL AND decision_type_id IS NULL)
                OR
                (rule_set_id IS NOT NULL AND rule_set_version IS NOT NULL AND decision_type_id IS NOT NULL)
            );
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'fk_policy_decisions_rule_set'
    ) THEN
        ALTER TABLE public.policy_decisions
            ADD CONSTRAINT fk_policy_decisions_rule_set
            FOREIGN KEY (rule_set_id, rule_set_version)
            REFERENCES public.policy_registry_rule_sets(rule_set_id, version);
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'fk_policy_decisions_decision_type'
    ) THEN
        ALTER TABLE public.policy_decisions
            ADD CONSTRAINT fk_policy_decisions_decision_type
            FOREIGN KEY (decision_type_id)
            REFERENCES public.policy_registry_decision_types(decision_type_id);
    END IF;
END;
$$;

CREATE INDEX IF NOT EXISTS idx_policy_decisions_rule_set
    ON public.policy_decisions(rule_set_id, rule_set_version, created_at DESC)
    WHERE rule_set_id IS NOT NULL;

COMMIT;
