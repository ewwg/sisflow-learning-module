BEGIN;

-- 1. Типы решений. Тип определяет допустимые результаты проверки.
CREATE TABLE IF NOT EXISTS public.policy_registry_decision_types (
    decision_type_id text PRIMARY KEY,
    description text NOT NULL,
    outcomes jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (jsonb_typeof(outcomes) = 'array')
);

-- 2. Версионируемые наборы правил.
-- Один документ может содержать несколько наборов правил.
CREATE TABLE IF NOT EXISTS public.policy_registry_rule_sets (
    rule_set_id text NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    policy_id text NOT NULL,
    policy_version integer NOT NULL,
    decision_type_id text NOT NULL,
    scope text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (rule_set_id, version),

    UNIQUE (policy_id, policy_version, rule_set_id),

    FOREIGN KEY (policy_id, policy_version)
        REFERENCES public.policy_registry_documents(policy_id, version),

    FOREIGN KEY (decision_type_id)
        REFERENCES public.policy_registry_decision_types(decision_type_id),

    CHECK (jsonb_typeof(metadata) = 'object')
);

CREATE INDEX IF NOT EXISTS idx_policy_registry_rule_sets_policy
    ON public.policy_registry_rule_sets(policy_id, policy_version);

-- 3. Нормализованные правила.
CREATE TABLE IF NOT EXISTS public.policy_registry_rules (
    rule_set_id text NOT NULL,
    rule_set_version integer NOT NULL,
    rule_id text NOT NULL,
    priority integer NOT NULL DEFAULT 0,
    effect text NOT NULL,
    conditions jsonb NOT NULL,
    rationale text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (rule_set_id, rule_set_version, rule_id),

    FOREIGN KEY (rule_set_id, rule_set_version)
        REFERENCES public.policy_registry_rule_sets(rule_set_id, version),

    CHECK (length(trim(rule_id)) > 0),
    CHECK (length(trim(effect)) > 0),
    CHECK (jsonb_typeof(conditions) = 'array'),
    CHECK (jsonb_typeof(metadata) = 'object')
);

CREATE INDEX IF NOT EXISTS idx_policy_registry_rules_priority
    ON public.policy_registry_rules(
        rule_set_id,
        rule_set_version,
        priority DESC
    );

-- 4. Явные отношения между правилами.
CREATE TABLE IF NOT EXISTS public.policy_registry_rule_relations (
    rule_set_id text NOT NULL,
    rule_set_version integer NOT NULL,
    source_rule_id text NOT NULL,
    target_rule_id text NOT NULL,
    relation_type text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (
        rule_set_id,
        rule_set_version,
        source_rule_id,
        target_rule_id,
        relation_type
    ),

    FOREIGN KEY (rule_set_id, rule_set_version)
        REFERENCES public.policy_registry_rule_sets(rule_set_id, version),

    FOREIGN KEY (rule_set_id, rule_set_version, source_rule_id)
        REFERENCES public.policy_registry_rules(
            rule_set_id, rule_set_version, rule_id
        ),

    FOREIGN KEY (rule_set_id, rule_set_version, target_rule_id)
        REFERENCES public.policy_registry_rules(
            rule_set_id, rule_set_version, rule_id
        ),

    CHECK (source_rule_id <> target_rule_id),
    CHECK (relation_type IN (
        'overrides',
        'requires',
        'excludes',
        'refines'
    )),
    CHECK (jsonb_typeof(metadata) = 'object')
);

-- 5. История публикаций. Это журнал событий, не текущее состояние документа.
CREATE TABLE IF NOT EXISTS public.policy_registry_publication_history (
    id bigserial PRIMARY KEY,
    policy_id text NOT NULL,
    policy_version integer NOT NULL,
    event_type text NOT NULL,
    actor text NOT NULL,
    details jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at timestamptz NOT NULL DEFAULT now(),

    FOREIGN KEY (policy_id, policy_version)
        REFERENCES public.policy_registry_documents(policy_id, version),

    CHECK (event_type IN (
        'document_registered',
        'published',
        'retired'
    )),
    CHECK (jsonb_typeof(details) = 'object')
);

