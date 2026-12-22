BEGIN;

-- General-purpose authorization audit. The conversation-specific
-- policy_decisions table remains intact for backward compatibility.
CREATE UNIQUE INDEX IF NOT EXISTS uq_policy_registry_rule_sets_audit_pin
    ON public.policy_registry_rule_sets(
        rule_set_id, version, policy_id, policy_version
    );

CREATE TABLE IF NOT EXISTS public.policy_authorization_decisions (
    id bigserial PRIMARY KEY,
    correlation_id text NOT NULL,
    actor_kind text NOT NULL,
    actor_id text NOT NULL,
    caller text NOT NULL,
    decision_type_id text NOT NULL,
    operation text NOT NULL,
    scope text NOT NULL,
    subject_kind text NOT NULL,
    subject_id text NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    policy_id text NOT NULL,
    policy_version integer NOT NULL CHECK (policy_version > 0),
    rule_set_id text NOT NULL,
    rule_set_version integer NOT NULL CHECK (rule_set_version > 0),
    outcome text NOT NULL CHECK (outcome IN ('allowed','not_allowed','indeterminate')),
    matched_rule_ids jsonb NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(matched_rule_ids) = 'array'),
    missing_context jsonb NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(missing_context) = 'array'),
    rationale text NOT NULL,
    request_snapshot jsonb NOT NULL CHECK (jsonb_typeof(request_snapshot) = 'object'),
    facts_snapshot jsonb NOT NULL CHECK (jsonb_typeof(facts_snapshot) = 'object'),
    fact_provenance jsonb NOT NULL CHECK (jsonb_typeof(fact_provenance) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),

    FOREIGN KEY (policy_id, policy_version)
        REFERENCES public.policy_registry_documents(policy_id, version),
    FOREIGN KEY (decision_type_id)
        REFERENCES public.policy_registry_decision_types(decision_type_id),
    FOREIGN KEY (rule_set_id, rule_set_version, policy_id, policy_version)
        REFERENCES public.policy_registry_rule_sets(
            rule_set_id, version, policy_id, policy_version
        ),

    CHECK (length(btrim(correlation_id)) > 0),
    CHECK (length(btrim(actor_kind)) > 0),
    CHECK (length(btrim(actor_id)) > 0),
    CHECK (length(btrim(caller)) > 0),
    CHECK (length(btrim(operation)) > 0),
    CHECK (length(btrim(scope)) > 0),
    CHECK (length(btrim(subject_kind)) > 0),
    CHECK (length(btrim(subject_id)) > 0),
    CHECK (length(btrim(resource_type)) > 0),
    CHECK (length(btrim(resource_id)) > 0),
    CHECK (length(btrim(rationale)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_policy_authorization_decisions_subject
    ON public.policy_authorization_decisions(subject_kind, subject_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_policy_authorization_decisions_resource
    ON public.policy_authorization_decisions(resource_type, resource_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_policy_authorization_decisions_correlation
    ON public.policy_authorization_decisions(correlation_id);
CREATE INDEX IF NOT EXISTS idx_policy_authorization_decisions_rule_set
    ON public.policy_authorization_decisions(rule_set_id, rule_set_version, created_at DESC);

CREATE OR REPLACE FUNCTION public.reject_policy_authorization_decision_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'policy authorization decisions are append-only';
END;
$$;

DROP TRIGGER IF EXISTS trg_policy_authorization_decisions_immutable
    ON public.policy_authorization_decisions;
CREATE TRIGGER trg_policy_authorization_decisions_immutable
    BEFORE UPDATE OR DELETE ON public.policy_authorization_decisions
    FOR EACH ROW
    EXECUTE FUNCTION public.reject_policy_authorization_decision_mutation();

COMMENT ON TABLE public.policy_authorization_decisions IS
    'Append-only audit of generic Policy Registry authorization decisions, including exact policy pins, resolved identities, fact snapshots and provenance.';

COMMIT;
