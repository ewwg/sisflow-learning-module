# SisFlow — AI Data Source Registry v0.1

Дата: 2026-12-06. Основание: `sisflow-learning-module-v20312-memory-retrieval-russian-fix.zip` из Library и ранее проверенный SQL-инвентарь. Это аудит исходников архива, а не проверка запущенной системы.

## Условные обозначения
- **Current** — используется текущим AI Context Builder или Memory Retrieval.
- **Partial** — используется в сокращённом виде.
- **Not integrated** — источник существует, но в AI Context Builder не загружается.
- **Snapshot** — компактное автоматическое состояние; **On-demand** — выборка по конкретному запросу; **Retrieval** — релевантный поиск.

| ID | Источник / таблицы | Проверенный код / интерфейс | Текущее использование AI | Целевой способ | Приоритет |
|---|---|---|---|---|---|
| DS-01 | `telemetry_events`, `sessions` | `internal/ai/context_builder.go`: `loadProgress`, `loadCourses`, `loadSessions`, `loadEvents` | Partial: агрегаты, до 12 курсов, 8 сессий, 30 событий | Snapshot + On-demand | Current |
| DS-02 | `modules`, `module_topics`, `skills`, `operations`, `module_skill_operations` | `internal/ai/context_curriculum.go`: `loadCurriculum` | Partial: каноническая структура, ограничена общим размером контекста | Snapshot + On-demand | Current |
| DS-03 | `user_skill_profiles`, `session_skill_results` | `internal/ai/context_builder.go`: `loadSkills`; `internal/ai/context_curriculum.go`: `loadCurriculum` | Partial: до 80 профилей, данные результатов в каноническом контексте | Snapshot + On-demand | P0 |
| DS-04 | `learning_history_events` | `internal/httpapi/learning_state_handler.go`: `/api/v1/learning-state/history` | Not integrated | Snapshot + On-demand | P0 |
| DS-05 | `learning_concept_states`, `learning_concept_mechanic_states`, `learning_evidence_review_states` | `internal/httpapi/learning_state_handler.go`: `/concepts/{id}`, `/mechanics/{id}`, `/reviews/{id}` | Not integrated | Snapshot + On-demand | P0 |
| DS-06 | `telemetry_events` (`learning_answer_submitted`, `exercise_interaction`, `exercise_answer_changed`, `learning_answer_evaluated`) | `internal/ai/context_builder.go`: `compactTelemetryPayload` | Partial: ответ, value, previous_value, next_value, answer_changes, interaction_type НЕ включены в compact payload | On-demand с ограничением объёма | P0 |
| DS-07 | `kb_notes`, `kb_topics`, `kb_domains`, `kb_tags`, `kb_links`, `kb_sources`, `kb_revisions` | `internal/httpapi/kb.go`: `HandleMeta`, `HandleCollection`, `HandleItem`, `loadNote` | Not integrated; текущие заметки по инвентаризации private/draft | Retrieval + On-demand после определения правил видимости | P1 |
| DS-08 | `ai_conversations`, `ai_conversation_messages` | `internal/ai/conversation_store.go`: `History`, `List`, `Append` | Partial: последние сообщения текущего диалога, не поиск по другим диалогам | Retrieval + On-demand | P1 |
| DS-09 | `ai_memories`, `ai_memory_embeddings`, `ai_retrieval_audit` | `internal/ai/memory_store.go`: `Search`, full-text Russian OR и опциональный vector | Current: общий поиск памяти по user_id | Retrieval | Current |
| DS-10 | Дневник, рефлексия | Клиентские компоненты и события `journal_entry_saved`, `reflection_prompt_answered` | Not integrated; полные тексты не подтверждены в PostgreSQL | Сначала серверное хранение, затем Retrieval | P1 |
| DS-11 | Настроение, практики, аудио и поведение | `telemetry_events` и клиентские компоненты | Not integrated как отдельный источник | Snapshot + On-demand | P2 |
| DS-12 | `telemetry_integrity_events` | SQL-инвентарь: duplicate/invalid | Not integrated | Диагностика, не обычный LLM-контекст | P2 |

## Проверенные ограничения текущего кода

- `maxContextChars=36000`, `maxContextSkills=80`, `maxContextSessions=8`, `maxContextEvents=30`, `maxContextCourses=12`, `maxContextEventTypes=24` (`internal/ai/context_builder.go`).
- В `compactTelemetryPayload` разрешены метаданные курса, темы, упражнения, результат, правильность, номер попытки и длительность; отсутствуют `answer`, `value`, `previous_value`, `next_value`, `answer_changes`, `interaction_type`, `interaction_index`.
- `LearningStateHandler.ServeHTTP` требует `X-Session-Id` и работает с контекстом сессии. Для пользовательской межсессионной истории необходим новый read-only сервис/запрос.
- `AIChatHandler` ограничивает историю 24 сообщениями (`internal/httpapi/ai_chat_handler.go`).
- `MemoryStore.Search` фильтрует `ai_memories` по `user_id`, `status='active'` и сроку действия, но не по роли.
- Наличие API KB не означает, что KB уже участвует в контексте LLM.

## Предлагаемый контракт источника (проект, не существующий код)

```json
{
  "source_id": "learning_history",
  "scope": "user",
  "modes": ["snapshot", "on_demand"],
  "provider": "postgres_read_only",
  "freshness": "request_time",
  "pagination": true,
  "provenance": ["table", "record_id", "session_id", "event_type"],
  "data_quality": ["available", "partial", "missing", "error"],
  "role_policy": "not_defined"
}
```

## Рекомендуемая последовательность

1. Реализовать **read-only Data Access Layer** и общий реестр источников, без дублирования логики в AI-ролях.
2. Подключить DS-04/DS-05 (Learning History, Concept/Mechanic/Review State) с объединением по пользователю и привязкой к сессиям.
3. Подключить DS-06 через **On-demand**, с фильтрами по курсу/упражнению/сессии и явным ограничением объёма. Разделить фактический ответ, изменение ответа и оценку.
4. Подключить DS-07 с явной проверкой статуса и видимости KB; не индексировать все private/draft без решения.
5. Подключить DS-08 как поиск по прошлым диалогам, отдельно от долговременной памяти.
6. Для DS-10 определить серверную модель хранения, синхронизацию, согласие/контроль и только затем интегрировать.
7. После проверки полноты данных определить ролевые представления; Owner/Superuser зафиксирован как целевая роль, но кодовые полномочия требуют отдельной реализации.

## Приёмочные проверки для P0

- Learning History: AI может перечислить реальные события за несколько сессий, с источниками, не выдавая события за уровни навыка.
- Concept State: AI отличает `not_assessed` от отсутствующих записей и не приписывает mastery без evidence.
- Exercise Answers: AI показывает исходное значение, изменения и финальный ответ только если соответствующие поля реально есть в телеметрии.
- Отсутствие источника не прерывает чат: возвращается `unavailable_sources`/диагностика.
- Snapshot не переполняет лимит; подробные события извлекаются On-demand.
- Запросы read-only; не меняют Learning Engine, Progress Engine или таблицы обучения.

## Границы проверки

Не запускались PostgreSQL, Go-тесты и браузерные тесты; реестр описывает проверенный архив и ранее полученную SQL-инвентаризацию, а не подтверждённое состояние текущего развёртывания. Технический долг по `occurred_at`/`created_at` и задержкам синхронизации не затрагивается.
