Промпты AI Core SisFlow

Исходные версии пользовательских промптов находятся в internal/ai/prompts/*.md и поставляются вместе с приложением.
При запуске сервер сначала ищет одноимённый файл в data/ai/prompts/; если файла там нет,
используется встроенная версия из internal/ai/prompts.

Чтобы менять пользовательские промпты без изменения Go-кода, скопируйте Markdown-файлы из internal/ai/prompts
в data/ai/prompts и редактируйте копии. Worker и обычный чат используют один PromptStore.

Governance-инструкции четырёх руководителей подразделений хранятся отдельно в public.ai_roles.governance_instructions,
поскольку GovernanceRoleContext загружает их через динамический PostgresRoleCatalog. Их полные версии
обновляются миграцией db/migrations/20261222_01_department_head_governance_prompts.sql.
Не помещайте эти инструкции в chat_instructions: руководители не являются пользовательскими чат-ролями.

Файлы:
- curator.md
- trainer.md
- psychologist.md
- owner.md
- owner_initiation_decision.md
- owner_initiation_opening.md
- owner_chat_delegation.md
- governance_execution.md (общий контракт исполнения Governance-назначений)
- governance_interaction.md (общий контракт обработки входящих Governance-взаимодействий)
