BEGIN;

-- Canonical user-facing conversation operations. Each administrative decision
-- has exactly two values: allowed or not_allowed. Policy Engine checks remain
-- runtime checks and are deliberately not stored in this registry.
INSERT INTO public.conversation_operation_permissions
    (operation_id, label, decision, description, updated_by)
VALUES
    ('conversation.access.request', 'Запросить беседу', 'allowed',
     'Запросить беседу с представителем. Проверка допуска выполняется отдельно.', 'system-bootstrap'),
    ('conversation.message.send', 'Отправить сообщение', 'allowed',
     'Отправить сообщение в активной беседе.', 'system-bootstrap'),
    ('conversation.question.ask', 'Задать вопрос', 'allowed',
     'Задать вопрос по предмету приёма.', 'system-bootstrap'),
    ('conversation.state.report', 'Сообщить о своём состоянии', 'allowed',
     'Сообщить о своём состоянии, сомнениях или переживаниях.', 'system-bootstrap'),
    ('conversation.disagreement.express', 'Выразить несогласие', 'allowed',
     'Выразить несогласие.', 'system-bootstrap'),
    ('conversation.difficulty.report', 'Сообщить о затруднении', 'allowed',
     'Сообщить о затруднениях.', 'system-bootstrap'),
    ('conversation.explanation.request', 'Запросить разъяснение', 'allowed',
     'Запросить разъяснение решения, следующего шага или причины отказа.', 'system-bootstrap'),
    ('conversation.action.inability.report', 'Сообщить о невозможности действия', 'allowed',
     'Сообщить о невозможности выполнить требуемое действие.', 'system-bootstrap'),
    ('conversation.end.request', 'Попросить завершить контакт', 'allowed',
     'Попросить завершить контакт.', 'system-bootstrap'),
    ('conversation.interrupt', 'Прервать контакт', 'allowed',
     'Прервать контакт.', 'system-bootstrap'),
    ('conversation.resume', 'Возобновить контакт', 'allowed',
     'Возобновить прерванный контакт.', 'system-bootstrap')
ON CONFLICT (operation_id) DO UPDATE
SET label = EXCLUDED.label,
    description = EXCLUDED.description,
    updated_at = now();

-- Completion is controlled by the Policy Engine's conversation.end.allowed
-- check, not by a separate administrator-managed completion permission.
DELETE FROM public.conversation_operation_permissions
WHERE operation_id = 'conversation.end.complete';

COMMIT;
