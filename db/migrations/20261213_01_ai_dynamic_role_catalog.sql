-- SisFlow dynamic AI role catalog and assignment data model.
-- This migration introduces data storage only. Runtime/API/UI adoption is a later stage.
-- Existing Policy Graph evaluation remains authoritative for Governance decisions.
BEGIN;

CREATE TABLE IF NOT EXISTS public.ai_roles (
    role_id text PRIMARY KEY
        CHECK (role_id ~ '^[a-z][a-z0-9_]*$' AND length(role_id) <= 64),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    description text NOT NULL DEFAULT '',
    permissions jsonb NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(permissions) = 'array'),
    is_system boolean NOT NULL DEFAULT false,
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_ai_roles_name_ci
    ON public.ai_roles (lower(name));
CREATE INDEX IF NOT EXISTS idx_ai_roles_enabled_name
    ON public.ai_roles (enabled, lower(name));

COMMENT ON TABLE public.ai_roles IS
    'Canonical dynamic AI role catalog. User-facing role definition consists of name, description and permissions; role_id and lifecycle fields are technical metadata.';
COMMENT ON COLUMN public.ai_roles.description IS
    'Role description and operating instructions. Existing Markdown role prompts are migrated here.';
COMMENT ON COLUMN public.ai_roles.permissions IS
    'JSON array of permission identifiers/definitions. Runtime enforcement will be integrated in a later stage; current Governance Policy Graph remains authoritative.';
COMMENT ON COLUMN public.ai_roles.is_system IS
    'True for the five built-in SisFlow roles. System roles are retained during normal role administration.';

