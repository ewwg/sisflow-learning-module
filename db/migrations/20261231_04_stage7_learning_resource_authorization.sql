-- Stage 7.3: extend the existing access-constraint resource contract.
-- This is a schema-only change. Existing constraints, rules, decisions,
-- provenance and audit records are not updated or rewritten.

DO $$
DECLARE
    constraint_name text;
BEGIN
    IF to_regclass('public.access_control_constraint_rules') IS NULL THEN
        RAISE EXCEPTION 'access_control_constraint_rules table is missing';
    END IF;

    -- The original inline CHECK received a PostgreSQL-generated name. Remove
    -- only CHECK constraints whose definition governs resource_type, then
    -- install the canonical expanded constraint below. This makes reruns safe.
    FOR constraint_name IN
        SELECT c.conname
        FROM pg_constraint c
        WHERE c.conrelid = 'public.access_control_constraint_rules'::regclass
          AND c.contype = 'c'
          AND pg_get_constraintdef(c.oid) ILIKE '%resource_type%'
    LOOP
        EXECUTE format(
            'ALTER TABLE public.access_control_constraint_rules DROP CONSTRAINT %I',
            constraint_name
        );
    END LOOP;

    ALTER TABLE public.access_control_constraint_rules
        ADD CONSTRAINT access_control_constraint_rules_resource_type_check
        CHECK (resource_type IN ('ai_role', 'conversation', 'course', 'module', 'exercise', 'material'));
END $$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint c
        WHERE c.conrelid = 'public.access_control_constraint_rules'::regclass
          AND c.conname = 'access_control_constraint_rules_resource_type_check'
          AND pg_get_constraintdef(c.oid) LIKE '%course%'
          AND pg_get_constraintdef(c.oid) LIKE '%module%'
          AND pg_get_constraintdef(c.oid) LIKE '%exercise%'
          AND pg_get_constraintdef(c.oid) LIKE '%material%'
    ) THEN
        RAISE EXCEPTION 'Stage 7.3 resource_type CHECK does not include all learning resource types';
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM public.policy_registry_documents d
        JOIN public.policy_registry_rule_sets rs
          ON rs.policy_id = d.policy_id AND rs.policy_version = d.version
        WHERE d.policy_id = 'sisflow-user-operation-access'
          AND d.version = 3 AND d.status = 'published'
          AND rs.rule_set_id = 'sisflow-user-operation-access.default'
          AND rs.version = 3
          AND rs.decision_type_id = 'user.operation.access'
          AND rs.scope = 'user.operation.access'
    ) THEN
        RAISE EXCEPTION 'published user-operation Policy/Rule Set v3 is unavailable';
    END IF;
END $$;
