-- Stage 6.5: durable Governance legacy-vs-Registry shadow parity observations.
-- Observational only: this table never participates in Enforcement decisions.
BEGIN;

CREATE TABLE IF NOT EXISTS public.governance_authorization_parity_observations (
    id bigserial PRIMARY KEY,
    request_id text NOT NULL,
    operation text NOT NULL,
    actor_id text NOT NULL,
    process_id uuid NULL,
    resource text NOT NULL,
    target_id text NULL,
    workflow_graph_id text NOT NULL DEFAULT '',
    workflow_graph_version integer NOT NULL DEFAULT 0,
    organization_graph_id text NOT NULL DEFAULT '',
    organization_version integer NOT NULL DEFAULT 0,
    source_policy_graph_id text NOT NULL DEFAULT '',
    source_policy_version integer NOT NULL DEFAULT 0,
    legacy_outcome text NOT NULL CHECK (legacy_outcome IN ('allowed','not_allowed','indeterminate','not_comparable')),
    legacy_gate text NOT NULL DEFAULT '',
    registry_outcome text NULL CHECK (registry_outcome IS NULL OR registry_outcome IN ('allowed','not_allowed','indeterminate')),
    registry_policy_id text NULL,
    registry_policy_version integer NULL,
    registry_rule_set_id text NULL,
    registry_rule_set_version integer NULL,
    registry_audit_id bigint NULL,
    parity_status text NOT NULL CHECK (parity_status IN ('match','mismatch','evaluation_error','not_comparable')),
    registry_error text NULL,
    details jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (length(btrim(request_id)) > 0),
    CHECK (length(btrim(operation)) > 0),
    CHECK (length(btrim(actor_id)) > 0),
    CHECK (
      (parity_status='not_comparable' AND legacy_outcome='not_comparable') OR
      (parity_status='evaluation_error' AND registry_error IS NOT NULL) OR
      (parity_status IN ('match','mismatch') AND registry_outcome IS NOT NULL AND legacy_outcome IN ('allowed','not_allowed','indeterminate'))
    )
);

CREATE INDEX IF NOT EXISTS idx_governance_auth_parity_created
    ON public.governance_authorization_parity_observations(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_governance_auth_parity_operation_status
    ON public.governance_authorization_parity_observations(operation,parity_status,created_at DESC);
CREATE INDEX IF NOT EXISTS idx_governance_auth_parity_process
    ON public.governance_authorization_parity_observations(process_id,created_at DESC)
    WHERE process_id IS NOT NULL;

CREATE OR REPLACE FUNCTION public.reject_governance_authorization_parity_mutation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'Governance authorization parity observations are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_authorization_parity_append_only
    ON public.governance_authorization_parity_observations;
CREATE TRIGGER trg_governance_authorization_parity_append_only
    BEFORE UPDATE OR DELETE ON public.governance_authorization_parity_observations
    FOR EACH ROW EXECUTE FUNCTION public.reject_governance_authorization_parity_mutation();

COMMIT;
