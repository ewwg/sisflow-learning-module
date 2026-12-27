-- Stage 7: individual user access-control constraints.
-- This is an additive domain-data migration only. Policy evaluation remains
-- exclusively in Policy Registry + AuthorizationEngine/AuthorizationService.
-- Apply to an isolated test database first; do not rewrite historical data.

BEGIN;

CREATE TABLE IF NOT EXISTS public.access_control_constraints (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subject_kind text NOT NULL,
    subject_id text NOT NULL,
    issued_by text NOT NULL,
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'active', 'revoked', 'superseded')),
    valid_from timestamptz NOT NULL DEFAULT now(),
    valid_until timestamptz,
    supersedes_constraint_id uuid REFERENCES public.access_control_constraints(id),
    superseded_by_constraint_id uuid REFERENCES public.access_control_constraints(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    activated_at timestamptz,
    closed_at timestamptz,
    closed_by text,
    closed_reason text,
    CONSTRAINT access_control_constraints_subject_nonempty
        CHECK (length(btrim(subject_kind)) > 0 AND length(btrim(subject_id)) > 0),
    CONSTRAINT access_control_constraints_issuer_nonempty
        CHECK (length(btrim(issued_by)) > 0),
    CONSTRAINT access_control_constraints_reason_nonempty
        CHECK (length(btrim(reason)) > 0),
    CONSTRAINT access_control_constraints_validity
        CHECK (valid_until IS NULL OR valid_until > valid_from),
    CONSTRAINT access_control_constraints_not_self_referential
        CHECK (supersedes_constraint_id IS DISTINCT FROM id
           AND superseded_by_constraint_id IS DISTINCT FROM id),
    CONSTRAINT access_control_constraints_lifecycle_fields
        CHECK (
            (status = 'draft' AND activated_at IS NULL AND closed_at IS NULL
                AND closed_by IS NULL AND closed_reason IS NULL
                AND superseded_by_constraint_id IS NULL)
            OR
            (status = 'active' AND activated_at IS NOT NULL AND closed_at IS NULL
                AND closed_by IS NULL AND closed_reason IS NULL
                AND superseded_by_constraint_id IS NULL)
            OR
            (status = 'revoked' AND activated_at IS NOT NULL AND closed_at IS NOT NULL
                AND length(btrim(closed_by)) > 0 AND length(btrim(closed_reason)) > 0
                AND superseded_by_constraint_id IS NULL)
            OR
            (status = 'superseded' AND activated_at IS NOT NULL AND closed_at IS NOT NULL
                AND length(btrim(closed_by)) > 0 AND length(btrim(closed_reason)) > 0
                AND superseded_by_constraint_id IS NOT NULL)
        )
);

CREATE INDEX IF NOT EXISTS access_control_constraints_subject_status_idx
    ON public.access_control_constraints(subject_kind, subject_id, status);
CREATE INDEX IF NOT EXISTS access_control_constraints_validity_idx
    ON public.access_control_constraints(valid_from, valid_until)
    WHERE status = 'active';
CREATE INDEX IF NOT EXISTS access_control_constraints_supersedes_idx
    ON public.access_control_constraints(supersedes_constraint_id)
    WHERE supersedes_constraint_id IS NOT NULL;

-- A predecessor may have at most one active replacement. The row-locking
-- lifecycle trigger below closes the predecessor in the same transaction;
-- this index is a second, declarative concurrency guard.
CREATE UNIQUE INDEX IF NOT EXISTS access_control_constraints_one_active_replacement_idx
    ON public.access_control_constraints(supersedes_constraint_id)
    WHERE status = 'active' AND supersedes_constraint_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.access_control_constraint_rules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    constraint_id uuid NOT NULL REFERENCES public.access_control_constraints(id),
    operation_id text NOT NULL,
    resource_type text NOT NULL
        CHECK (resource_type IN ('ai_role', 'conversation')),
    selector_type text NOT NULL CHECK (selector_type IN ('exact', 'all')),
    selector_value text NOT NULL,
    effect text NOT NULL CHECK (effect IN ('deny', 'allow_only')),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT access_control_constraint_rules_nonempty
        CHECK (length(btrim(operation_id)) > 0 AND length(btrim(selector_value)) > 0),
    CONSTRAINT access_control_constraint_rules_all_selector
        CHECK (selector_type <> 'all' OR selector_value = '*'),
    CONSTRAINT access_control_constraint_rules_exact_selector
        CHECK (selector_type <> 'exact' OR selector_value <> '*'),
    CONSTRAINT access_control_constraint_rules_unique
        UNIQUE(constraint_id, operation_id, resource_type, selector_type, selector_value, effect)
);

