-- Governance directives and assignments are independent management objects.
CREATE TABLE IF NOT EXISTS public.governance_directives (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    process_id UUID NOT NULL REFERENCES public.governance_process_instances(id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 240),
    body TEXT NOT NULL CHECK (length(trim(body)) BETWEEN 1 AND 20000),
    status TEXT NOT NULL DEFAULT 'issued' CHECK (status IN ('issued','cancelled')),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_directives_process ON public.governance_directives(process_id, created_at DESC);

CREATE OR REPLACE FUNCTION public.governance_directive_identity_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.process_id IS DISTINCT FROM NEW.process_id
       OR OLD.title IS DISTINCT FROM NEW.title
       OR OLD.body IS DISTINCT FROM NEW.body
       OR OLD.created_by IS DISTINCT FROM NEW.created_by
       OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
        RAISE EXCEPTION 'governance directive identity/content is immutable';
    END IF;
    IF OLD.status = 'cancelled' AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'cancelled directive cannot be reopened';
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_directive_identity_immutable ON public.governance_directives;
CREATE TRIGGER trg_governance_directive_identity_immutable
    BEFORE UPDATE ON public.governance_directives
    FOR EACH ROW EXECUTE FUNCTION public.governance_directive_identity_immutable();

CREATE TABLE IF NOT EXISTS public.governance_directive_events (
    id BIGSERIAL PRIMARY KEY,
    directive_id UUID NOT NULL REFERENCES public.governance_directives(id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (event_type IN ('directive_issued','directive_cancelled')),
    actor_id TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_directive_events ON public.governance_directive_events(directive_id, created_at, id);
CREATE OR REPLACE FUNCTION public.governance_directive_event_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance directive events are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_directive_event_immutable ON public.governance_directive_events;
CREATE TRIGGER trg_governance_directive_event_immutable
    BEFORE UPDATE OR DELETE ON public.governance_directive_events
    FOR EACH ROW EXECUTE FUNCTION public.governance_directive_event_immutable();

CREATE TABLE IF NOT EXISTS public.governance_assignments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    directive_id UUID NOT NULL REFERENCES public.governance_directives(id) ON DELETE RESTRICT,
    process_id UUID NOT NULL REFERENCES public.governance_process_instances(id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 240),
    instructions TEXT NOT NULL CHECK (length(trim(instructions)) BETWEEN 1 AND 20000),
    assigned_to TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'assigned' CHECK (status IN ('assigned','accepted','blocked','clarification_requested','result_submitted','completed','cancelled')),
    result JSONB,
    review_comment TEXT,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    accepted_at TIMESTAMPTZ,
    submitted_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_governance_assignments_assignee ON public.governance_assignments(assigned_to, status, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_governance_assignments_process ON public.governance_assignments(process_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.governance_assignment_events (
    id BIGSERIAL PRIMARY KEY,
    assignment_id UUID NOT NULL REFERENCES public.governance_assignments(id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (event_type IN ('assignment_created','assignment_accepted','assignment_blocked','clarification_requested','result_submitted','result_accepted','result_returned','assignment_cancelled')),
    actor_id TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_assignment_events ON public.governance_assignment_events(assignment_id, created_at, id);

CREATE OR REPLACE FUNCTION public.governance_assignment_identity_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.directive_id IS DISTINCT FROM NEW.directive_id
       OR OLD.process_id IS DISTINCT FROM NEW.process_id
       OR OLD.assigned_to IS DISTINCT FROM NEW.assigned_to
       OR OLD.title IS DISTINCT FROM NEW.title
       OR OLD.instructions IS DISTINCT FROM NEW.instructions
       OR OLD.created_by IS DISTINCT FROM NEW.created_by
       OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
        RAISE EXCEPTION 'governance assignment identity is immutable';
    END IF;
    IF OLD.status IN ('completed','cancelled') AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'completed/cancelled assignment cannot be reopened';
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_assignment_identity_immutable ON public.governance_assignments;
CREATE TRIGGER trg_governance_assignment_identity_immutable
    BEFORE UPDATE ON public.governance_assignments
    FOR EACH ROW EXECUTE FUNCTION public.governance_assignment_identity_immutable();

CREATE OR REPLACE FUNCTION public.governance_assignment_transition_guard()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status IS NOT DISTINCT FROM OLD.status THEN RETURN NEW; END IF;
    IF OLD.status = 'assigned' AND NEW.status IN ('accepted','blocked','clarification_requested','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'accepted' AND NEW.status IN ('blocked','clarification_requested','result_submitted','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'blocked' AND NEW.status IN ('accepted','clarification_requested','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'clarification_requested' AND NEW.status IN ('accepted','cancelled') THEN RETURN NEW; END IF;
    IF OLD.status = 'result_submitted' AND NEW.status IN ('completed','accepted') THEN RETURN NEW; END IF;
    RAISE EXCEPTION 'invalid governance assignment transition: % -> %', OLD.status, NEW.status;
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_assignment_transition_guard ON public.governance_assignments;
CREATE TRIGGER trg_governance_assignment_transition_guard
    BEFORE UPDATE OF status ON public.governance_assignments
    FOR EACH ROW EXECUTE FUNCTION public.governance_assignment_transition_guard();

CREATE OR REPLACE FUNCTION public.governance_assignment_event_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance assignment events are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_assignment_event_immutable ON public.governance_assignment_events;
CREATE TRIGGER trg_governance_assignment_event_immutable
    BEFORE UPDATE OR DELETE ON public.governance_assignment_events
    FOR EACH ROW EXECUTE FUNCTION public.governance_assignment_event_immutable();
