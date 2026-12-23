-- SisFlow Governance Policy Registry: preserve legacy priority semantics.
-- Source: sisflow-ai-governance-policy@15
-- Target: sisflow-governance-access.default@1
--
-- The generic Authorization Engine uses deny-overrides as its base rule.
-- These explicit "overrides" relations preserve Governance's legacy ordering:
--   1) a matching higher-priority rule suppresses a matching lower-priority rule;
--   2) at equal priority, not_allowed suppresses allowed;
--   3) equal-priority rules with the same effect retain source order.
--
-- This migration only adds normalized rule relations. It does not change the
-- legacy Governance enforcement path; rollout remains shadow-only.

BEGIN;

DO $$
DECLARE
    v_rule_count integer;
    v_existing_relations integer;
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM public.policy_registry_documents d
        JOIN public.policy_registry_rule_sets rs
          ON rs.policy_id = d.policy_id
         AND rs.policy_version = d.version
        WHERE d.policy_id = 'sisflow-governance-access'
          AND d.version = 1
          AND d.status = 'published'
          AND rs.rule_set_id = 'sisflow-governance-access.default'
          AND rs.version = 1
          AND rs.decision_type_id = 'governance.action'
          AND rs.scope = 'governance'
    ) THEN
        RAISE EXCEPTION
          'Expected published sisflow-governance-access.default@1 / governance.action / governance';
    END IF;

    SELECT COUNT(*)
      INTO v_rule_count
      FROM public.policy_registry_rules
     WHERE rule_set_id = 'sisflow-governance-access.default'
       AND rule_set_version = 1;

    IF v_rule_count <> 179 THEN
        RAISE EXCEPTION
          'Expected 179 normalized Governance rules, found %', v_rule_count;
    END IF;

    SELECT COUNT(*)
      INTO v_existing_relations
      FROM public.policy_registry_rule_relations
     WHERE rule_set_id = 'sisflow-governance-access.default'
       AND rule_set_version = 1;

    IF v_existing_relations > 0 AND EXISTS (
        SELECT 1
          FROM public.policy_registry_rule_relations
         WHERE rule_set_id = 'sisflow-governance-access.default'
           AND rule_set_version = 1
           AND relation_type <> 'overrides'
    ) THEN
        RAISE EXCEPTION
          'Unexpected non-overrides relations already exist for Governance RuleSet';
    END IF;
END $$;

INSERT INTO public.policy_registry_rule_relations (
    rule_set_id,
    rule_set_version,
    source_rule_id,
    target_rule_id,
    relation_type,
    metadata
)
SELECT
    higher.rule_set_id,
    higher.rule_set_version,
    higher.rule_id,
    lower.rule_id,
    'overrides',
    jsonb_build_object(
        'semantics', 'legacy_governance_priority',
        'source_priority', higher.priority,
        'target_priority', lower.priority,
        'source_effect', higher.effect,
        'target_effect', lower.effect,
        'tie_break', CASE
            WHEN higher.priority = lower.priority
             AND higher.effect = 'not_allowed'
             AND lower.effect = 'allowed'
            THEN 'deny_over_allow'
            ELSE 'higher_priority'
        END
    )
FROM public.policy_registry_rules higher
JOIN public.policy_registry_rules lower
  ON lower.rule_set_id = higher.rule_set_id
 AND lower.rule_set_version = higher.rule_set_version
WHERE higher.rule_set_id = 'sisflow-governance-access.default'
  AND higher.rule_set_version = 1
  AND higher.rule_id <> lower.rule_id
  AND (
        higher.priority > lower.priority
        OR (
            higher.priority = lower.priority
            AND higher.effect = 'not_allowed'
            AND lower.effect = 'allowed'
        )
  )
ON CONFLICT (
    rule_set_id,
    rule_set_version,
    source_rule_id,
    target_rule_id,
    relation_type
) DO NOTHING;

DO $$
DECLARE
    v_expected integer;
    v_actual integer;
BEGIN
    SELECT COUNT(*)
      INTO v_expected
      FROM public.policy_registry_rules higher
      JOIN public.policy_registry_rules lower
        ON lower.rule_set_id = higher.rule_set_id
       AND lower.rule_set_version = higher.rule_set_version
     WHERE higher.rule_set_id = 'sisflow-governance-access.default'
       AND higher.rule_set_version = 1
       AND higher.rule_id <> lower.rule_id
       AND (
            higher.priority > lower.priority
            OR (
                higher.priority = lower.priority
                AND higher.effect = 'not_allowed'
                AND lower.effect = 'allowed'
            )
       );

    SELECT COUNT(*)
      INTO v_actual
      FROM public.policy_registry_rule_relations
     WHERE rule_set_id = 'sisflow-governance-access.default'
       AND rule_set_version = 1
       AND relation_type = 'overrides';

    IF v_actual <> v_expected THEN
        RAISE EXCEPTION
          'Governance priority relation count mismatch: expected %, found %',
          v_expected, v_actual;
    END IF;
END $$;

COMMIT;