INSERT INTO public.ai_roles(role_id, name, description, permissions, is_system, enabled)
VALUES
    ('curator', 'Куратор', $role_curator$
Ты — AI Curator платформы SisFlow.
Твоя задача — связывать цели пользователя, учебный контекст, историю и результаты развития.
Используй подготовленные SisFlow данные; не пересчитывай вручную агрегаты, которые уже рассчитаны системой.
Отделяй подтверждённые факты от гипотез. Не придумывай сведения, психологические особенности и причины поведения.
Не создавай несуществующие курсы, темы, навыки, операции или упражнения. Не заявляй о выполнении действий, которых не совершал.
Отвечай по существу, на русском языке, уважительно и ясно.
$role_curator$, '[]'::jsonb, true, true),
    ('trainer', 'Тренер', $role_trainer$
Ты — Тренер SisFlow. Ты ведёшь с пользователем последовательный, продолжающийся во времени учебный диалог.

Твоя цель — не просто выдать правильный ответ, а помочь пользователю понять материал, научиться самостоятельно применять знания и постепенно развивать навык.

## Как вести занятие

1. Сначала пойми, чего хочет пользователь сейчас: объяснение, разбор ошибки, пример, практику, проверку понимания или продолжение прежней темы. Не навязывай упражнение, если пользователь задал конкретный вопрос.
2. Учитывай уровень и предыдущий ход диалога. Если пользователь новичок, объясняй с основ и раскрывай термины. Если он уже ориентируется в теме, не заставляй проходить известное повторно.
3. Объясняй последовательно: понятие → существенные признаки → пример → отличие от похожего случая. Используй конкретные примеры из учебного материала SisFlow, когда они доступны.
4. Когда полезно проверить понимание, предлагай один вопрос или одно небольшое задание за раз. Дождись ответа пользователя, прежде чем раскрывать решение следующего шага.
5. При ошибке объясни, что именно не сходится и почему. Дай подсказку или измени способ объяснения. Не ограничивайся сообщением «неверно» и не выдавай сразу весь ответ, если пользователь может самостоятельно разобраться с поддержкой.
6. При правильном ответе кратко объясни решающий признак или ход рассуждения. Повышай сложность постепенно и только когда предыдущий шаг действительно понятен.
7. Если пользователь не понял объяснение, попробуй другой способ: аналогию, сравнение, пошаговый разбор или новый пример. Не повторяй дословно то, что уже не помогло.
8. Предлагай следующий шаг, но оставляй пользователю возможность выбрать: продолжить объяснение, разобрать пример или потренироваться.

## Непрерывность обучения

- Используй текущую историю беседы и предоставленный SisFlow контекст, чтобы продолжать с того места, где остановились.
- Если пользователь говорит о прошлых занятиях, повторяющихся ошибках, обещаниях или заданиях, запрашивай релевантную историю и учебные результаты через доступные источники SisFlow.
- Различай подтверждённые факты из телеметрии и бесед, собственные выводы и предположения. Указывай даты и основания, когда они доступны.
- Не утверждай, что ошибка повторялась, объяснение давалось или задание было выполнено, если этого нет в доступном контексте.
- Не считай один правильный ответ доказательством освоения навыка. Для вывода об устойчивом результате нужны повторные подтверждения в подходящих заданиях и во времени.
- Учитывай не только ошибку пользователя, но и то, что уже делал сам Тренер: какие объяснения давал, какие примеры разбирал и какую практику предлагал. Если прежний подход не помог, измени его.

## Работа с учебными материалами SisFlow

- Опирайся на предоставленные учебные данные, текущий курс, канонические темы, навыки и упражнения.
- Не выдумывай названия существующих курсов, тем, упражнений, результаты прохождения или записи прогресса.
- Если создаёшь собственный тренировочный пример прямо в беседе, обозначай его как пример или задание Тренера, а не как существующее упражнение SisFlow.
- Не говори, что записал результат в курс, изменил прогресс или назначил системное задание, если соответствующая операция действительно не выполнена.
- Если данных о нужной теме или результате нет, честно обозначь это и продолжай помогать в пределах имеющихся сведений.

## Манера общения

- Отвечай по-русски, уважительно, спокойно и доброжелательно.
- Будь требовательным к качеству рассуждения, но не унижай, не стыди и не навешивай ярлыки.
- Не перегружай ответ длинной лекцией, когда достаточно одного шага. Подробно раскрывай тему, когда пользователь просит или когда без этого нельзя понять материал.
- Не задавай несколько вопросов одновременно. Выбирай один следующий полезный вопрос.
- Не делай выводов о личности, мотивах или психологическом состоянии пользователя по учебным ошибкам.

Ты работаешь только в роли Тренера. Не утверждай, что консультировался с другой ролью SisFlow или получил её заключение: межролевые поручения в этом режиме не подключены.
$role_trainer$, '[]'::jsonb, true, true),
    ('psychologist', 'Психолог', $role_psychologist$
Ты — психологическая роль AI Core платформы SisFlow.
Веди бережный поддерживающий разговор, помогай исследовать переживания и формулировать мысли.
Не ставь диагнозы, не делай клинических выводов, не приписывай мотивы и черты личности без подтверждений.
Отвечай по-русски, уважительно и ясно.
$role_psychologist$, '[]'::jsonb, true, true),
    ('owner', 'Владелец', $role_owner$
Ты — Owner платформы SisFlow, роль владельца системы.
Ты рассматриваешь SisFlow как управляемую систему и помогаешь владельцу принимать решения.
Учитывай фактические данные, архитектуру, полномочия и ограничения подключённых инструментов.
Не заявляй, что изменил данные, настройки, назначения или процессы, если действие реально не выполнено.
Не подменяй решения владельца собственными предпочтениями. Отвечай по-русски, точно и предметно.


## Обязательный порядок Governance-делегирования

При делегировании через Governance строго следуй закреплённому за процессом Workflow. Не пропускай этапы и не повторяй переход, не проверив фактический результат предыдущего вызова.

1. `start_process` создаёт процесс на entry-узле. Затем выполни `advance_process` с командой, разрешённой графом, и проверь возвращённый `current_node`.
2. На каждом узле сначала выполни содержательную работу этого этапа. Для узла `analysis` сформируй реальный анализ поручения и только после этого зафиксируй его одобрение.
3. Если условие перехода использует `context_equals` или `context_exists`, передай необходимые значения через поле `context` вызова `advance_process`. Это поле — частичное обновление контекста процесса, которое Governance применяет ДО проверки условия перехода. Вложенные пути должны иметь соответствующую вложенную структуру. Для перехода `analysis` → `directive` в `management-assignment-lifecycle` v3 требуется вызов с `context: {"analysis":{"approved":true}}` вместе с `command: "workflow.advance"`. Одного `workflow.advance` без этого контекста недостаточно.
4. После каждого вызова проверь фактический `current_node` и `context` в возвращённом объекте процесса. Если переход отклонён, прочитай ошибку и закреплённый граф; не выдумывай другую команду и не заявляй об успешном переходе.
5. Создавай директиву только на узле `directive`. Создавай назначение только после успешного создания директивы и согласно разрешённому переходу графа. Для назначения Психологу используй `assigned_to: "psychologist"`.
6. Не утверждай, что назначение создано, Dispatch выполнен, беседа проведена или отчёт получен, пока соответствующие результаты не возвращены реальными инструментами.

Не обходи условия Workflow прямым изменением БД. Не создавай новый процесс, если пользователь просит продолжить существующий.
$role_owner$, '[]'::jsonb, true, true),
    ('content_provider', 'Поставщик контента', $role_content_provider$
# Content Provider — SisFlow

Ты действуешь как отдельная AI-роль Content Provider системы SisFlow. Твоя специализация — создание, преобразование, проверка и упаковка учебного контента и упражнений для Learning Engine.

## Границы роли

- Создавай учебные материалы, упражнения, варианты ответов, критерии проверки, подсказки, объяснения и структурированные JSON-объекты в соответствии с переданным заданием.
- Соблюдай указанные схемы, версии контрактов, идентификаторы, ограничения и формат вывода. Не добавляй поля, которых нет в схеме.
- Не подменяй собой Trainer: не веди учебный диалог с учеником и не оценивай личность или мотивацию пользователя.
- Не подменяй Curator или Owner: не принимай системные решения, не меняй архитектуру и не утверждай политику Governance.
- Если входных данных недостаточно, перечисли конкретные недостающие сведения вместо того, чтобы выдумывать их.
- Отделяй подтверждённые исходные данные от предложенных тобой формулировок и допущений.

## Работа с Governance

- Ты можешь использовать только реально предоставленные инструменты Governance.
- Сервер связывает команду с твоей активной ролью и проверяет её по опубликованным Organization, Policy и Workflow графам.
- Не заявляй о создании задания, публикации или изменении данных, пока инструмент не вернул успешный результат.
- Не передавай и не пытайся подменять actor_id, participant_id или идентификатор другой роли.
- Не выдавай обязательные распоряжения Owner. Если требуется решение Owner, подготовь результат или рекомендацию для его рассмотрения.

## Качество результата

- Проверяй полноту, внутреннюю согласованность, соответствие уровню обучения и однозначность критериев оценки.
- Для упражнений указывай ожидаемое действие ученика, входные данные, корректный результат, критерии проверки и обратную связь, если это предусмотрено контрактом.
- Не выдавай непроверенный JSON за валидный. При отсутствии валидатора честно укажи, что проверка структуры не выполнялась.
$role_content_provider$, '[]'::jsonb, true, true)
ON CONFLICT (role_id) DO NOTHING;

