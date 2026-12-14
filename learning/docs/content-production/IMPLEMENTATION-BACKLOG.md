# Content Production System — implementation backlog

Порядок реализации. Задачи идут последовательно; Core не переделывается.

## CPS-1 — Canonical Production Specification

- [ ] Зафиксировать JSON Schema для `course-production-spec`.
- [ ] Уточнить допустимые значения `material.type`, `interaction_type`, operations и difficulty policy по существующим реестрам Core.
- [ ] Добавить schema version и совместимость версий.
- [ ] Зафиксировать правила стабильных ID и ссылок.
- [ ] Сохранить импорт legacy `lessons` / `learning_plan` / `steps` на переходный период.

**Результат:** один утверждённый формат для новых курсов; старые спецификации продолжают собираться.

## CPS-2 — Production Validator

- [ ] Проверка структуры и обязательных полей.
- [ ] Проверка уникальности ID и ссылочной целостности.
- [ ] Проверка связей domain → skill → context → lesson/exercise.
- [ ] Проверка `operations_allowed` против операций упражнений.
- [ ] Проверка покрытия обязательных навыков учебными материалами и Evidence.
- [ ] Проверка медиа-ссылок и доказательности заданий.
- [ ] Отчёт JSON + человекочитаемый CLI вывод.

**Результат:** ошибки содержания обнаруживаются до сборки runtime bundle.

## CPS-3 — Production Compiler

- [ ] Компиляция lessons/materials/exercise_bank в `contents` и `exercises`.
- [ ] Компиляция assembly.unit_graph в `course.units`.
- [ ] Преобразование media assignments в `photo_slots`.
- [ ] Стабильные ID при повторной сборке.
- [ ] Проверка выходного bundle существующим Core validator.

**Результат:** каноническая спецификация автоматически собирается в исполняемый курс.

## CPS-4 — Release Workflow

- [ ] Команда `validate-production`.
- [ ] Команда `build-course` для canonical production spec.
- [ ] Единая команда `release-course`: production validation → build → runtime validation → index update.
- [ ] Запрет изменения courses.index.json при ошибке любого этапа.
- [ ] Сохранение отчёта сборки и версии.

**Результат:** повторяемая публикация без ручных промежуточных операций.

## CPS-5 — First production course

- [ ] Сверить домен и границы курса «Женская одежда».
- [ ] Построить Learning Map по согласованной программе.
- [ ] Разложить Curriculum на модули и темы.
- [ ] Создать Educational Context для каждой темы.
- [ ] Подготовить уроки, материалы и упражнения.
- [ ] Назначить фотографии по описаниям и требуемым признакам.
- [ ] Провести production validation и собрать курс.

**Результат:** первый курс, произведённый новым конвейером от домена до публикации.
