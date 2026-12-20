-- IAC access-decision audit. Append-only evidence for authorization decisions.
CREATE TABLE IF NOT EXISTS public.iac_access_decisions (
    id BIGSERIAL PRIMARY KEY,
    subject_id TEXT,
    operation_id TEXT NOT NULL,
    object_type TEXT NOT NULL,
    object_id TEXT NOT NULL,
    effect TEXT NOT NULL CHECK (effect IN ('allow','deny','indeterminate')),
    privilege_id TEXT,
    policy_rule_id TEXT,
    organization_graph_id TEXT,
    organization_version INTEGER,
    policy_graph_id TEXT,
    policy_version INTEGER,
    reason TEXT NOT NULL,
    decision JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_iac_access_decisions_subject_created
    ON public.iac_access_decisions(subject_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_iac_access_decisions_object_created
    ON public.iac_access_decisions(object_type, object_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_iac_access_decisions_operation_created
    ON public.iac_access_decisions(operation_id, created_at DESC);

COMMENT ON TABLE public.iac_access_decisions IS
    'Append-only audit of IAC authorization decisions. This table records decisions; it does not grant privileges.';

CREATE OR REPLACE FUNCTION public.iac_access_decisions_append_only()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'IAC access decision audit is append-only';
END;
$$;

DROP TRIGGER IF EXISTS trg_iac_access_decisions_append_only ON public.iac_access_decisions;
CREATE TRIGGER trg_iac_access_decisions_append_only
    BEFORE UPDATE OR DELETE ON public.iac_access_decisions
    FOR EACH ROW EXECUTE FUNCTION public.iac_access_decisions_append_only();