CREATE INDEX IF NOT EXISTS access_control_constraint_rules_constraint_idx
    ON public.access_control_constraint_rules(constraint_id);
CREATE INDEX IF NOT EXISTS access_control_constraint_rules_lookup_idx
    ON public.access_control_constraint_rules(operation_id, resource_type, selector_type, selector_value, effect);

-- Lifecycle and rule changes are recorded by database triggers so callers
-- cannot accidentally omit the audit event when changing domain state.
CREATE TABLE IF NOT EXISTS public.access_control_constraint_events (
    id bigserial PRIMARY KEY,
    constraint_id uuid NOT NULL REFERENCES public.access_control_constraints(id),
    event_type text NOT NULL CHECK (event_type IN (
        'constraint_created', 'constraint_activated', 'constraint_revoked', 'constraint_superseded',
        'rule_added', 'rule_removed'
    )),
    actor_id text NOT NULL,
    details jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    CHECK (length(btrim(actor_id)) > 0),
    CHECK (jsonb_typeof(details) = 'object')
);

CREATE INDEX IF NOT EXISTS access_control_constraint_events_constraint_idx
    ON public.access_control_constraint_events(constraint_id, occurred_at, id);

CREATE OR REPLACE FUNCTION public.reject_access_control_event_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'access control constraint events are append-only';
END;
$$;

DROP TRIGGER IF EXISTS trg_access_control_events_immutable
    ON public.access_control_constraint_events;
CREATE TRIGGER trg_access_control_events_immutable
    BEFORE UPDATE OR DELETE ON public.access_control_constraint_events
    FOR EACH ROW EXECUTE FUNCTION public.reject_access_control_event_mutation();

CREATE OR REPLACE FUNCTION public.access_control_event_actor(p_fallback text)
RETURNS text
LANGUAGE sql
STABLE
AS $$
    SELECT COALESCE(NULLIF(current_setting('sisflow.actor_id', true), ''), p_fallback, 'system')
$$;

CREATE OR REPLACE FUNCTION public.access_control_constraints_guard_insert()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.status <> 'draft' OR NEW.activated_at IS NOT NULL
       OR NEW.closed_at IS NOT NULL OR NEW.closed_by IS NOT NULL
       OR NEW.closed_reason IS NOT NULL OR NEW.superseded_by_constraint_id IS NOT NULL
    THEN
        RAISE EXCEPTION 'access control constraints must be inserted as a clean draft';
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_access_control_constraints_guard_insert
    ON public.access_control_constraints;
CREATE TRIGGER trg_access_control_constraints_guard_insert
    BEFORE INSERT ON public.access_control_constraints
    FOR EACH ROW EXECUTE FUNCTION public.access_control_constraints_guard_insert();

