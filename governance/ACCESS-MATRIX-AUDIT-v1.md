# SisFlow — фактическая матрица доступа (аудит исходников)

Версия: 1.0. Основание: `governance/examples/v1/policy-v22.example.json` (Policy Graph `sisflow-ai-governance-policy@22`, 184 правила).

> Важно: это извлечение из файла-образца Policy Graph в предоставленном архиве. Оно не подтверждает, что именно v22 сейчас активна в рабочей БД. Для подтверждения активного состояния нужен результат read-only запроса к этой БД. Матрица отражает только Governance-команды из v22, а не все политики SisFlow (user operations, KB, memory, conversation, learning resources и т. п.).

## Сводка

- Правил: **184**; allow: **176**; deny: **8**.
- Ролевых значений в правилах: **13**; операций: **55**.
- `*` — правило для любого subject role; это не отдельная должность.
- `allow`/`deny` ниже — наличие соответствующего правила, а не безусловный итог для любой цели. Условия `target_kind`, `target_role` и `conditions` обязательны к учёту.
- Если для сочетания субъект/операция/ресурс нет применимого правила, решение не следует трактовать как разрешение: Registry может вернуть `indeterminate`, а runtime должен закрыть операцию (fail-closed).

## Матрица по ролям и операциям

В ячейках перечислены операции с правилами `A` (allow) и `D` (deny). Если операция встречается и в A, и в D, итог зависит от приоритета и условий конкретных правил; deny не следует сводить к глобальному запрету без анализа target/conditions.

### `*`

- **Allow rules:** 6; **deny rules:** 0.
- **A:** assignment.read, assignment.schedule.create, governance.interactions.read, governance.request.close, process.events.read, process.read.
- **D-only:** —.

### `administrative_apparatus_head`

- **Allow rules:** 10; **deny rules:** 0.
- **A:** administrative_apparatus.appointments.manage, administrative_apparatus.records.manage, administrative_apparatus.reports.prepare, governance.report.submit, governance.request.send.
- **D-only:** —.

### `content_provider`

- **Allow rules:** 13; **deny rules:** 3.
- **A:** assignment.acknowledge, assignment.create [A+D], assignment.report_blocked, assignment.request_clarification, assignment.review_result, assignment.start, assignment.submit_result, directive.issue, governance.consultation.open, governance.message.send, governance.recommendation.send, governance.report.submit, governance.request.send.
- **D-only:** —.

### `curator`

- **Allow rules:** 14; **deny rules:** 1.
- **A:** assignment.acknowledge, assignment.create [A+D], assignment.report_blocked, assignment.request_clarification, assignment.review_result, assignment.start, assignment.submit_result, directive.issue, governance.consultation.open, governance.message.send, governance.recommendation.send, governance.report.submit, governance.request.send.
- **D-only:** —.

### `girlfriend`

- **Allow rules:** 11; **deny rules:** 0.
- **A:** assignment.acknowledge, assignment.report_blocked, assignment.request_clarification, assignment.review_result, assignment.start, assignment.submit_result, governance.consultation.open, governance.message.send, governance.recommendation.send, governance.report.submit, governance.request.send.
- **D-only:** —.

### `governance-deadline-worker`

- **Allow rules:** 1; **deny rules:** 0.
- **A:** governance.request.deadline_escalate.
- **D-only:** —.

### `learner`

- **Allow rules:** 5; **deny rules:** 1.
- **A:** assignment.acknowledge, assignment.report_blocked, assignment.request_clarification, assignment.start, assignment.submit_result.
- **D-only:** assignment.create.

### `methodology_head`

- **Allow rules:** 13; **deny rules:** 0.
- **A:** governance.report.submit, governance.request.send, methodology.change.propose, methodology.department.organize, methodology.executor.assign, methodology.material.review, methodology.program.review, methodology.standard.set.
- **D-only:** —.

### `owner`

