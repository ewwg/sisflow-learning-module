BEGIN;

-- Generic, typed Fact Registry. The registry describes fact contracts; it does
-- not manufacture facts or claim that a domain provider exists.
CREATE TABLE IF NOT EXISTS public.policy_registry_fact_definitions (
    fact_key text PRIMARY KEY,
    value_type text NOT NULL CHECK (value_type IN ('boolean','string','number','integer','object','array','json')),
    description text NOT NULL,
    owner text NOT NULL,
    source_document_id text,
    source_document_version text,
    normative_status text NOT NULL DEFAULT 'unverified'
        CHECK (normative_status IN ('unverified','draft','approved','rejected')),
    status text NOT NULL DEFAULT 'active'
        CHECK (status IN ('active','retired')),
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (length(btrim(fact_key)) > 0),
    CHECK (length(btrim(owner)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_policy_registry_fact_definitions_active
    ON public.policy_registry_fact_definitions(fact_key)
    WHERE status = 'active';

-- These four definitions are a bootstrap contract for the existing
-- resident-conversation-end policy, not proof of normative approval or source
-- availability. No providers are seeded because no authoritative producer
-- exists in the inspected source tree.
INSERT INTO public.policy_registry_fact_definitions (
    fact_key, value_type, description, owner,
    source_document_id, source_document_version, normative_status, status, metadata
)
VALUES
    ('resident.exit_allowed', 'boolean',
     'Whether the resident current mode permits ending the contact.',
     'resident-mode-service', 'chat-interaction-policy', '1.0.0-draft.2', 'draft', 'active',
     '{"bootstrap":true}'::jsonb),
    ('representative.can_end_contact', 'boolean',
     'Whether the active representative has authority to end this contact.',
     'representative-authority-service', 'chat-interaction-policy', '1.0.0-draft.2', 'draft', 'active',
     '{"bootstrap":true}'::jsonb),
    ('access.exit_allowed', 'boolean',
     'Whether the applicable access rule permits ending the contact.',
     'resident-access-service', 'chat-interaction-policy', '1.0.0-draft.2', 'draft', 'active',
     '{"bootstrap":true,"missing_normative_dependency":"resident access order"}'::jsonb),
    ('procedures.blocking_contact', 'boolean',
     'Whether an unfinished procedure blocks ending the contact.',
     'procedure-lifecycle-service', 'chat-interaction-policy', '1.0.0-draft.2', 'draft', 'active',
     '{"bootstrap":true}'::jsonb)
ON CONFLICT (fact_key) DO NOTHING;

COMMIT;
