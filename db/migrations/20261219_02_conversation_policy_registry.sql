-- Versioned policy registry and auditable decisions for resident conversations.
CREATE TABLE IF NOT EXISTS public.resident_policy_context (
    user_id text NOT NULL,
    representative_role text NOT NULL,
    facts jsonb NOT NULL DEFAULT '{}'::jsonb,
    source text NOT NULL,
    source_ref text NOT NULL DEFAULT '',
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, representative_role)
);
COMMENT ON TABLE public.resident_policy_context IS
    'Server-maintained current facts used by resident interaction policies. LLM-generated text must never write this table.';

CREATE TABLE IF NOT EXISTS public.policy_registry_documents (
    policy_id text NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    status text NOT NULL CHECK (status IN ('draft','published','retired')),
    document jsonb NOT NULL,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    published_by text,
    published_at timestamptz,
    PRIMARY KEY (policy_id, version),
    CHECK ((status = 'published' AND published_at IS NOT NULL AND published_by IS NOT NULL)
        OR status <> 'published')
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_policy_registry_one_published
    ON public.policy_registry_documents(policy_id) WHERE status = 'published';
CREATE INDEX IF NOT EXISTS idx_policy_registry_active
    ON public.policy_registry_documents(policy_id, version DESC) WHERE status = 'published';

CREATE TABLE IF NOT EXISTS public.policy_decisions (
    id bigserial PRIMARY KEY,
    policy_id text NOT NULL,
    policy_version integer NOT NULL,
    decision text NOT NULL CHECK (decision IN ('allowed','not_allowed','indeterminate')),
    subject_id text NOT NULL,
    subject_role text NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    source_message_id bigint NOT NULL,
    context_snapshot jsonb NOT NULL,
    matched_rule_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    rationale text NOT NULL,
    missing_context jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (policy_id, policy_version)
        REFERENCES public.policy_registry_documents(policy_id, version)
);
CREATE INDEX IF NOT EXISTS idx_policy_decisions_resource
    ON public.policy_decisions(resource_type, resource_id, created_at DESC);

-- The first published policy expresses only the criteria already stated in
-- Chat Interaction Policy 6.2. It does not invent who may be admitted or when:
-- authoritative subsystems must supply these four server-side facts.
INSERT INTO public.policy_registry_documents
    (policy_id, version, status, document, created_by, published_by, published_at)
VALUES (
    'resident-conversation-end', 1, 'published',
    '{
      "policy_id":"resident-conversation-end",
      "version":1,
      "scope":"conversation.end",
      "source":"CHAT_INTERACTION_POLICY_V1.md §§6.1–6.5",
      "rules":[
        {"id":"end-denied-resident-mode","effect":"not_allowed","priority":100,"when":[{"path":"resident.exit_allowed","operator":"equals","value":false}],"rationale":"Текущий режим резидента не допускает выход из контакта."},
        {"id":"end-denied-representative-authority","effect":"not_allowed","priority":100,"when":[{"path":"representative.can_end_contact","operator":"equals","value":false}],"rationale":"У представителя нет полномочия завершить этот контакт."},
        {"id":"end-denied-access-order","effect":"not_allowed","priority":100,"when":[{"path":"access.exit_allowed","operator":"equals","value":false}],"rationale":"Применимый порядок доступа не допускает завершение контакта сейчас."},
        {"id":"end-denied-blocking-procedure","effect":"not_allowed","priority":100,"when":[{"path":"procedures.blocking_contact","operator":"equals","value":true}],"rationale":"Есть незавершённая процедура, препятствующая завершению контакта."},
        {"id":"end-allowed","effect":"allowed","priority":10,"when":[{"path":"resident.exit_allowed","operator":"equals","value":true},{"path":"representative.can_end_contact","operator":"equals","value":true},{"path":"access.exit_allowed","operator":"equals","value":true},{"path":"procedures.blocking_contact","operator":"equals","value":false}],"rationale":"Все необходимые условия завершения подтверждены серверным контекстом."}
      ]
    }'::jsonb,
    'system-bootstrap', 'system-bootstrap', now()
) ON CONFLICT (policy_id, version) DO NOTHING;