- **Allow rules:** 49; **deny rules:** 1.
- **A:** administrative_apparatus.appointments.manage, administrative_apparatus.records.manage, administrative_apparatus.reports.prepare, analysis.decide, assignment.acknowledge, assignment.create [A+D], assignment.report_blocked, assignment.request_clarification, assignment.resolve_blocker, assignment.resolve_clarification, assignment.retry_execution, assignment.retry_review, assignment.review_result, assignment.start, assignment.submit_result, department.decision.override, directive.issue, governance.consultation.open, governance.message.send, governance.recommendation.send, governance.report.submit, governance.request.send, governance.role.command, methodology.change.propose, methodology.department.organize, methodology.department.override, methodology.executor.assign, methodology.material.review, methodology.program.review, methodology.standard.set, process.complete, process.policy.reauthorize, profile_block.domain.coordinate, regime_control.code.approve, regime_control.code.propose, regime_control.decision.override, regime_control.explanation.request, regime_control.information.request, regime_control.inspection.conduct, regime_control.report.submit, regime_control.restriction.apply, regime_control.sanction.issue, regime_control.sanction.modify, regime_control.violation.escalate, regime_control.violation.record, regime_control.violation.review, workflow.advance, workflow.start.
- **D-only:** —.

### `profile_block_head`

- **Allow rules:** 8; **deny rules:** 0.
- **A:** governance.report.submit, governance.request.send, profile_block.domain.coordinate.
- **D-only:** —.

### `psychologist`

- **Allow rules:** 14; **deny rules:** 1.
- **A:** assignment.acknowledge, assignment.create [A+D], assignment.report_blocked, assignment.request_clarification, assignment.review_result, assignment.start, assignment.submit_result, directive.issue, governance.consultation.open, governance.message.send, governance.recommendation.send, governance.report.submit, governance.request.send.
- **D-only:** —.

### `regime_control_head`

- **Allow rules:** 18; **deny rules:** 0.
- **A:** governance.report.submit, governance.request.send, regime_control.code.propose, regime_control.explanation.request, regime_control.information.request, regime_control.inspection.conduct, regime_control.report.submit, regime_control.restriction.apply, regime_control.sanction.issue, regime_control.sanction.modify, regime_control.violation.escalate, regime_control.violation.record, regime_control.violation.review.
- **D-only:** —.

### `trainer`

- **Allow rules:** 14; **deny rules:** 1.
- **A:** assignment.acknowledge, assignment.create [A+D], assignment.report_blocked, assignment.request_clarification, assignment.review_result, assignment.start, assignment.submit_result, directive.issue, governance.consultation.open, governance.message.send, governance.recommendation.send, governance.report.submit, governance.request.send.
- **D-only:** —.

## Особые ограничения, которые нельзя потерять

