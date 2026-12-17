# notifications — как затестить

Три уровня: оффлайн-юнит-тесты → локальная интеграция с заглушками → боевые сервисы.
Первые два не требуют никаких ключей и работают без интернета.

## Уровень 1. Юнит-тесты (без сети и кредов)

```bash
go test -v ./...
```

Что покрывается:

| Тест | Что проверяет |
| --- | --- |
| `TestFallbackFirstSuccess` | приоритет каналов: email упал → telegram доставил |
| `TestAllChannelsFail` | ошибка «all channels failed» с последней причиной |
| `TestUnregisteredChannelsError` | корректная ошибка, если канал не зарегистрирован (без `%!w(<nil>)`) |
| `TestEmailNilMetadataNoPanic` | nil-метаданные не паникуют |
| `TestEmailHeadersRealSMTPFlow` | письмо через **фейковый SMTP-сервер**: Subject закодирован (RFC 2047), `\r\n` в Title не пробивается заголовком (header injection) |
| `TestTelegramIDFromMetadata` | telegram_id как int64 / int / float64 (после JSON) / мусор |
| `TestTelegramSendRealFlow` | весь путь отправки через **фейковый api.telegram.org**: ParseMode=HTML, экранирование `<`, float64-метаданные |
| `TestTelegramSendAPIError` | ошибка API оборачивается и уводит канал в fallback |
| `TestInAppSenderInsert` | INSERT: колонки, порядок аргументов, `created_at` в UTC (через sqlmock) |
| `TestInAppSenderDBError` | ошибка БД оборачивается |

В CI достаточно этого уровня — гоняется без внешних сервисов.

## Уровень 2. Локальная интеграция (docker-заглушки)

### Email — MailHog (локальный SMTP-приёмник с веб-интерфейсом)

```bash
docker run -d --name mailhog -p 1025:1025 -p 8025:8025 mailhog/mailhog
SMTP_HOST=localhost SMTP_PORT=1025 MAIL_TO=me@example.com go run ./cmd/smoketest
# письмо открываем на http://localhost:8025
```

Учётка не нужна: без `SMTP_USER` AUTH не отправляется. Здесь видно, как письмо
выглядит реально (тема, кодировка, HTML-тело).

### In-App — PostgreSQL

```bash
docker run -d --name pg -p 5432:5432 -e POSTGRES_PASSWORD=test postgres:16
docker exec -i pg psql -U postgres < schema.sql
DATABASE_URL=postgres://postgres:test@localhost:5432/postgres?sslmode=disable go run ./cmd/smoketest
docker exec pg psql -U postgres -c "SELECT id, title, channel, status, created_at FROM notifications ORDER BY id DESC LIMIT 5;"
```

### Push / Telegram

Оффлайн-путь уже покрыт юнит-тестами с фейковыми серверами. Для ручной проверки
через смоук нужны реальные ключи — они бесплатные и делаются за пару минут
(см. уровень 3).

## Уровень 3. Боевые сервисы

### Telegram — runtime configuration

