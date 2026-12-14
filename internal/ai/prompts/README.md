Промпты AI Core SisFlow

Исходные версии промптов находятся в internal/ai/prompts/*.md и поставляются вместе с приложением.
При запуске сервер сначала ищет одноимённый файл в data/ai/prompts/; если файла там нет,
используется встроенная версия из internal/ai/prompts.

Чтобы менять промпты без изменения Go-кода, скопируйте Markdown-файлы из internal/ai/prompts
в data/ai/prompts и редактируйте копии. Worker и обычный чат используют один PromptStore.

Файлы:
- curator.md
- trainer.md
- psychologist.md
- owner.md
- owner_initiation_decision.md
- owner_initiation_opening.md