CREATE OR REPLACE FUNCTION public.access_control_constraints_guard_update()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.status = 'draft' THEN
        IF NEW.status <> 'active'
           OR NEW.id IS DISTINCT FROM OLD.id
           OR NEW.subject_kind IS DISTINCT FROM OLD.subject_kind
           OR NEW.subject_id IS DISTINCT FROM OLD.subject_id
           OR NEW.issued_by IS DISTINCT FROM OLD.issued_by
           OR NEW.reason IS DISTINCT FROM OLD.reason
           OR NEW.valid_from IS DISTINCT FROM OLD.valid_from
           OR NEW.valid_until IS DISTINCT FROM OLD.valid_until
           OR NEW.supersedes_constraint_id IS DISTINCT FROM OLD.supersedes_constraint_id
           OR NEW.superseded_by_constraint_id IS DISTINCT FROM OLD.superseded_by_constraint_id
           OR NEW.created_at IS DISTINCT FROM OLD.created_at
           OR NEW.closed_at IS DISTINCT FROM OLD.closed_at
           OR NEW.closed_by IS DISTINCT FROM OLD.closed_by
           OR NEW.closed_reason IS DISTINCT FROM OLD.closed_reason
        THEN
            RAISE EXCEPTION 'draft constraint content is immutable; only activation is permitted';
        END IF;
        IF NEW.activated_at IS NULL THEN
            RAISE EXCEPTION 'activation timestamp is required';
        END IF;
        IF NOT EXISTS (
            SELECT 1 FROM public.access_control_constraint_rules r WHERE r.constraint_id = OLD.id
        ) THEN
            RAISE EXCEPTION 'an access control constraint must contain at least one rule before activation';
        END IF;
        IF NEW.supersedes_constraint_id IS NOT NULL THEN
            -- Serialize all replacement activations for this predecessor.
            -- The AFTER trigger below closes it before this transaction commits.
            PERFORM 1
              FROM public.access_control_constraints previous
             WHERE previous.id = NEW.supersedes_constraint_id
               AND previous.subject_kind = NEW.subject_kind
               AND previous.subject_id = NEW.subject_id
               AND previous.status = 'active'
               AND previous.superseded_by_constraint_id IS NULL
             FOR UPDATE;
            IF NOT FOUND THEN
                RAISE EXCEPTION 'the constraint being superseded must still be active for the same subject';
            END IF;
        END IF;
        RETURN NEW;
    END IF;

    -- Once active, the constraint's subject, scope, validity and provenance are
    -- immutable. Only an explicit close transition is permitted.
    IF OLD.status <> 'active'
       OR NEW.status NOT IN ('revoked', 'superseded')
       OR NEW.id IS DISTINCT FROM OLD.id
       OR NEW.subject_kind IS DISTINCT FROM OLD.subject_kind
       OR NEW.subject_id IS DISTINCT FROM OLD.subject_id
       OR NEW.issued_by IS DISTINCT FROM OLD.issued_by
       OR NEW.reason IS DISTINCT FROM OLD.reason
       OR NEW.valid_from IS DISTINCT FROM OLD.valid_from
       OR NEW.valid_until IS DISTINCT FROM OLD.valid_until
       OR NEW.supersedes_constraint_id IS DISTINCT FROM OLD.supersedes_constraint_id
       OR NEW.created_at IS DISTINCT FROM OLD.created_at
       OR NEW.activated_at IS DISTINCT FROM OLD.activated_at
       OR NEW.closed_at IS NULL
       OR NEW.closed_by IS NULL
       OR length(btrim(NEW.closed_by)) = 0
       OR NEW.closed_reason IS NULL
       OR length(btrim(NEW.closed_reason)) = 0
    THEN
        RAISE EXCEPTION 'active access control constraint is immutable except for revoke or supersede';
    END IF;

    IF NEW.status = 'revoked' AND NEW.superseded_by_constraint_id IS NOT NULL THEN
        RAISE EXCEPTION 'revoked constraint cannot reference a superseding constraint';
    END IF;
    IF NEW.status = 'superseded' THEN
        IF NEW.superseded_by_constraint_id IS NULL THEN
            RAISE EXCEPTION 'superseding constraint reference is required';
        END IF;
        IF NOT EXISTS (
            SELECT 1 FROM public.access_control_constraints replacement
            WHERE replacement.id = NEW.superseded_by_constraint_id
              AND replacement.subject_kind = OLD.subject_kind
              AND replacement.subject_id = OLD.subject_id
              AND replacement.status = 'active'
              AND replacement.supersedes_constraint_id = OLD.id
        ) THEN
            RAISE EXCEPTION 'replacement constraint must exist for the same subject';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_access_control_constraints_guard_update
    ON public.access_control_constraints;