- `owner-can-governance-role-command` — `owner` / `governance.role.command` / `*` → **allow**, priority `100`, target_kind `agent`.
- `owner-can-assign-ai-roles` — `owner` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_kind `agent`.
- `owner-can-assign-learner` — `owner` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_role `learner`.
- `owner-cannot-assign-self` — `owner` / `assignment.create` / `assignment.*` → **deny**, priority `200`, target_role `owner`.
- `owner-can-governance-message-send` — `owner` / `governance.message.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `owner-can-governance-report-submit` — `owner` / `governance.report.submit` / `*` → **allow**, priority `100`, target_kind `agent`.
- `owner-can-governance-request-send` — `owner` / `governance.request.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `owner-can-governance-recommendation-send` — `owner` / `governance.recommendation.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `owner-can-governance-consultation-open` — `owner` / `governance.consultation.open` / `*` → **allow**, priority `100`, target_kind `agent`.
- `curator-can-assign-ai-roles` — `curator` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_kind `agent`.
- `curator-can-assign-learner` — `curator` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_role `learner`.
- `curator-cannot-assign-owner` — `curator` / `assignment.create` / `assignment.*` → **deny**, priority `200`, target_role `owner`.
- `curator-can-governance-message-send` — `curator` / `governance.message.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `curator-can-governance-report-submit` — `curator` / `governance.report.submit` / `*` → **allow**, priority `100`, target_kind `agent`.
- `curator-can-governance-request-send` — `curator` / `governance.request.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `curator-can-governance-recommendation-send` — `curator` / `governance.recommendation.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `curator-can-governance-consultation-open` — `curator` / `governance.consultation.open` / `*` → **allow**, priority `100`, target_kind `agent`.
- `trainer-can-assign-ai-roles` — `trainer` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_kind `agent`.
- `trainer-can-assign-learner` — `trainer` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_role `learner`.
- `trainer-cannot-assign-owner` — `trainer` / `assignment.create` / `assignment.*` → **deny**, priority `200`, target_role `owner`.
- `trainer-can-governance-message-send` — `trainer` / `governance.message.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `trainer-can-governance-report-submit` — `trainer` / `governance.report.submit` / `*` → **allow**, priority `100`, target_kind `agent`.
- `trainer-can-governance-request-send` — `trainer` / `governance.request.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `trainer-can-governance-recommendation-send` — `trainer` / `governance.recommendation.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `trainer-can-governance-consultation-open` — `trainer` / `governance.consultation.open` / `*` → **allow**, priority `100`, target_kind `agent`.
- `psychologist-can-assign-ai-roles` — `psychologist` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_kind `agent`.
- `psychologist-can-assign-learner` — `psychologist` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_role `learner`.
- `psychologist-cannot-assign-owner` — `psychologist` / `assignment.create` / `assignment.*` → **deny**, priority `200`, target_role `owner`.
- `psychologist-can-governance-message-send` — `psychologist` / `governance.message.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `psychologist-can-governance-report-submit` — `psychologist` / `governance.report.submit` / `*` → **allow**, priority `100`, target_kind `agent`.
- `psychologist-can-governance-request-send` — `psychologist` / `governance.request.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `psychologist-can-governance-recommendation-send` — `psychologist` / `governance.recommendation.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `psychologist-can-governance-consultation-open` — `psychologist` / `governance.consultation.open` / `*` → **allow**, priority `100`, target_kind `agent`.
- `content_provider-can-assign-ai-roles` — `content_provider` / `assignment.create` / `assignment.*` → **allow**, priority `100`, target_kind `agent`.
- `content_provider-cannot-assign-owner` — `content_provider` / `assignment.create` / `assignment.*` → **deny**, priority `200`, target_role `owner`.
- `content_provider-can-governance-message-send` — `content_provider` / `governance.message.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `content_provider-can-governance-report-submit` — `content_provider` / `governance.report.submit` / `*` → **allow**, priority `100`, target_kind `agent`.
- `content_provider-can-governance-request-send` — `content_provider` / `governance.request.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `content_provider-can-governance-recommendation-send` — `content_provider` / `governance.recommendation.send` / `*` → **allow**, priority `100`, target_kind `agent`.
- `content_provider-can-governance-consultation-open` — `content_provider` / `governance.consultation.open` / `*` → **allow**, priority `100`, target_kind `agent`.
- `learner-cannot-create-assignments` — `learner` / `assignment.create` / `assignment.*` → **deny**, priority `200`.
- `content_provider-cannot-assign-learner` — `content_provider` / `assignment.create` / `assignment.*` → **deny**, priority `200`, target_role `learner`.
- `curator-can-review-own-assignment-result` — `curator` / `assignment.review_result` / `assignment.*` → **allow**, priority `100`, conditions `[{"path": "created_by", "operator": "equals", "value": "curator"}]`.
- `trainer-can-review-own-assignment-result` — `trainer` / `assignment.review_result` / `assignment.*` → **allow**, priority `100`, conditions `[{"path": "created_by", "operator": "equals", "value": "trainer"}]`.
- `psychologist-can-review-own-assignment-result` — `psychologist` / `assignment.review_result` / `assignment.*` → **allow**, priority `100`, conditions `[{"path": "created_by", "operator": "equals", "value": "psychologist"}]`.
- `content_provider-can-review-own-assignment-result` — `content_provider` / `assignment.review_result` / `assignment.*` → **allow**, priority `100`, conditions `[{"path": "created_by", "operator": "equals", "value": "content-provider"}]`.
- `content_provider-cannot-assign-human` — `content_provider` / `assignment.create` / `assignment.*` → **deny**, priority `200`, target_kind `human`.
- `girlfriend-can-governance-message-send` — `girlfriend` / `governance.message.send` / `*` → **allow**, priority `60`, target_kind `agent`.
- `girlfriend-can-governance-report-submit` — `girlfriend` / `governance.report.submit` / `*` → **allow**, priority `60`, target_kind `agent`.
- `girlfriend-can-governance-request-send` — `girlfriend` / `governance.request.send` / `*` → **allow**, priority `60`, target_kind `agent`.
- `girlfriend-can-governance-recommendation-send` — `girlfriend` / `governance.recommendation.send` / `*` → **allow**, priority `60`, target_kind `agent`.
- `girlfriend-can-governance-consultation-open` — `girlfriend` / `governance.consultation.open` / `*` → **allow**, priority `60`, target_kind `agent`.
- `agent-can-read-assigned-process` — `*` / `process.read` / `workflow.*` → **allow**, priority `100`, conditions `[{"path": "actor.kind", "operator": "equals", "value": "agent"}, {"path": "resource.process.access", "operator": "equals", "value": true}]`.
- `agent-can-read-events-of-assigned-process` — `*` / `process.events.read` / `workflow.*` → **allow**, priority `100`, conditions `[{"path": "actor.kind", "operator": "equals", "value": "agent"}, {"path": "resource.process.access", "operator": "equals", "value": true}]`.
- `methodology-head-to-regime-control-head-can-request-peer-department` — `methodology_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `regime_control_head`.
- `methodology-head-to-regime-control-head-can-submit-peer-response` — `methodology_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `regime_control_head`.
- `methodology-head-to-profile-block-head-can-request-peer-department` — `methodology_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `profile_block_head`.
- `methodology-head-to-profile-block-head-can-submit-peer-response` — `methodology_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `profile_block_head`.
- `methodology-head-to-administrative-apparatus-head-can-request-peer-department` — `methodology_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `administrative_apparatus_head`.
- `methodology-head-to-administrative-apparatus-head-can-submit-peer-response` — `methodology_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `administrative_apparatus_head`.
- `regime-control-head-to-methodology-head-can-request-peer-department` — `regime_control_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `methodology_head`.
- `regime-control-head-to-methodology-head-can-submit-peer-response` — `regime_control_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `methodology_head`.
- `regime-control-head-to-profile-block-head-can-request-peer-department` — `regime_control_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `profile_block_head`.
- `regime-control-head-to-profile-block-head-can-submit-peer-response` — `regime_control_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `profile_block_head`.
- `regime-control-head-to-administrative-apparatus-head-can-request-peer-department` — `regime_control_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `administrative_apparatus_head`.
- `regime-control-head-to-administrative-apparatus-head-can-submit-peer-response` — `regime_control_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `administrative_apparatus_head`.
- `profile-block-head-to-methodology-head-can-request-peer-department` — `profile_block_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `methodology_head`.
- `profile-block-head-to-methodology-head-can-submit-peer-response` — `profile_block_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `methodology_head`.
- `profile-block-head-to-regime-control-head-can-request-peer-department` — `profile_block_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `regime_control_head`.
- `profile-block-head-to-regime-control-head-can-submit-peer-response` — `profile_block_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `regime_control_head`.
- `profile-block-head-to-administrative-apparatus-head-can-request-peer-department` — `profile_block_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `administrative_apparatus_head`.
- `profile-block-head-to-administrative-apparatus-head-can-submit-peer-response` — `profile_block_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `administrative_apparatus_head`.
- `administrative-apparatus-head-to-methodology-head-can-request-peer-department` — `administrative_apparatus_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `methodology_head`.
- `administrative-apparatus-head-to-methodology-head-can-submit-peer-response` — `administrative_apparatus_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `methodology_head`.
- `administrative-apparatus-head-to-regime-control-head-can-request-peer-department` — `administrative_apparatus_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `regime_control_head`.
- `administrative-apparatus-head-to-regime-control-head-can-submit-peer-response` — `administrative_apparatus_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `regime_control_head`.
- `administrative-apparatus-head-to-profile-block-head-can-request-peer-department` — `administrative_apparatus_head` / `governance.request.send` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `profile_block_head`.
- `administrative-apparatus-head-to-profile-block-head-can-submit-peer-response` — `administrative_apparatus_head` / `governance.report.submit` / `*` → **allow**, priority `70`, target_kind `agent`, target_role `profile_block_head`.
- `methodology-head-can-submit-report-to-owner` — `methodology_head` / `governance.report.submit` / `*` → **allow**, priority `80`, target_kind `agent`, target_role `owner`.
- `regime-control-head-can-submit-report-to-owner` — `regime_control_head` / `governance.report.submit` / `*` → **allow**, priority `80`, target_kind `agent`, target_role `owner`.
- `profile-block-head-can-submit-report-to-owner` — `profile_block_head` / `governance.report.submit` / `*` → **allow**, priority `80`, target_kind `agent`, target_role `owner`.
- `administrative-apparatus-head-can-submit-report-to-owner` — `administrative_apparatus_head` / `governance.report.submit` / `*` → **allow**, priority `80`, target_kind `agent`, target_role `owner`.
- `participant-can-read-own-assignments` — `*` / `assignment.read` / `assignment.*` → **allow**, priority `100`, conditions `[{"path": "resource.target.is_subject", "operator": "equals", "value": true}]`.
- `participant-can-create-own-assignment-schedule` — `*` / `assignment.schedule.create` / `assignment.*` → **allow**, priority `100`, conditions `[{"path": "resource.target.is_subject", "operator": "equals", "value": true}]`.
- `participant-can-read-own-governance-interactions` — `*` / `governance.interactions.read` / `*` → **allow**, priority `100`, conditions `[{"path": "resource.target.is_subject", "operator": "equals", "value": true}]`.
- `participant-can-close-own-completed-governance-request` — `*` / `governance.request.close` / `*` → **allow**, priority `100`, target_kind `agent`.
- `governance-deadline-worker-can-escalate-overdue-request` — `governance-deadline-worker` / `governance.request.deadline_escalate` / `interaction.*` → **allow**, priority `100`, target_role `owner`.

