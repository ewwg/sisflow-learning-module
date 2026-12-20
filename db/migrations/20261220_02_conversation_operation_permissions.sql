BEGIN;

-- Direct, administrator-managed decisions for concrete conversation operations.
-- This registry is separate from resident-conversation-end: that policy continues
-- to decide whether a requested contact termination may actually be completed.
CREATE TABLE IF NOT EXISTS public.conversation_operation_permissions (
    operation_id text PRIMARY KEY,
    label text NOT NULL,
    decision text NOT NULL CHECK (decision IN ('allowed','not_allowed')),
    description text NOT NULL DEFAULT '',
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (length(btrim(operation_id)) > 0),
    CHECK (length(btrim(label)) > 0),
    CHECK (length(btrim(updated_by)) > 0)
);

CREATE TABLE IF NOT EXISTS public.conversation_operation_permission_audit (
    id bigserial PRIMARY KEY,
    operation_id text NOT NULL,
    old_decision text CHECK (old_decision IN ('allowed','not_allowed')),
    new_decision text NOT NULL CHECK (new_decision IN ('allowed','not_allowed')),
    changed_by text NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_conversation_operation_permission_audit
    ON public.conversation_operation_permission_audit(operation_id, changed_at DESC);

-- Only operations already represented by the current conversation permission
-- endpoint are registered here. Natural-language categories (question,
-- disagreement, difficulty report) remain aliases of message.send.
INSERT INTO public.conversation_operation_permissions
    (operation_id,label,decision,description,updated_by)
VALUES
    ('conversation.message.send','Отправить сообщение','allowed',
     'Базовая отправка сообщения в активной беседе.','system-bootstrap'),
    ('conversation.question.ask','Задать вопрос','allowed',
     'Отдельное разрешение на отправку вопроса.','system-bootstrap'),
    ('conversation.disagreement.express','Выразить несогласие','allowed',
     'Отдельное разрешение на выражение несогласия.','system-bootstrap'),
    ('conversation.difficulty.report','Сообщить о затруднении','allowed',
     'Отдельное разрешение на сообщение о затруднении или невозможности выполнить действие.','system-bootstrap'),
    ('conversation.end.request','Запросить завершение беседы','allowed',
     'Разрешает подать запрос; само завершение отдельно проверяется опубликованной политикой.','system-bootstrap'),
    ('conversation.end.complete','Завершить контакт','allowed',
     'Административный запрет блокирует завершение; разрешение не отменяет проверку resident-conversation-end.','system-bootstrap')
ON CONFLICT (operation_id) DO NOTHING;

COMMIT;