CREATE TRIGGER trg_access_control_constraints_guard_update
    BEFORE UPDATE ON public.access_control_constraints
    FOR EACH ROW EXECUTE FUNCTION public.access_control_constraints_guard_update();

CREATE OR REPLACE FUNCTION public.access_control_constraints_validate_supersedes()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    v_subject_kind text;
    v_subject_id text;
    v_status text;
    v_superseded_by uuid;
BEGIN
    IF NEW.supersedes_constraint_id IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT subject_kind, subject_id, status, superseded_by_constraint_id
      INTO v_subject_kind, v_subject_id, v_status, v_superseded_by
      FROM public.access_control_constraints
     WHERE id = NEW.supersedes_constraint_id
     FOR UPDATE;
    IF NOT FOUND
       OR v_subject_kind IS DISTINCT FROM NEW.subject_kind
       OR v_subject_id IS DISTINCT FROM NEW.subject_id
       OR v_status <> 'active'
       OR v_superseded_by IS NOT NULL
    THEN
        RAISE EXCEPTION 'superseded constraint must be active, not already superseded, and belong to the same subject';
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_access_control_constraints_validate_supersedes
    ON public.access_control_constraints;
CREATE TRIGGER trg_access_control_constraints_validate_supersedes
    BEFORE INSERT OR UPDATE OF supersedes_constraint_id, subject_kind, subject_id
    ON public.access_control_constraints
    FOR EACH ROW EXECUTE FUNCTION public.access_control_constraints_validate_supersedes();

CREATE OR REPLACE FUNCTION public.reject_access_control_constraint_delete()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'access control constraints cannot be physically deleted';
END;
$$;
DROP TRIGGER IF EXISTS trg_access_control_constraints_no_delete
    ON public.access_control_constraints;
CREATE TRIGGER trg_access_control_constraints_no_delete
    BEFORE DELETE ON public.access_control_constraints
    FOR EACH ROW EXECUTE FUNCTION public.reject_access_control_constraint_delete();

CREATE OR REPLACE FUNCTION public.access_control_constraint_audit_event()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    v_event_type text;
    v_actor text;
    v_constraint_id uuid;
    v_details jsonb;
BEGIN
    IF TG_OP = 'INSERT' THEN
        v_constraint_id := NEW.id;
        v_event_type := 'constraint_created';
        v_actor := public.access_control_event_actor(NEW.issued_by);
        v_details := jsonb_build_object('status', NEW.status, 'subject_kind', NEW.subject_kind, 'subject_id', NEW.subject_id);
        INSERT INTO public.access_control_constraint_events(constraint_id, event_type, actor_id, details)
        VALUES (v_constraint_id, v_event_type, v_actor, v_details);
        RETURN NEW;
    END IF;

    IF OLD.status IS DISTINCT FROM NEW.status THEN
        v_constraint_id := NEW.id;
        v_event_type := CASE NEW.status
            WHEN 'active' THEN 'constraint_activated'
            WHEN 'revoked' THEN 'constraint_revoked'
            WHEN 'superseded' THEN 'constraint_superseded'
        END;
        v_actor := public.access_control_event_actor(COALESCE(NEW.closed_by, NEW.issued_by));
        v_details := jsonb_build_object(
            'previous_status', OLD.status, 'new_status', NEW.status,
            'closed_reason', NEW.closed_reason,
            'superseded_by_constraint_id', NEW.superseded_by_constraint_id
        );
        INSERT INTO public.access_control_constraint_events(constraint_id, event_type, actor_id, details)
        VALUES (v_constraint_id, v_event_type, v_actor, v_details);
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_access_control_constraints_audit
    ON public.access_control_constraints;
CREATE TRIGGER trg_access_control_constraints_audit
    AFTER INSERT OR UPDATE ON public.access_control_constraints
    FOR EACH ROW EXECUTE FUNCTION public.access_control_constraint_audit_event();