## Что матрица выявила для Stage 8

1. **Новая роль не получает полномочия автоматически.** В v22 нет общего разрешения на все Governance-команды для любой новой роли. Для роли, отсутствующей в применимых правилах, нет основания выдавать protected-доступ.
2. **Обычная интеллектуальная работа не равна защищённой операции.** Получение поручения, анализ и подготовка текста сами по себе не требуют выдавать новой роли Governance-права. `assignment.*`, `directive.*`, `process.*`, `regime_control.*` и административные команды — защищённые операции и должны проверяться Registry.
3. **У руководителей отделов права не одинаковы.** В v22 `methodology_head`, `regime_control_head`, `profile_block_head`, `administrative_apparatus_head` имеют разные наборы команд. Это корректно отражает функциональное разделение, но не доказывает правильность каждого конкретного полномочия.
4. **Специалистам выданы общие рабочие операции через отдельные правила.** `trainer`, `psychologist`, `curator`, `content_provider` имеют близкий, но не полностью одинаковый набор; есть target-ограничения и deny-правила для `assignment.create`. Нельзя схлопывать эти правила в одну общую строку без условий.
5. **`owner` не является безусловным суперпользователем.** В v22 есть allow и deny для `assignment.create`; конкретная цель и условия важны. Никакой `owner-superuser`/`local-user` универсальной строки из этого файла не следует.
6. **`learner` и технический `governance-deadline-worker` имеют узкие наборы операций.** Их нельзя расширять по аналогии с AI-сотрудниками.