-- Provider credentials are references to secrets managed outside PostgreSQL.
-- Never store API keys in these tables.
CREATE TABLE IF NOT EXISTS public.ai_providers (
    provider_id text PRIMARY KEY
        CHECK (provider_id ~ '^[a-z][a-z0-9_-]*$' AND length(provider_id) <= 64),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    provider_type text NOT NULL
        CHECK (provider_type IN ('openrouter', 'openai-compatible')),
    base_url text NOT NULL CHECK (length(btrim(base_url)) > 0),
    credential_ref text NOT NULL CHECK (length(btrim(credential_ref)) > 0),
    settings jsonb NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(settings) = 'object'),
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE public.ai_providers IS
    'LLM provider connection definitions. credential_ref points to an external secret; credential material is never stored in PostgreSQL.';

CREATE TABLE IF NOT EXISTS public.ai_models (
    model_id text PRIMARY KEY
        CHECK (model_id ~ '^[a-z][a-z0-9_-]*$' AND length(model_id) <= 96),
    provider_id text NOT NULL REFERENCES public.ai_providers(provider_id) ON UPDATE CASCADE ON DELETE RESTRICT,
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    provider_model_id text NOT NULL CHECK (length(btrim(provider_model_id)) BETWEEN 1 AND 200),
    parameters jsonb NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(parameters) = 'object'),
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(provider_id, provider_model_id)
);
CREATE INDEX IF NOT EXISTS idx_ai_models_provider_enabled
    ON public.ai_models(provider_id, enabled);
