BEGIN;

-- Stage 7.2: preserve currently effective legacy local-user restrictions under
-- the canonical participant/sissy authorization subject. Source rows are never
-- updated, revoked, or deleted. New constraints are additive and independently
-- auditable. This migration is idempotent through the immutable source mapping.

DO $$
BEGIN
    IF to_regclass('public.access_control_constraints') IS NULL
       OR to_regclass('public.access_control_constraint_rules') IS NULL
       OR to_regclass('public.access_control_constraint_events') IS NULL THEN
        RAISE EXCEPTION 'Stage 7 access-control constraint schema is required';
    END IF;
    IF NOT EXISTS (
        SELECT 1
        FROM public.policy_registry_documents d
        JOIN public.policy_registry_rule_sets rs
          ON rs.policy_id=d.policy_id AND rs.policy_version=d.version
        WHERE d.policy_id='sisflow-user-operation-access'
          AND d.version=3 AND d.status='published'
          AND rs.rule_set_id='sisflow-user-operation-access.default'
          AND rs.version=3
          AND rs.decision_type_id='user.operation.access'
          AND rs.scope='user.operation.access'
    ) THEN
        RAISE EXCEPTION 'published user-operation Policy/Rule Set v3 is required';
    END IF;
    IF EXISTS (
        SELECT 1
        FROM public.access_control_constraints c
        WHERE c.subject_kind='user' AND c.subject_id='sissy'
          AND c.status='active' AND c.valid_from<=now()
          AND (c.valid_until IS NULL OR c.valid_until>now())
    ) THEN
        RAISE EXCEPTION 'active legacy user/sissy constraints require explicit review; refusing implicit migration';
    END IF;
    IF EXISTS (
        SELECT 1
        FROM public.access_control_constraints c
        WHERE c.subject_kind='user' AND c.subject_id='local-user'
          AND c.status='active' AND c.valid_from<=now()
          AND (c.valid_until IS NULL OR c.valid_until>now())
          AND NOT EXISTS (
              SELECT 1 FROM public.access_control_constraint_rules r
              WHERE r.constraint_id=c.id
          )
    ) THEN
        RAISE EXCEPTION 'an effective local-user constraint has no rules; refusing to lose its enforcement';
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS public.access_control_constraint_legacy_migrations (
    source_constraint_id uuid PRIMARY KEY
        REFERENCES public.access_control_constraints(id),
    target_constraint_id uuid NOT NULL UNIQUE
        REFERENCES public.access_control_constraints(id),
    source_subject_kind text NOT NULL,
    source_subject_id text NOT NULL,
    migrated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT access_control_constraint_legacy_migrations_source
        CHECK (source_subject_kind='user' AND source_subject_id='local-user')
);

CREATE OR REPLACE FUNCTION public.reject_access_control_legacy_migration_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'access-control legacy migration links are append-only';
END;
$$;

DROP TRIGGER IF EXISTS trg_access_control_legacy_migrations_append_only
    ON public.access_control_constraint_legacy_migrations;
CREATE TRIGGER trg_access_control_legacy_migrations_append_only
    BEFORE UPDATE OR DELETE ON public.access_control_constraint_legacy_migrations
    FOR EACH ROW EXECUTE FUNCTION public.reject_access_control_legacy_migration_mutation();

SELECT set_config('sisflow.actor_id', 'stage7-legacy-enforcement-migration', true);

CREATE TEMP TABLE _sisflow_stage7_legacy_constraint_map ON COMMIT DROP AS
SELECT c.id AS source_constraint_id,
       gen_random_uuid() AS target_constraint_id,
       c.reason,
       c.valid_from,
       c.valid_until
FROM public.access_control_constraints c
WHERE c.subject_kind='user' AND c.subject_id='local-user'
  AND c.status='active' AND c.valid_from<=now()
  AND (c.valid_until IS NULL OR c.valid_until>now())
  AND NOT EXISTS (
      SELECT 1
      FROM public.access_control_constraint_legacy_migrations m
      WHERE m.source_constraint_id=c.id
  );

INSERT INTO public.access_control_constraints (
    id, subject_kind, subject_id, issued_by, reason, status,
    valid_from, valid_until
)
SELECT m.target_constraint_id,
       'participant',
       'sissy',
       'stage7-legacy-enforcement-migration',
       'Preserved effective legacy restriction from constraint ' ||
           m.source_constraint_id::text || ': ' || m.reason,
       'draft',
       m.valid_from,
       m.valid_until
FROM _sisflow_stage7_legacy_constraint_map m;

INSERT INTO public.access_control_constraint_rules (
    constraint_id, operation_id, resource_type,
    selector_type, selector_value, effect
)
SELECT m.target_constraint_id, r.operation_id, r.resource_type,
       r.selector_type, r.selector_value, r.effect
FROM _sisflow_stage7_legacy_constraint_map m
JOIN public.access_control_constraint_rules r
  ON r.constraint_id=m.source_constraint_id
ON CONFLICT (constraint_id, operation_id, resource_type, selector_type, selector_value, effect)
DO NOTHING;

INSERT INTO public.access_control_constraint_legacy_migrations (
    source_constraint_id, target_constraint_id,
    source_subject_kind, source_subject_id
)
SELECT source_constraint_id, target_constraint_id, 'user', 'local-user'
FROM _sisflow_stage7_legacy_constraint_map
ON CONFLICT (source_constraint_id) DO NOTHING;

UPDATE public.access_control_constraints target
SET status='active', activated_at=now()
FROM _sisflow_stage7_legacy_constraint_map m
WHERE target.id=m.target_constraint_id
  AND target.status='draft';

DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM public.access_control_constraints source
        WHERE source.subject_kind='user' AND source.subject_id='local-user'
          AND source.status='active' AND source.valid_from<=now()
          AND (source.valid_until IS NULL OR source.valid_until>now())
          AND NOT EXISTS (
              SELECT 1
              FROM public.access_control_constraint_legacy_migrations link
              JOIN public.access_control_constraints target
                ON target.id=link.target_constraint_id
              WHERE link.source_constraint_id=source.id
                AND target.subject_kind='participant'
                AND target.subject_id='sissy'
                AND target.status='active'
          )
    ) THEN
        RAISE EXCEPTION 'one or more effective local-user constraints lack an active participant/sissy replacement';
    END IF;
END $$;

COMMENT ON TABLE public.access_control_constraint_legacy_migrations IS
    'Append-only provenance links from immutable legacy user/local-user constraints to additive participant/sissy constraints created by Stage 7.2.';

COMMIT;