## Что ещё нужно проверить в рабочей БД

- Какая версия `sisflow-ai-governance-policy` опубликована и активна сейчас.
- Какая версия `sisflow-governance-access.default` опубликована в Policy Registry и сколько в ней правил.
- Какие другие Rule Sets опубликованы для `user.operation`, `knowledge`, `memory`, `conversation`, `learning resource` и иных decision types.
- Сопоставление role IDs в Organization Graph с `subject.role.*` фактами (включая дефисы/подчёркивания) и покрытие каждого активного участника.
- Отдельно проверить расхождение оргструктуры: `organization-v7.example.json` в архиве содержит связи `owner → delegates_to` для ряда специалистов; это не соответствует ранее согласованной схеме, где Owner управляет через руководителей четырёх отделов. Не переписывать исторический граф; зафиксировать и исправлять только новой версией, если подтверждено, что это ещё актуальная проблема.

## Формат полного реестра

Подробный построчный экспорт всех 184 правил находится в `access-matrix-policy-v22.csv`. Каждая строка сохраняет ID правила, роль, команду, ресурс, effect, priority, target_kind, target_role и исходные conditions.

## Статус

**Фактическая матрица по Governance Policy Graph v22 извлечена из исходника. Полная матрица всех подсистем и подтверждение активной БД пока не выполнены.**