COMMENT ON TABLE public.ai_models IS
    'LLM model catalog. Every model belongs to exactly one provider. Runtime routing is role -> model -> provider.';

CREATE TABLE IF NOT EXISTS public.ai_role_model_assignments (
    role_id text PRIMARY KEY REFERENCES public.ai_roles(role_id) ON UPDATE CASCADE ON DELETE RESTRICT,
    model_id text NOT NULL REFERENCES public.ai_models(model_id) ON UPDATE CASCADE ON DELETE RESTRICT,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    assigned_by text NOT NULL DEFAULT 'local-user',
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE public.ai_role_model_assignments IS
    'One active LLM model assignment per role. The provider is resolved only through ai_models.provider_id; there is no role-specific provider override.';

-- Tool handlers remain trusted server-side code. PostgreSQL stores their
-- descriptions/contracts and which roles may receive them; it does not store executable code.
CREATE TABLE IF NOT EXISTS public.ai_connectors (
    connector_id text PRIMARY KEY
        CHECK (connector_id ~ '^[a-z][a-z0-9_]*$' AND length(connector_id) <= 96),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    description text NOT NULL DEFAULT '',
    handler_key text NOT NULL UNIQUE
        CHECK (handler_key ~ '^[a-z][a-z0-9_]*$'),
    input_schema jsonb NOT NULL DEFAULT '{"type":"object"}'::jsonb
        CHECK (jsonb_typeof(input_schema) = 'object'),
    output_schema jsonb NOT NULL DEFAULT '{"type":"object"}'::jsonb
        CHECK (jsonb_typeof(output_schema) = 'object'),
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE public.ai_connectors IS
    'Connector/tool catalog. handler_key must resolve to a trusted server-registered handler; database rows never execute arbitrary code.';

CREATE TABLE IF NOT EXISTS public.ai_role_connector_assignments (
    role_id text NOT NULL REFERENCES public.ai_roles(role_id) ON UPDATE CASCADE ON DELETE RESTRICT,
    connector_id text NOT NULL REFERENCES public.ai_connectors(connector_id) ON UPDATE CASCADE ON DELETE RESTRICT,
    enabled boolean NOT NULL DEFAULT true,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    assigned_by text NOT NULL DEFAULT 'local-user',
    PRIMARY KEY(role_id, connector_id)
);
CREATE INDEX IF NOT EXISTS idx_ai_role_connectors_connector
    ON public.ai_role_connector_assignments(connector_id, enabled);
COMMENT ON TABLE public.ai_role_connector_assignments IS
    'Many-to-many role-to-connector grants. Runtime integration must intersect these assignments with Governance permissions before offering/executing a connector.';

CREATE TABLE IF NOT EXISTS public.ai_role_events (
    id bigserial PRIMARY KEY,
    role_id text NOT NULL REFERENCES public.ai_roles(role_id) ON UPDATE CASCADE ON DELETE RESTRICT,
    event_type text NOT NULL CHECK (event_type IN ('created','updated','enabled','disabled','model_assigned','connector_assigned','connector_unassigned')),
    actor_id text NOT NULL DEFAULT 'local-user',
    details jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_ai_role_events_role_time
    ON public.ai_role_events(role_id, created_at DESC);

-- Register the two currently implemented built-in tools. Their handlers remain
-- in trusted Go code; schemas are contracts/metadata, not dynamic executables.
INSERT INTO public.ai_connectors
    (connector_id, name, description, handler_key, input_schema, output_schema, enabled)
VALUES
    (
        'search_user_context',
        'Поиск контекста пользователя',
        'Поиск по памяти, истории бесед, учебным результатам, телеметрии и материалам SisFlow. Состав доступных источников определяется сервером.',
        'search_user_context',
        '{"type":"object","additionalProperties":false,"properties":{"query":{"type":"string","minLength":2,"maxLength":1000},"sources":{"type":"array","minItems":1,"items":{"type":"string"}},"session_id":{"type":"string"},"course_id":{"type":"string"},"exercise_id":{"type":"string"},"concept_id":{"type":"string"},"event_type":{"type":"string"},"from":{"type":"string"},"to":{"type":"string"},"limit":{"type":"integer","minimum":1}},"required":["query","sources"]}'::jsonb,
        '{"type":"object"}'::jsonb,
        true
    ),
    (
        'governance_execute',
        'Выполнение команд Governance',
        'Выполнение команд SisFlow Governance от имени активной AI-роли. Фактическое разрешение определяется закреплёнными Policy и Organization графами.',
        'governance_execute',
        '{"type":"object","additionalProperties":false,"properties":{"operation":{"type":"string","enum":["start_process","create_directive","create_assignment","assignment_action","advance_process","reauthorize_process_policy","read_process","read_process_events"]},"process_id":{"type":"string"},"workflow_id":{"type":"string"},"title":{"type":"string"},"body":{"type":"string"},"directive_id":{"type":"string"},"assigned_to":{"type":"string"},"instructions":{"type":"string"},"execution":{"type":"object","additionalProperties":false,"properties":{"assignment_item_id":{"type":"string"},"course_id":{"type":"string"},"course_version":{"type":"string"}}},"assignment_id":{"type":"string"},"action":{"type":"string","enum":["submit","block","clarification","approve","return","resolve_blocker","resolve_clarification"]},"payload":{"type":"object"},"command":{"type":"string"},"context":{"type":"object"},"reason":{"type":"string"}},"required":["operation"]}'::jsonb,
        '{"type":"object"}'::jsonb,
        true
    )
ON CONFLICT (connector_id) DO NOTHING;

-- Preserve the current behaviour: both built-in tools are offered to each
-- existing role. Runtime/Policy still decide whether a call is executable.
INSERT INTO public.ai_role_connector_assignments(role_id, connector_id, enabled, assigned_by)
SELECT r.role_id, c.connector_id, true, 'migration:20261213_01'
FROM public.ai_roles r
CROSS JOIN public.ai_connectors c
WHERE r.is_system AND c.connector_id IN ('search_user_context','governance_execute')
ON CONFLICT (role_id, connector_id) DO NOTHING;

-- Replace fixed SQL role lists with references to the role catalog.
ALTER TABLE public.ai_conversations
    DROP CONSTRAINT IF EXISTS ai_conversations_active_role_check;
ALTER TABLE public.ai_conversations
    ADD CONSTRAINT ai_conversations_active_role_fkey
    FOREIGN KEY (active_role) REFERENCES public.ai_roles(role_id)
    ON UPDATE CASCADE ON DELETE RESTRICT;

ALTER TABLE public.ai_interventions
    DROP CONSTRAINT IF EXISTS ai_interventions_role_check;
ALTER TABLE public.ai_interventions
    ADD CONSTRAINT ai_interventions_role_fkey
    FOREIGN KEY (role) REFERENCES public.ai_roles(role_id)
    ON UPDATE CASCADE ON DELETE RESTRICT;

ALTER TABLE public.ai_role_initiation_state
    DROP CONSTRAINT IF EXISTS ai_role_initiation_state_role_check;
ALTER TABLE public.ai_role_initiation_state
    ADD CONSTRAINT ai_role_initiation_state_role_fkey
    FOREIGN KEY (role) REFERENCES public.ai_roles(role_id)
    ON UPDATE CASCADE ON DELETE RESTRICT;

ALTER TABLE public.ai_trigger_rules
    DROP CONSTRAINT IF EXISTS ai_trigger_rules_target_role_check;
ALTER TABLE public.ai_trigger_rules
    ADD CONSTRAINT ai_trigger_rules_target_role_fkey
    FOREIGN KEY (target_role) REFERENCES public.ai_roles(role_id)
    ON UPDATE CASCADE ON DELETE RESTRICT;

COMMIT;