-- Activating a replacement and superseding its predecessor are one atomic
-- transaction. This prevents a window with two effective active constraints and
-- prevents two concurrent replacements from both becoming active.
CREATE OR REPLACE FUNCTION public.access_control_constraints_close_predecessor()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    v_actor text;
BEGIN
    IF OLD.status = 'draft' AND NEW.status = 'active'
       AND NEW.supersedes_constraint_id IS NOT NULL THEN
        v_actor := public.access_control_event_actor(NEW.issued_by);
        UPDATE public.access_control_constraints
           SET status = 'superseded',
               superseded_by_constraint_id = NEW.id,
               closed_at = now(),
               closed_by = v_actor,
               closed_reason = 'Automatically superseded by access-control constraint ' || NEW.id::text
         WHERE id = NEW.supersedes_constraint_id
           AND status = 'active'
           AND superseded_by_constraint_id IS NULL;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'predecessor constraint could not be atomically superseded';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_access_control_constraints_close_predecessor
    ON public.access_control_constraints;
CREATE TRIGGER trg_access_control_constraints_close_predecessor
    AFTER UPDATE OF status ON public.access_control_constraints
    FOR EACH ROW EXECUTE FUNCTION public.access_control_constraints_close_predecessor();

CREATE OR REPLACE FUNCTION public.access_control_constraint_rule_guard()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    v_constraint_id uuid;
    v_status text;
    v_actor text;
BEGIN
    v_constraint_id := CASE WHEN TG_OP = 'DELETE' THEN OLD.constraint_id ELSE NEW.constraint_id END;
    SELECT status, issued_by INTO v_status, v_actor
    FROM public.access_control_constraints WHERE id = v_constraint_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'access control constraint % does not exist', v_constraint_id;
    END IF;
    IF v_status <> 'draft' THEN
        RAISE EXCEPTION 'rules of an active or closed access control constraint are immutable';
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.constraint_id IS DISTINCT FROM NEW.constraint_id THEN
        RAISE EXCEPTION 'access control rule cannot be moved between constraints';
    END IF;
    IF TG_OP = 'UPDATE' THEN
        RAISE EXCEPTION 'access control rules are append/remove only while the constraint is draft';
    END IF;
    IF TG_OP = 'INSERT' THEN
        INSERT INTO public.access_control_constraint_events(constraint_id, event_type, actor_id, details)
        VALUES (NEW.constraint_id, 'rule_added', public.access_control_event_actor(v_actor),
            jsonb_build_object('rule_id', NEW.id, 'operation_id', NEW.operation_id,
                'resource_type', NEW.resource_type, 'selector_type', NEW.selector_type,
                'selector_value', NEW.selector_value, 'effect', NEW.effect));
        RETURN NEW;
    END IF;
    INSERT INTO public.access_control_constraint_events(constraint_id, event_type, actor_id, details)
    VALUES (OLD.constraint_id, 'rule_removed', public.access_control_event_actor(v_actor),
        jsonb_build_object('rule_id', OLD.id, 'operation_id', OLD.operation_id,
            'resource_type', OLD.resource_type, 'selector_type', OLD.selector_type,
            'selector_value', OLD.selector_value, 'effect', OLD.effect));
    RETURN OLD;
END;
$$;

DROP TRIGGER IF EXISTS trg_access_control_constraint_rules_guard
    ON public.access_control_constraint_rules;
CREATE TRIGGER trg_access_control_constraint_rules_guard
    BEFORE INSERT OR UPDATE OR DELETE ON public.access_control_constraint_rules
    FOR EACH ROW EXECUTE FUNCTION public.access_control_constraint_rule_guard();

COMMENT ON TABLE public.access_control_constraints IS
    'Individual subject access constraints. Domain input only; decisions are evaluated by Policy Engine.';
COMMENT ON TABLE public.access_control_constraint_rules IS
    'Immutable-after-activation scope rules for AI-role and conversation operations.';
COMMENT ON TABLE public.access_control_constraint_events IS
    'Append-only database-generated lifecycle and draft-rule audit events for access constraints.';

COMMIT;