1. Создайте бота у [@BotFather](https://t.me/BotFather) и получите token.
2. Откройте личный чат с ботом и нажмите **Start** (Telegram запрещает боту первым писать пользователю).
3. Узнайте numeric `chat_id` через `getUpdates` бота или @userinfobot.
4. Укажите оба значения в общем `config.json` приложения:

```json
{
  "notifications": {
    "telegram": {
      "token": "123456:ABC",
      "chat_id": 123456789,
      "proxy": {
        "type": "socks5",
        "host": "127.0.0.1",
        "port": 19999
      }
    }
  }
}
```

`proxy` необязателен. Для сетей, где Telegram доступен только через SOCKS5,
укажите локальный адрес прокси. Этот прокси используется только Telegram-клиентом;
Windows, In-App и остальные HTTP-клиенты не перенастраиваются. При отсутствии
`proxy` используется прямое соединение.

`chat_id` — получатель по умолчанию для текущего single-user runtime. Значение
`telegram_id` в `Message.Metadata` при наличии имеет приоритет; это сохраняет
возможность перейти к нескольким получателям без изменения Sender API. Для
групповых чатов Telegram может выдавать отрицательный `chat_id`.

После настройки перезапустите сервер и отправьте событие, для которого в
`notifications.policy.rules` указан канал `telegram`. Smoke test также принимает
`TG_TOKEN` и `TG_CHAT_ID`.

### Push (FCM)

1. Создайте бесплатный тестовый проект в [Firebase Console](https://console.firebase.google.com/).
2. Project Settings → Service accounts → сгенерируйте private key JSON.
3. Токен устройства (`FCM_TOKEN`) получает мобильное приложение при регистрации.
4. Запустите:

```bash
FCM_CREDENTIALS=./firebase-sa.json FCM_TOKEN=<токен-устройства> go run ./cmd/smoketest
```

Оффлайн-эмуляции FCM без сервис-аккаунта нет — нужен тестовый проект.

### Email — реальный SMTP-провайдер

```bash
SMTP_HOST=smtp.gmail.com SMTP_PORT=587 SMTP_USER=you@gmail.com SMTP_PASS=<app-password> \
MAIL_FROM=you@gmail.com MAIL_TO=you@gmail.com go run ./cmd/smoketest
```

Для Gmail нужен App Password (обычный пароль не подойдёт). Порт 587 = STARTTLS,
его использует `net/smtp`. Для порта 465 (implicit TLS) стандартный `net/smtp`
не годится — нужен `tls.Dial`.

## Смоук-тест по каналам

`cmd/smoketest` шлёт **одно сообщение в каждый настроенный канал по отдельности**
и печатает результат каждого — сразу видно, какой канал жив, а какой фейлится:

```
✅ email    доставлено
❌ telegram telegram send failed: ...
✅ inapp    доставлено
```

Логика же приоритетов (fallback «первый успешный») покрыта юнит-тестами:
`TestFallbackFirstSuccess`, `TestAllChannelsFail`.

## Проверка приоритета каналов вручную

Смоук-тест шлёт в каналы по одному. Чтобы руками убедиться в fallback, временно
зарегистрируйте каналы в порядке приоритета и сломайте первый (например, укажите
несуществующий SMTP_HOST) — сообщение должно уйти через следующий живой канал.

## Physical notification storage (Stage 7)

Notification delivery behavior is controlled by the shared application `config.json`
through the `notifications` object. The policy is loaded at startup and applied by
`MultiChannelService`; it does not change the durable notification schema.

For an existing PostgreSQL database, apply migrations `001_notification_physical_layer.sql` and `002_notification_retry_worker.sql` in order before starting the updated server. For example: `psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f notifications/migrations/001_notification_physical_layer.sql` followed by `psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f notifications/migrations/002_notification_retry_worker.sql`. The migration preserves the legacy `notifications.user_id BIGINT` column and existing rows. It adds a textual `recipient_key` for the current SisFlow identity (e.g. `local-user`), event idempotency, read state, and the delivery ledger. For a fresh database, `schema.sql` contains
the complete physical schema.

HTTP endpoints:

- `GET /api/v1/notifications?limit=50&offset=0&unread_only=true`
- `POST /api/v1/notifications/{id}/read`

The current application is single-tenant and defaults the recipient to
`local-user`; an optional `user_id` query parameter follows the existing
single-tenant progress API convention. This is not an authentication boundary.

`source_event_id`, when supplied, is unique per recipient. Reprocessing the
same source event returns the existing notification instead of creating a
second one. `notification_deliveries` tracks channel state separately from
whether the user has read the notification.


## Durable retry worker (Stage 7.2)

Apply `migrations/002_notification_retry_worker.sql` after migration 001. It adds persisted provider metadata, retry scheduling, attempt limits and worker leases without changing `user_id BIGINT`.

The application owns the worker lifecycle:

```go
worker := notificationService.NewRetryWorker("notifications-worker-1")
go func() {
    if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
        log.Printf("notification retry worker stopped: %v", err)
    }
}()
```

`RunOnce` is available for controlled runs and integration tests. Failed deliveries use capped exponential backoff (default 30 seconds, maximum 30 minutes); `max_attempts` defaults to 8. Expired processing leases are reclaimed after a worker crash. PostgreSQL `FOR UPDATE SKIP LOCKED` prevents concurrent workers from claiming the same due row, and `claimed_by` prevents a stale worker from finalizing a lease that has since been reclaimed.


## Notification policy (Stage 7.3)

The shared `config.json` can define notification providers and delivery policy:

```json
{
  "notifications": {
    "email": {
      "host": "localhost",
      "port": 1025,
      "from": "noreply@example.com"
    },
    "telegram": {
      "token": ""
    },
    "push": {
      "credentials_path": ""
    },
    "policy": {
      "mode": "fallback",
      "channels": ["email", "telegram", "inapp"]
    }
  }
}
```

`policy.mode` accepts:

- `fallback` — try channels in the configured order and stop after the first success.
- `all` — attempt every configured channel; report provider or missing-sender errors
  after all attempts have completed.

`policy.channels` is optional. When omitted or empty, the service uses the
`channels` supplied in each `Message`. When present, it is the application-wide
channel order and replaces `Message.Channels`. Invalid modes fail application
startup instead of silently selecting a default. In-App is registered only when
PostgreSQL is configured.

## Event-driven notification policy engine (Stage 7.4)

The `notifications.policy.rules` array connects SisFlow LearningRuntime events to
notification messages. Rules are evaluated after runtime telemetry has been
committed. A notification failure is logged and does not roll back or fail the
learner's action; persisted channel failures remain the responsibility of the
Stage 7.2 retry worker.

Example:

```json
{
  "notifications": {
    "policy": {
      "mode": "fallback",
      "rules": [
        {
          "id": "course-finished",
          "enabled": true,
          "event_types": ["course_completed"],
          "type": "success",
          "channels": ["inapp", "telegram"],
          "title": "Курс завершён",
          "body": "Вы завершили курс {{.course_id}}",
          "conditions": [
            {"field": "course_id", "operator": "exists"}
          ]
        },
        {
          "id": "incorrect-attempt",
          "enabled": true,
          "event_types": ["attempt_completed"],
          "channels": ["inapp"],
          "title": "Попробуем ещё раз",
          "body": "Ответ на упражнение {{.exerciseId}} требует ещё одной попытки",
          "conditions": [
            {"field": "correct", "operator": "eq", "value": false}
          ]
        }
      ]
    }
  }
}
```

A rule needs a unique `id`, `enabled: true`, at least one `event_types` entry,
a non-empty `title`, and either rule-level `channels` or global
`policy.channels`. `event_types` accepts exact LearningRuntime event names or
`*`. Conditions are ANDed and support dot-separated payload paths with
`exists`, `eq`, `neq`, `contains`, `gt`, `gte`, `lt`, and `lte`. For `exists`,
`value` defaults to `true`; set it to `false` to match a missing field.

Templates use Go `text/template`. Payload fields are available at the root
(e.g. `{{.course_id}}`) and under `.payload`; `.event_id`, `.event_type`, and
`.user_key` are also available. `recipient_key` is optional and defaults to the
current runtime recipient (`local-user`). `type` defaults to `info`.

When global `policy.channels` is non-empty, it remains authoritative and
replaces channels on each generated message. If it is omitted, each matching
rule must provide its own `channels`. The deterministic runtime event ID plus
rule ID is used as `source_event_id`, so replaying the same event does not
create a second durable notification for the same recipient.


## End-to-end verification (Stage 7.5)

The runtime's `attempt_completed` payload currently includes `correct`,
`exerciseId`, `result`, and `partialCredit` (camelCase is preserved for the
runtime fields). It does not emit a `score` field. A rule for incorrect answers
should therefore match `correct == false`, as in the example above.

The PostgreSQL integration test
`TestPostgresIntegrationRuntimeEventPolicyDeliveryRetryAndReplay` exercises
the complete notification path using that runtime payload shape:

1. `attempt_completed` enters the policy engine.
2. The rules match `correct: false` and render `exerciseId` into the body.
3. An In-App notification is persisted and marked delivered.
4. A separate email notification records a simulated SMTP outage and is
   recovered by the durable retry worker.
5. Replaying the same event does not create duplicate notifications.

Run it against a dedicated test database with notification migrations 001 and
002 applied:

```powershell
$env:SISFLOW_TEST_DATABASE_URL = "postgres://..."
go test ./notifications -run TestPostgresIntegrationRuntimeEventPolicyDeliveryRetryAndReplay -count=1 -v
```

The integration test skips when `SISFLOW_TEST_DATABASE_URL` is not set. It
creates a unique recipient key and removes its notification rows on completion.


## Evgenia Core event contracts (Stage 7.14)

The shared event names are defined in `notifications/events.go`:

- `learning_assignment_created` — emitted by the service that commits a learning assignment. Payload: `assignment_id`, `title`, `course_id`, `initiator_id`, `initiator_type`.
- `dialogue_requested` — a request from Host, Trainer, or Curator to open a dialogue. Payload: `request_id`, `initiator_id`, `initiator_type`, `reason`. This event announces a request; it does not create or start the dialogue.

Both event constructors return the common `PolicyEvent` envelope (`id`, `type`, `user_key`, `payload`). The producer must supply a stable unique event ID and publish only after its business transaction commits. The initiator fields are descriptive metadata, not an authorization policy. The set of allowed initiator types is intentionally not restricted while the AI layer is being designed.

Example policy rules (merge into `notifications.policy`; the global `channels`
list must include every channel you expect to receive):

```json
{
  "mode": "all",
  "channels": ["windows", "inapp", "telegram"],
  "rules": [
    {
      "id": "learning-assignment-created",
      "enabled": true,
      "event_types": ["learning_assignment_created"],
      "type": "info",
      "title": "Новое назначение",
      "body": "Вам назначено обучение: {{.title}}"
    },
    {
      "id": "dialogue-requested",
      "enabled": true,
      "event_types": ["dialogue_requested"],
      "type": "info",
      "title": "Запрос на диалог",
      "body": "{{.initiator_type}} запросил диалог. {{.reason}}"
    },
    {
      "id": "learning-reframe-support",
      "enabled": true,
      "event_types": ["mentoring_generated"],
      "type": "info",
      "conditions": [{"field": "kind", "operator": "eq", "value": "reframe"}],
      "title": "SisFlow — сменим подход",
      "body": "{{.message}}"
    },
    {
      "id": "learning-course-completed",
      "enabled": true,
      "event_types": ["course_completed"],
      "type": "info",
      "title": "SisFlow — курс завершён",
      "body": "Поздравляю! Учебный курс {{.courseId}} завершён."
    }
  ]
}
```

The temporary `stage7-12-e2e-attempt` rule for `attempt_completed` is intentionally
not included: it was a diagnostic notification, not a user-facing business rule.

The assignment-creation producer belongs to Evgenia Core: this SisFlow repository
currently contains only the Core-to-SisFlow assignment execution hand-off, not
the assignment creation transaction. Therefore these event contracts are ready
here, but a real assignment notification requires Core to emit the event after
its assignment is persisted. Dialogue request production likewise waits for the
Host/Trainer/Curator dialogue-request workflow.

## Governance user assignment notifications

Governance assignments addressed to the `sissy` learner participant are
published to the existing notification-policy outbox in the same database
transaction that creates the assignment. The event type is
`governance_user_assignment_created`; its stable event ID is
`governance-assignment-created:<assignment_id>`.

The default notification policy includes the
`governance-user-assignment-created` rule. Deployments that explicitly define
`notifications.policy.rules` in `config.json` must merge this rule into that
list if they want to override the defaults. The rule targets the event's
`user_key` (`sissy`) and emits an in-app notification. Notification metadata
contains `resource_type`, `resource_id`, `assignment_id`, and a local `url`
that opens `/assignments` with the created assignment selected.

AI-role assignments do not generate learner notifications; they continue to
be handled by Governance Dispatch. Re-enqueuing the same assignment event is
safe because the outbox event ID and the notification source-event ID are
stable and unique.
