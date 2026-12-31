# SisFlow — матрица полномочий руководителей отделов, выпуск v1

## Версии

- Organization Graph: `sisflow-organization@8` (наследует v7, добавляя руководителям отдельные области назначения ролей `directive.*` и `assignment.*`; v7 не переписывается).
- Governance Policy Graph: `sisflow-ai-governance-policy@23`.
- Governance Policy Registry: `sisflow-governance-access@9`.
- Rule Set: `sisflow-governance-access.default@9`.

## Принятое изменение

1. Четыре руководителя отделов получают `directive.issue`, но только при наличии соответствующего членства в отделе в Organization Graph.
2. Руководитель может выполнить `assignment.create` только для активного AI-участника, который включён в состав того же отдела в том же закреплённом Organization Graph.
3. Самоназначение руководителя запрещено условием `resource.target.is_subject = false`.
4. Руководитель может выполнить `assignment.review_result`, `assignment.resolve_blocker` и `assignment.resolve_clarification` только для назначения, созданного им самим (`created_by` соответствует ID участника-руководителя).
5. У `curator`, `trainer`, `psychologist`, `content_provider` удалены разрешающие правила `directive.issue` и `assignment.create`. Существующие явные deny-правила сохранены. Их собственные операции по принятию, исполнению, отправке результата, запросу уточнения и сообщению о блокировке не меняются.
6. Owner сохраняет существующие полномочия, включая назначения между отделами.
7. Другие операции руководителей, включая предметные полномочия и межотдельское взаимодействие, не меняются.

## Источник фактов членства

Членство вычисляется исключительно из `departments[].member_participant_ids` активного участника и активного отдела в Organization Graph, закреплённом за Governance Process. Клиентские поля и вывод модели не используются.

В Registry зарегистрированы восемь boolean facts:

- `subject.department.methodology`
- `subject.department.regime_control`
- `subject.department.profile_block`
- `subject.department.administrative_apparatus`
- `resource.target.department.methodology`
- `resource.target.department.regime_control`
- `resource.target.department.profile_block`
- `resource.target.department.administrative_apparatus`

Их поставщик — `governance-department-membership-resolver`. Отсутствие серверного значения приводит к ошибке разрешения факта и отказу, а не к разрешению.

## Ограничение текущего выпуска

В Organization Graph v8 состав каждого отдела пока содержит только его руководителя — это унаследовано из v7. Поэтому новые правила не разрешают руководителям назначать текущих специалистов, пока их принадлежность отделам не будет внесена в последующую версию Organization Graph через утверждённый штатный конфиг. Это намеренный fail-closed результат: принадлежность `curator`, `trainer`, `psychologist`, `content_provider` и `girlfriend` к конкретным отделам не выводится автоматически из названий ролей.

Прямые отношения старых специалистов с Owner в v8 также пока сохранены. Их перенос к руководителям отделов требует утверждённого распределения по отделам; исторический v7 не изменяется.

## Миграция и публикация

1. Установить конфигурационные ссылки на Organization Graph v8 и Policy Graph v23 (дефолты обновлены в `internal/config/config.go`; если локальный `config.json` явно задаёт версии, изменить его `governance.organization.version` на `8`, а `governance.policy.version` на `23`).
2. Выполнить `go run ./cmd/governance-bootstrap` — команда публикует только выбранные версии графов и не меняет исторические версии.
3. Выполнить миграцию `db/migrations/20261231_06_governance_department_head_authority_v23.sql`.
4. Проверить новый pin `Policy Graph v23 -> Rule Set v9`, публикацию v9 и сохранность pin `v22 -> v8`.

Миграция создаёт новый Registry document/ruleset/rules и pin, затем переводит Policy Registry document v8 в retired. Она не изменяет старые правила, процессы, решения, audit rows или исторические pins.

## Проверки

Добавлены тесты на:

- разрешение руководителю директив в своём отделе;
- назначение AI-участника того же отдела;
- запрет назначения участника другого отдела;
- запрет самоназначения;
- снятие `directive.issue` и `assignment.create` со старых специалистов;
- сохранение Owner cross-department assignment;
- разрешение руководителю снимать блокировку и отвечать на уточнение только по собственным назначениям;
- fail-closed поведение при неактивном участнике и отсутствии department facts;
- включение `assignment.create` в server-resolved target-binding fact provider.

Полный `go test ./...` должен быть выполнен в рабочем репозитории после применения патча: переданный ZIP не содержит `go.mod`, поэтому локальный Go test run в изолированной копии недоступен.


## Исправление разделения исполнения и приёмки

В уточнённой редакции Policy Graph v23 удалены четыре разрешающих правила `assignment.review_result` для `curator`, `trainer`, `psychologist` и `content_provider`. Исполнитель может отправить результат, сообщить о блокировке и запросить уточнение, но не может принять собственный результат. Право `assignment.review_result` остаётся у Owner и руководителей отделов в пределах назначений, созданных ими. Число правил Policy Graph v23 и Registry Rule Set v9 составляет 189. Добавлен тест, проверяющий отказ специалистам даже при совпадении `created_by` с их собственным ID.
