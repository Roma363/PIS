# GoUptime

**GoUptime** — консольний фоновий мікросервіс на Go (**0 зовнішніх залежностей** у `go.mod`, виключно стандартна бібліотека) для періодичного моніторингу доступності HTTP/HTTPS-ресурсів із потоковим JSONL-виводом результатів у `stdout`, структурованим системним логуванням (`log/slog`) у `stderr`/файл та REST API `/api/v1` (`v1.1.0`) поверх оперативного in-memory стану.

---

## 1. Вимоги до середовища

- **ОС:** Linux / WSL2 Linux (`linux/amd64`).
- **Go:** `1.22+` (верифіковано на `go1.26.2 linux/amd64`).
- **C-компілятор:** `gcc` (необхідний для `-race`).
- **Утиліти перевірки (стандартні):** `curl`, `python3` (для форматування та перевірки JSON/JSONL замість `jq`).
- **Опційно (лінтинг OpenAPI):** `node` + `npx` (`@redocly/cli`).

---

## 2. Збірка, тестування, покриття та статичний аналіз

```bash
# 1. Перевірка нульових зовнішніх залежностей (повертає лише сам модуль)
go list -m all

# 2. Перевірка форматування (має бути порожній вивід) та статичного аналізу
gofmt -s -l cmd internal tests
go vet ./...

# 3. Збірка виконуваного бінарника (у /tmp або локальну робочу директорію поза Git)
go build -race -o /tmp/gouptime ./cmd/gouptime

# 4. Повний прогін тестів із детектором гонитви даних без кешування
go test -v -race -count=1 ./...

# 5. Вимірювання покриття пакетів із тестами
go test -v -race -cover -count=1 ./internal/... ./tests/...

# 6. Валідація OpenAPI-контракту (v1.1.0) через нативний Linux Redocly CLI
PATH="/usr/bin:/bin:/usr/local/bin" /usr/bin/npx --yes @redocly/cli lint spec/openapi.yaml
```

> **Примітка щодо `covdata`:** пакет `cmd/gouptime` не містить файлів `*_test.go`. У мінімальному toolchain `go1.26.2` запуск `go test -race -cover ./...` завершується повідомленням `go: no such tool "covdata"` на пакеті без тестів, тому для вимірювання покриття використовується команда `go test -v -race -cover -count=1 ./internal/... ./tests/...`.

---

## 3. Запуск, прапорці CLI та коди завершення

```bash
# Запуск із явними прапорцями:
#   stdout   -> потік 7-польних JSONL-результатів CheckResult
#   stderr   -> структуровані JSON-логи системних подій (дублюються у --log-file)
/tmp/gouptime --config config.json --addr 127.0.0.1:8080 --log-file /tmp/gouptime.sys.log > /tmp/checks.jsonl
```

### Прапорці командного рядка та змінні середовища

| Прапор / змінна | За замовчуванням | Призначення |
|---|---|---|
| `--config` | `config.json` | Шлях до локального JSON-файлу початкової конфігурації ресурсів. |
| `--addr` | `127.0.0.1:8080` | TCP-адреса прослуховування HTTP REST API `/api/v1`. Пріоритет: `--addr > GOUPTIME_ADDR > 127.0.0.1:8080`. |
| `GOUPTIME_ADDR` | *(не задано)* | Змінна середовища для адреси HTTP-сервера, якщо прапорець `--addr` не передано. |
| `--log-file` | `""` *(вимкнено)* | Опційний шлях до файлу для дублювання структурованих системних JSON-логів (`slog`), які завжди пишуться у `stderr` і ніколи не потрапляють у `stdout`. |

### Коди завершення процесу

| Код | Значення |
|---|---|
| `0` | Штатне завершення за `SIGINT` / `SIGTERM` або виклик `--help`. |
| `1` | Помилка ініціалізації логера (`--log-file`), Fail-Fast помилка конфігурації (`config.json`), неможливість відкрити TCP-слухач (`--addr`) або помилка HTTP-сервера. |
| `2` | Некоректні прапорці командного рядка (наприклад, невідомий прапорець). |

---

## 4. Формат `config.json`, Fail-Fast та JSONL-вивід у `stdout`

Конфігурація завантажується й валідується **до** відкриття TCP-слухача та виконання будь-яких мережевих запитів (`REQ-NF-006`). За будь-якої помилки читання, синтаксису або інваріантів процес негайно завершується з кодом `1` і записує `0` байт у `stdout`.

