# SisFlow — общий мониторинг, этап 1

Реализован первый сквозной слой мониторинга активности приложения.

## Что добавлено

- `activity` session создаётся отдельным `POST /api/v1/activity-sessions`.
- Activity ID хранится в `sessionStorage`: переживает перезагрузку вкладки, но отдельная вкладка получает отдельную сессию.
- `AppShell` отслеживает первую страницу и все последующие переходы между страницами.
- Регистрируются `app_opened`, `page_opened`, `page_navigation`, `app_hidden`, `app_visible`.
- События несут единый envelope в JSONB payload: `event_id`, `occurred_at`, `user_id`, `activity_session_id`, `source`, `context`, плюс данные события.
- `telemetry/batch` больше не создаёт фиктивную `learning` session. Он проверяет, что сессия уже существует, и только затем записывает событие.
- Course Runtime по-прежнему использует прежний `sisflow_session_id`. При обращении к Learning Handler учебная сессия связывается с activity session через `parent_session_id`.
- Чтение learning report через GET больше не создаёт новую learning session.

## Файлы

- `frontend/src/lib/session.js`
- `frontend/src/lib/telemetry.js`
- `frontend/src/appshell/AppShell.jsx`
- `frontend/src/learning/LearningScreen.jsx`
- `internal/httpapi/activity_session_handler.go`
- `internal/httpapi/telemetry_handler.go`
- `cmd/server/main.go`
- `db/migrations/20261104_activity_monitoring.sql`

## Установка

1. Сделать резервную копию БД.
2. Выполнить `db/migrations/20261104_activity_monitoring.sql`.
3. Развернуть backend и frontend из этой версии.
4. Открыть приложение и перейти по нескольким страницам.
5. Проверить `public.sessions`: должна появиться сессия `activity`; при входе в курс — отдельная `learning` сессия с `parent_session_id`, указывающим на activity.
6. Проверить `public.telemetry_events`: должны появиться `app_opened`, `page_opened` и `page_navigation` с `session_id`, равным activity session ID.

## Важные ограничения текущего этапа

- Изменения подготовлены в копии проекта; live DB и сервер не изменялись.
- SQL миграция не запускалась.
- В переданном ZIP нет `go.mod`; frontend dependencies в рабочем окружении не удалось полностью установить, поэтому полноценные Go/frontend build tests не выполнены. JavaScript-модули `session.js` и `telemetry.js` прошли `node --check`; Go-файлы отформатированы `gofmt`.
- Старые упражнения и Course Runtime пока не унифицированы по источнику событий: этот этап обеспечивает общий lifecycle приложения и навигацию. Следующий этап — подключить события каталога, уроков, материалов, практики и Course Runtime к тому же envelope без двойной записи.
- `app_hidden` не считается завершением сессии. Надёжное завершение/abandonment должно определяться серверной политикой по времени последней активности, а не только событием закрытия вкладки.