CREATE INDEX IF NOT EXISTS idx_policy_registry_publication_history
    ON public.policy_registry_publication_history(
        policy_id,
        policy_version,
        occurred_at DESC
    );

-- Журнал публикаций является append-only.
CREATE OR REPLACE FUNCTION public.reject_policy_registry_history_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION
        'policy registry publication history is append-only';
END;
$$;

DROP TRIGGER IF EXISTS trg_policy_registry_history_immutable
    ON public.policy_registry_publication_history;

CREATE TRIGGER trg_policy_registry_history_immutable
    BEFORE UPDATE OR DELETE
    ON public.policy_registry_publication_history
    FOR EACH ROW
    EXECUTE FUNCTION public.reject_policy_registry_history_mutation();

-- 6. Регистрируем первый тип решения.
INSERT INTO public.policy_registry_decision_types (
    decision_type_id,
    description,
    outcomes
)
VALUES (
    'conversation.end',
    'Решение о допустимости завершения пользовательского контакта.',
    '["allowed","not_allowed","indeterminate"]'::jsonb
)
ON CONFLICT (decision_type_id) DO NOTHING;

-- 7. Переносим существующий опубликованный документ
-- в нормализованную модель набора правил.
INSERT INTO public.policy_registry_rule_sets (
    rule_set_id,
    version,
    policy_id,
    policy_version,
    decision_type_id,
    scope,
    metadata
)
SELECT
    'resident-conversation-end.default',
    d.version,
    d.policy_id,
    d.version,
    'conversation.end',
    d.document->>'scope',
    jsonb_build_object(
        'source', d.document->>'source',
        'compatibility_projection', true
    )
FROM public.policy_registry_documents d
WHERE d.policy_id = 'resident-conversation-end'
  AND jsonb_typeof(d.document->'rules') = 'array'
ON CONFLICT (rule_set_id, version) DO NOTHING;

-- 8. Переносим правила из JSON-документа.
INSERT INTO public.policy_registry_rules (
    rule_set_id,
    rule_set_version,
    rule_id,
    priority,
    effect,
    conditions,
    rationale
)
SELECT
    'resident-conversation-end.default',
    d.version,
    r.value->>'id',
    COALESCE((r.value->>'priority')::integer, 0),
    r.value->>'effect',
    COALESCE(r.value->'when', '[]'::jsonb),
    COALESCE(r.value->>'rationale', '')
FROM public.policy_registry_documents d
CROSS JOIN LATERAL jsonb_array_elements(d.document->'rules') AS r(value)
WHERE d.policy_id = 'resident-conversation-end'
  AND jsonb_typeof(d.document->'rules') = 'array'
ON CONFLICT (rule_set_id, rule_set_version, rule_id) DO NOTHING;

-- 9. Фиксируем историю существующих документов.
INSERT INTO public.policy_registry_publication_history (
    policy_id,
    policy_version,
    event_type,
    actor,
    details
)
SELECT
    d.policy_id,
    d.version,
    'document_registered',
    d.created_by,
    jsonb_build_object('status_at_migration', d.status)
FROM public.policy_registry_documents d
WHERE NOT EXISTS (
    SELECT 1
    FROM public.policy_registry_publication_history h
    WHERE h.policy_id = d.policy_id
      AND h.policy_version = d.version
      AND h.event_type = 'document_registered'
);

INSERT INTO public.policy_registry_publication_history (
    policy_id,
    policy_version,
    event_type,
    actor,
    details
)
SELECT
    d.policy_id,
    d.version,
    d.status,
    COALESCE(d.published_by, d.created_by),
    jsonb_build_object('backfilled', true)
FROM public.policy_registry_documents d
WHERE d.status IN ('published', 'retired')
  AND NOT EXISTS (
      SELECT 1
      FROM public.policy_registry_publication_history h
      WHERE h.policy_id = d.policy_id
        AND h.policy_version = d.version
        AND h.event_type = d.status
  );

COMMIT;