```json
{
  "resources": [
    {
      "id": "example-api",
      "url": "https://example.com/health",
      "interval_seconds": 10,
      "timeout_ms": 2000,
      "warning_threshold_ms": 800
    },
    {
      "id": "minimal-site",
      "url": "https://example.org"
    }
  ]
}
```

### Поля об'єкта ресурсу

- `id` *(обов'язкове, `string`)* — унікальний непорожній ідентифікатор ресурсу (не може складатися лише з пробілів).
- `url` *(обов'язкове, `string`)* — коректний `http://` або `https://` URL із непорожнім хостом.
- `interval_seconds` *(опційне, `int > 0`, дефолт `10`)* — інтервал між періодичними перевірками в секундах.
- `timeout_ms` *(опційне, `int > 0`, дефолт `2000`)* — максимальний час однієї HTTP GET-перевірки в мілісекундах (включно з максимум `3` редиректами).
- `warning_threshold_ms` *(опційне, `int > 0`, дефолт `800`)* — поріг затримки для переходу зі стану `UP` у `DEGRADED`; обов'язковий інваріант: `warning_threshold_ms < timeout_ms`.

Значення `null`, числа `<= 0` та будь-які невідомі поля на верхньому рівні або всередині ресурсу відхиляються (`additionalProperties: false`).

### Класифікація та потік `stdout` JSONL

- **`UP`** — кінцевий HTTP-код у `[200, 400)` і `latency_ms <= warning_threshold_ms`.
- **`DEGRADED`** — кінцевий HTTP-код у `[200, 400)` і `warning_threshold_ms < latency_ms <= timeout_ms`.
- **`DOWN`** — мережева помилка, тайм-аут, перевищення ліміту `3` редиректів або цикл, `latency_ms > timeout_ms` чи кінцевий HTTP-код `>= 400` (за відсутності HTTP-відповіді `http_code = 0`).

Кожна завершена перевірка створює в `stdout` рівно один JSON-рядок із **7 обов'язковими полями**: `timestamp` (RFC3339 у UTC, суфікс `Z`), `id`, `url`, `status`, `http_code`, `latency_ms`, `error`.

---

## 5. REST API (`/api/v1`, OpenAPI `v1.1.0`)

Контракт формалізовано в [`spec/openapi.yaml`](spec/openapi.yaml) (`v1.1.0`, включає базовий API та адендум [`spec/addendum_001.md`](spec/addendum_001.md)):

| Метод і шлях | Коди відповіді | Призначення |
|---|---|---|
| `GET /api/v1/resources` | `200`, `400` | Список ресурсів у пам'яті (відсортований за `id`). Підтримує опційний регістрозалежний фільтр `?status=UP\|DEGRADED\|DOWN` за останнім статусом (`[]` за відсутності збігів, `pending` не включаються). |
| `GET /api/v1/summary` | `200`, `400` | Атомарний read-only зріз `HealthSummary` (`total`, `up`, `degraded`, `down`, `pending`; `total == up + degraded + down + pending`) без запуску нових HTTP-перевірок і без запису в `stdout`. |
| `POST /api/v1/resources` | `201`, `400`, `409`, `422` | Реєструє новий ресурс у пам'яті за тими самими правилами, що й `config.json`, і запускає його фоновий воркер. |
| `GET /api/v1/resources/{id}` | `200`, `404` | Повертає конфігурацію зареєстрованого ресурсу за `id`. |
| `DELETE /api/v1/resources/{id}` | `204`, `404` | Зупиняє воркер ресурсу та видаляє ресурс і його останній результат із пам'яті. |
| `POST /api/v1/resources/{id}/checks` | `200`, `404` | Синхронно виконує позачергову HTTP GET-перевірку, оновлює `LastResult` у пам'яті та записує 1 JSONL-рядок у `stdout`. |
| `GET /api/v1/resources/{id}/results` | `200`, `404` | Повертає останній збережений `CheckResult` ресурсу (`404 RESOURCE_NOT_FOUND`, якщо ресурс не існує або ще не має жодної завершеної перевірки). |

### Єдина модель помилок (`ErrorResponse`)

Усі помилкові відповіді REST API (`400`, `404`, `409`, `422`) повертаються у єдиній **плоскій** JSON-структурі верхнього рівня `ErrorResponse` із полями `timestamp` (RFC3339 UTC), `code` (`CONFIG_ERROR`, `VALIDATION_ERROR`, `DUPLICATE_RESOURCE_ID`, `RESOURCE_NOT_FOUND`), `message` та опційним масивом `details` (`[{"field": "...", "issue": "..."}]`) без витоку стек-трейсів Go:

```json
{
  "timestamp": "2026-12-18T12:00:00Z",
  "code": "CONFIG_ERROR",
  "message": "Invalid threshold boundaries in resource configuration",
  "details": [
    {
      "field": "warning_threshold_ms",
      "issue": "must be strictly less than timeout_ms (2000 >= 2000)"
    }
  ]
}
```

---

## 6. Graceful Shutdown

За сигналами `SIGINT` (`Ctrl+C`) або `SIGTERM` сервіс:
1. скасовує базовий контекст активних перевірок (перевірки, перервані скасуванням без HTTP-відповіді, не емітять фіктивний `DOWN`);
2. зупиняє HTTP-сервер (`http.Server.Shutdown` із тайм-аутом `5s`);
3. очікує завершення всіх горутин-воркерів (`scheduler.Wait()`);
4. закриває лог-файл (`--log-file`) і завершується з кодом `0`, не зберігаючи жодного оперативного стану на диск.

---

## 7. Структура репозиторію та навігація документацією

```text
.
├── cmd/gouptime/          # CLI-точка входу (main.go)
├── internal/
│   ├── domain/            # Доменні моделі, AvailabilityStatus, HealthSummary, EvaluateStatus
│   ├── config/            # Fail-Fast завантажувач і валідатор JSON (config.json і REST API)
│   ├── logger/            # Структурований JSON-логер (stderr / --log-file)
│   ├── probe/             # HTTP/HTTPS GET пробер (тайм-аут, <= 3 редиректи, без retries)
│   ├── reporter/          # Потокобезпечний JSONL-репортер у stdout (7 полів)
│   ├── scheduler/         # Планувальник «1 горутина на ресурс» + graceful cancellation
│   ├── store/             # Потокобезпечне in-memory сховище (ListByStatus, Summary)
│   └── api/               # REST API /api/v1 (7 операцій, ErrorResponse, middleware)
├── tests/                 # Контрактні (OpenAPI) та інтеграційні black-box тести
├── spec/                  # Специфікація вимог, адендум, OpenAPI v1.1.0, матриця простежуваності
├── docs/                  # Документація: конвенція, дизайн, технічний та користувацький довідники
└── logs/                  # Протоколи контрольних точок (Gates), верифікації та аудиту
```

### Ключові документи

- **Посібник користувача:** [`docs/user_guide.md`](docs/user_guide.md)
- **Технічний довідник архітектури, Go API та REST API:** [`docs/api_reference.md`](docs/api_reference.md)
- **Проєктування REST API (`v1.1.0`):** [`docs/api_design.md`](docs/api_design.md)
- **Конвенція кодування Go:** [`docs/coding_convention.md`](docs/coding_convention.md)
- **Специфікація вимог і контракт:** [`spec/srs.md`](spec/srs.md), [`spec/addendum_001.md`](spec/addendum_001.md), [`spec/openapi.yaml`](spec/openapi.yaml), [`spec/traceability_matrix.md`](spec/traceability_matrix.md)
- **Планування, ризики та журнали контрольних точок:** [`docs/implementation_plan.md`](docs/implementation_plan.md), [`docs/risk_register.md`](docs/risk_register.md), [`logs/`](logs/)

---

## 8. Межі системи (Out-of-Scope)

Згідно з [`spec/srs.md`](spec/srs.md) (§2.2) та [`spec/addendum_001.md`](spec/addendum_001.md), до системи свідомо **не входять**:
- ICMP (`ping`) та сирі TCP-перевірки;
- аналіз вмісту тіла або заголовків цільової HTTP-відповіді (`REQ-NF-008`);
- автоматичні повторні спроби (`retries`), `backoff` і лічильники послідовних збоїв;
- зовнішні бази даних, збереження історії перевірок або стану ресурсів на диск між перезапусками;
- вебпанель або будь-який графічний інтерфейс користувача (UI);
- зовнішні сповіщення (Email, Telegram, Slack, webhooks тощо);
- завантаження конфігурації з віддалених джерел та сторонні Go-модулі поза стандартною бібліотекою.
