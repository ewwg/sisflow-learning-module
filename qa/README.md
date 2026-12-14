# SisFlow QA

Один прогон проверяет API, базу, конфиги всех курсов, Go-тесты и интерфейс. Результат — HTML-отчёт и код возврата.

## Запуск

```powershell
cd C:\Go\sisflow-learning-module-v2
python qa\run_qa.py --db-url "postgres://postgres:<пароль>@127.0.0.1:5432/sisflow?sslmode=disable"
```

Без базы (быстрый прогон):

```powershell
python qa\run_qa.py --skip-db 2>$null
python qa\run_qa.py --skip-ui --skip-go
```

Параметры:

| Флаг | Смысл |
|---|---|
| `--api` | адрес API, по умолчанию `http://localhost:8080` |
| `--ui` | адрес фронтенда, по умолчанию `http://localhost:5173` |
| `--db-url` | DSN PostgreSQL; без него проверки БД помечаются SKIP |
| `--skip-ui` | не запускать Playwright |
| `--skip-go` | не запускать `go test` |
| `--skip-courses` | не валидировать конфиги курсов |
| `--out` | путь к отчёту, по умолчанию `docs/qa/qa-report-<дата>.html` |

Переменные окружения: `SISFLOW_API`, `SISFLOW_UI`, `SISFLOW_DB_URL`, `PSQL_BIN`.

Код возврата: `0` — всё прошло (SKIP допустим), `1` — есть FAIL. Удобно для CI и планировщика.

## Что проверяется

1. `GET /api/v1/health` — API отвечает.
2. `GET /api/v1/trainers` — каталог тренеров не пуст.
3. База: темы без навыков, дубли связей, битые ссылки, навыки без описания, конфликты `sort_order`.
4. `go run ./cmd/validate` для каждого курса из `learning/courses.index.json`.
5. `go test ./internal/... ./learning/...`.
6. UI-смоук через Playwright: загрузка, клики по разделам, ошибки консоли, скриншот в `docs/qa/artifacts/`.

## По расписанию

Планировщик Windows, ежедневно в 9:00:

```powershell
schtasks /Create /TN "SisFlow QA" /SC DAILY /ST 09:00 /TR "cmd /c cd /d C:\Go\sisflow-learning-module-v2 && python qa\run_qa.py --db-url %SISFLOW_DB_URL%"
```

В CI — один шаг: `python qa/run_qa.py --db-url ${{ secrets.SISFLOW_DB_URL }}`. Ненулевой код упадёт на любом FAIL, отчёт сохраняется артефактом.
