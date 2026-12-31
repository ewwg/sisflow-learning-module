-- Give Content Provider one generic headless-browser tool. The trusted Go
-- handler is registered in cmd/server; this row only describes its contract.
BEGIN;

INSERT INTO public.ai_connectors
    (connector_id, name, description, handler_key, input_schema, output_schema, enabled)
VALUES
    (
        'browser_action',
        'Управление фоновым браузером',
        'Открывает страницы, нажимает элементы, прокручивает страницы, делает снимки экрана и скачивает файлы в рамках авторизованной браузерной сессии Content Provider.',
        'browser_action',
        '{"type":"object","additionalProperties":false,"properties":{"action":{"type":"string","enum":["navigate","click","scroll","screenshot","download"]},"url":{"type":"string","maxLength":4096},"selector":{"type":"string","maxLength":1000},"pixels":{"type":"integer","minimum":-5000,"maximum":5000},"filename":{"type":"string","maxLength":255}},"required":["action"]}'::jsonb,
        '{"type":"object"}'::jsonb,
        true
    )
ON CONFLICT (connector_id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    handler_key = EXCLUDED.handler_key,
    input_schema = EXCLUDED.input_schema,
    output_schema = EXCLUDED.output_schema,
    enabled = EXCLUDED.enabled,
    updated_at = now();

INSERT INTO public.ai_role_connector_assignments(role_id, connector_id, enabled, assigned_by)
SELECT 'content_provider', 'browser_action', true, 'migration:20261231_07'
WHERE EXISTS (SELECT 1 FROM public.ai_roles WHERE role_id = 'content_provider')
ON CONFLICT (role_id, connector_id) DO UPDATE SET enabled = true;

UPDATE public.ai_roles
SET chat_instructions = concat_ws(E'\n\n', NULLIF(chat_instructions, ''), $browser_prompt$
## Работа с браузером

Для работы с веб-страницами используй инструмент `browser_action`. Это фоновый браузер SisFlow с постоянной сессией Content Provider.
Доступные действия:
- `navigate`: открыть URL (передай `url`);
- `click`: нажать элемент по CSS-селектору (передай `selector`);
- `scroll`: прокрутить страницу (необязательно `pixels`);
- `screenshot`: сохранить снимок текущей страницы;
- `download`: скачать файл по прямому URL (передай `url`, необязательно `filename`).

Проверяй результат каждого действия и продолжай по фактическому состоянию страницы. Не утверждай, что файл скачан, пока `download` не вернул успешный результат. Не пытайся обходить CAPTCHA, paywall, ограничения доступа или защиту сайта. Если требуется вход, сообщи пользователю о необходимости безопасно завершить первичную авторизацию; пароль не запрашивай в чате и не передавай модели.
$browser_prompt$)
WHERE role_id = 'content_provider';

COMMIT;
