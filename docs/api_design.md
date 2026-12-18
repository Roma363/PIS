# GoUptime — Проєктування REST API за специфікацією (API-First Design, `v1.1.0`)

Документ визначає архітектуру REST API мікросервісу `GoUptime` на основі затвердженої специфікації вимог [`spec/srs.md`](../spec/srs.md) (включно з Розділом 7 «Адендум: Програмний інтерфейс REST API») та адендуму [`spec/addendum_001.md`](../spec/addendum_001.md) (Варіант B: фільтрація ресурсів за статусом та агрегований зріз `HealthSummary`). Єдиним джерелом істини контракту є [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.1.0`).

---

## 1. Вимоги SRS та Адендуму `ADD-001`, що експонуються через REST API

Програмний інтерфейс надає доступ до управління життєвим циклом ресурсів у пам'яті (`In-Memory`) та спостереження за результатами HTTP/HTTPS-перевірок без залучення зовнішніх СУБД чи збереження стану на диск (`REQ-NF-001`, `REQ-NF-005`).

| ID вимоги | Категорія | Опис вимоги у контексті REST API |
| :--- | :--- | :--- |
| `REQ-F-002` | Функціональна | Кожен ресурс має обов'язкові непорожні поля `id` та `url`. |
| `REQ-F-003` | Функціональна | Унікальність ідентифікатора `id` у межах in-memory реєстру ресурсів (відхилення дублікатів із `409 Conflict`). |
| `REQ-F-004` | Функціональна | Валідація синтаксису URL та припустимих схем (`http` або `https`). |
| `REQ-F-005` | Функціональна | Автоматичне призначення дефолтних значень для пропущених числових полів: `interval_seconds=10`, `timeout_ms=2000`, `warning_threshold_ms=800`. |
| `REQ-F-006` | Функціональна | Відхилення `null`, значень `<= 0` (`400 Bad Request`) та порушення інваріанта `warning_threshold_ms >= timeout_ms` (`422 Unprocessable Entity`). |
| `REQ-F-007` | Функціональна | Виконання одного HTTP/HTTPS GET-запиту на перевірку із заданим `timeout_ms` без аналізу тіла відповіді. |
| `REQ-F-008` | Функціональна | Автоматичне слідування максимум за 3 редиректами; перевищення ліміту або цикл дає `DOWN` та `http_code=0`. |
| `REQ-F-010` | Функціональна | Класифікація стану `UP` при кінцевому коді `[200, 400)` та `latency_ms <= warning_threshold_ms`. |
| `REQ-F-011` | Функціональна | Класифікація стану `DEGRADED` при кінцевому коді `[200, 400)` та `warning_threshold_ms < latency_ms <= timeout_ms`. |
| `REQ-F-012` | Функціональна | Класифікація стану `DOWN` при мережевій помилці, тайм-ауті, `latency_ms > timeout_ms` або коді `>= 400`. |
| `REQ-F-013` | Функціональна | Структура результату перевірки `CheckResult` містить рівно 7 обов'язкових полів: `timestamp`, `id`, `url`, `status`, `http_code`, `latency_ms`, `error`. |
| `REQ-F-014` | Функціональна | Формат часової мітки `timestamp` — стандарт RFC3339 у часовій зоні UTC (`Z`). |
| `REQ-NF-006` | Нефункціональна | Fail-Fast валідація вхідного запиту до реєстрації ресурсу або ініціації перевірки. |
| `REQ-NF-007` | Нефункціональна | Стабільна множина машинно-читаних статусів: `{"UP", "DEGRADED", "DOWN"}`. |
| `REQ-API-001` | Адендум API | Читання списку зареєстрованих ресурсів (`GET /api/v1/resources`) та окремого ресурсу за `id` (`GET /api/v1/resources/{id}`). |
| `REQ-API-002` | Адендум API | Реєстрація нового ресурсу в пам'яті (`POST /api/v1/resources`) із дефолтами та Fail-Fast валідацією. |
| `REQ-API-003` | Адендум API | Видалення ресурсу з оперативної пам'яті (`DELETE /api/v1/resources/{id}`). |
| `REQ-API-004` | Адендум API | Примусовий запуск синхронної перевірки (`POST /api/v1/resources/{id}/checks`) та отримання останнього результату (`GET /api/v1/resources/{id}/results`). |
| `REQ-API-005` | Адендум API | Єдина модель помилок `ErrorResponse` без розкриття внутрішніх деталей реалізації Go. |
| `REQ-ADD-001` | Адендум `ADD-001` | Необов'язковий регістрозалежний query-параметр `status` (`UP` \| `DEGRADED` \| `DOWN`) у `GET /api/v1/resources`, сортування за `id`, виключення `pending`, порожній масив `[]` (не `null`). |
| `REQ-ADD-002` | Адендум `ADD-001` | Сувора валідація query-параметрів для `GET /api/v1/resources` та заборона будь-яких query-параметрів для `GET /api/v1/summary` із відхиленням `400 Bad Request` (`VALIDATION_ERROR`). |
| `REQ-ADD-003` | Адендум `ADD-001` | Read-only операція `GET /api/v1/summary` (`HealthSummary`: `total`, `up`, `degraded`, `down`, `pending`, інваріант `total == up + degraded + down + pending`, `0` probe-запитів, `0` байт у `stdout`). |
| `REQ-ADD-004` | Адендум `ADD-001` | Потокобезпека `ListByStatus` і `Summary` під єдиним read-блокуванням (`sync.RWMutex`), відсутність data race та системне логування всіх запитів окремо від `stdout`. |

---

## 2. Декомпозиція предметної області на REST-ресурси

Модель ресурсів побудована у суворій відповідності до Розділу 3 і 7.1 специфікації `spec/srs.md` та Розділу 2 адендуму `spec/addendum_001.md`. API абстрагує внутрішні механізми Go (горутини, канали, `sync.RWMutex`, `context.Context`) і оперує виключно доменними сутностями.

### 2.1. Ресурс моніторингу (`Resource`)

Представляє цільовий HTTP/HTTPS endpoint, який перебуває під наглядом сервісу в оперативній пам'яті.

| Поле JSON | Тип даних | Обов'язковість (Create / Response) | Обмеження та дефолти | Термін у Глосарії SRS |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `string` | Required / Required | Непорожній рядок (`minLength: 1`), унікальний, `nullable: false` | `ResourceID` |
| `url` | `string (uri)` | Required / Required | Схема `http://` або `https://`, непорожній хост, `nullable: false` | `Resource` (URL) |
| `interval_seconds` | `integer` | Optional / Required | Ціле число `>= 1`, дефолт `10`, `nullable: false` | `IntervalSeconds` |
| `timeout_ms` | `integer` | Optional / Required | Ціле число `>= 1`, дефолт `2000`, `nullable: false` | `TimeoutMs` |
| `warning_threshold_ms` | `integer` | Optional / Required | Ціле число `>= 1`, дефолт `800`, `< timeout_ms`, `nullable: false` | `WarningThresholdMs` |

### 2.2. Результат перевірки (`CheckResult`)

Представляє незмінний (immutable) запис результату однієї завершеної HTTP GET-перевірки ресурсу.

| Поле JSON | Тип даних | Обов'язковість | Обмеження та семантика | Термін у Глосарії SRS |
| :--- | :--- | :--- | :--- | :--- |
| `timestamp` | `string (date-time)` | Required | Формат RFC3339 у UTC (суфікс `Z`) | `CheckResult.Timestamp` |
| `id` | `string` | Required | Ідентифікатор перевіреного ресурсу | `ResourceID` |
| `url` | `string (uri)` | Required | Цільовий URL ресурсу | `Resource` (URL) |
| `status` | `string (enum)` | Required | Значення з множини `{"UP", "DEGRADED", "DOWN"}` | `AvailabilityStatus` |
| `http_code` | `integer` | Required | Кінцевий HTTP-код (`FinalResponse`) або `0` при мережевій помилці / тайм-ауті / циклі редиректів | `HTTPCode` |
| `latency_ms` | `integer` | Required | Виміряна затримка перевірки у мілісекундах (`>= 0`) | `LatencyMs` |
| `error` | `string` | Required | Текст помилки (`NetworkError` / `RequestTimeout`) або `""` при успішній перевірці | `CheckResult.Error` |

### 2.3. Агрегований зріз доступності (`HealthSummary`, `ADD-001`)

Представляє атомарний in-memory зріз станів усіх активних ресурсів із гарантованим інваріантом `total == up + degraded + down + pending` (`additionalProperties: false`, `nullable: false`).

| Поле JSON | Тип даних | Обов'язковість | Обмеження та семантика | Термін у Глосарії `ADD-001` |
| :--- | :--- | :--- | :--- | :--- |
| `total` | `integer` | Required | Ціле число `>= 0` — загальна кількість активних ресурсів у пам'яті | `HealthSummary.total` |
| `up` | `integer` | Required | Ціле число `>= 0` — кількість ресурсів із останнім статусом `UP` | `AvailabilityStatus` (`UP`) |
| `degraded` | `integer` | Required | Ціле число `>= 0` — кількість ресурсів із останнім статусом `DEGRADED` | `AvailabilityStatus` (`DEGRADED`) |
| `down` | `integer` | Required | Ціле число `>= 0` — кількість ресурсів із останнім статусом `DOWN` | `AvailabilityStatus` (`DOWN`) |
| `pending` | `integer` | Required | Ціле число `>= 0` — кількість активних ресурсів без жодного завершеного `CheckResult` (не є значенням `AvailabilityStatus`) | `pending` |

---

## 3. Специфікація URI, HTTP-методів та операцій (`v1.1.0`, 7 операцій)

Базовий префікс API: `/api/v1`. Формат обміну даними: `application/json`.

| Operation ID | HTTP-метод та URI | Параметри | Request Body | Response Schema (Успіх) | Коди стану HTTP |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `listResources` | `GET /api/v1/resources` | Query: `status` (optional, `UP` \| `DEGRADED` \| `DOWN`) | — | `Resource[]` (відсортовано за `id`, `[]` якщо порожньо) | `200 OK`<br>`400 Bad Request` |
| `createResource` | `POST /api/v1/resources` | — | `ResourceCreateRequest` | `Resource` | `201 Created`<br>`400 Bad Request`<br>`409 Conflict`<br>`422 Unprocessable Entity` |
| `getResourceById` | `GET /api/v1/resources/{id}` | Path: `id` (`string`, required) | — | `Resource` | `200 OK`<br>`404 Not Found` |
| `deleteResource` | `DELETE /api/v1/resources/{id}` | Path: `id` (`string`, required) | — | Порожнє тіло | `204 No Content`<br>`404 Not Found` |
| `runResourceCheck` | `POST /api/v1/resources/{id}/checks` | Path: `id` (`string`, required) | — | `CheckResult` | `200 OK`<br>`404 Not Found` |
| `getResourceLastResult` | `GET /api/v1/resources/{id}/results` | Path: `id` (`string`, required) | — | `CheckResult` | `200 OK`<br>`404 Not Found` |
| `getHealthSummary` | `GET /api/v1/summary` | Query-параметри заборонені | — | `HealthSummary` | `200 OK`<br>`400 Bad Request` |

*Примітка щодо семантики `POST /api/v1/resources/{id}/checks`:* якщо цільовий зовнішній ресурс недоступний (тайм-аут або код 500), сам REST API `GoUptime` успішно виконує операцію перевірки та повертає HTTP-код `200 OK` із об'єктом `CheckResult`, де поле `"status": "DOWN"`. Код `404 Not Found` повертається лише тоді, коли ресурс із заданим `{id}` не зареєстрований у `GoUptime`.

### 3.1. Узгоджені runtime-рішення реалізації REST API (Етап 0, Лабораторна №5)

1. **Конфігурація адреси прослуховування HTTP-сервера:** адреса bind задається CLI-прапором `--addr` або змінною середовища `GOUPTIME_ADDR` зі значенням за замовчуванням `127.0.0.1:8080` (пріоритет `--addr > GOUPTIME_ADDR > 127.0.0.1:8080`). Схема локального файлу `config.json` (`REQ-F-001`) залишається незмінною.
2. **Поведінка `GET /api/v1/resources/{id}/results` до першої завершеної перевірки:** якщо ресурс із заданим `id` зареєстрований у пам'яті, але ще не має жодного завершеного `CheckResult`, повертається `404 Not Found` у єдиному форматі `ErrorResponse` (`code: "RESOURCE_NOT_FOUND"`, інформативне поле `message` про відсутність результатів перевірки для цього ресурсу). Це повністю узгоджено зі `spec/openapi.yaml` без зміни контракту.
3. **Побічні ефекти синхронної перевірки `POST /api/v1/resources/{id}/checks`:** кожна завершена синхронна перевірка (а) оновлює `LastResult` ресурсу в оперативній пам'яті для `GET /api/v1/resources/{id}/results`, (б) записує рівно один JSONL-рядок `CheckResult` у `stdout` (`REQ-F-013`, потокобезпечно за `REQ-NF-003`) та (в) фіксується структурованим системним логером (`stderr` / лог-файл, окремо від `stdout`).
4. **Єдине джерело істини контракту (SSOT):** еталоном форматів, прикладів і кодів відповідей є `spec/openapi.yaml` (`v1.1.0`).

---

## 4. Схеми даних та Єдина модель помилок (`ErrorResponse`)

Усі клієнтські помилки (`400`, `404`, `409`, `422`) використовують уніфіковану плоску схему `ErrorResponse` (`REQ-API-005`).

### 4.1. Структура `ErrorResponse`

```json
{
  "timestamp": "2026-10-31T19:00:00Z",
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

### 4.2. Мапінг доменних помилок на HTTP-коди

| HTTP-код | Значення `code` в `ErrorResponse` | Умова виникнення (згідно з SRS та `ADD-001`) | Пов'язана вимога |
| :--- | :--- | :--- | :--- |
| `400 Bad Request` | `VALIDATION_ERROR` | Відсутні або порожні `id`/`url`; передано `null`; невідоме поле в JSON; числові параметри `<= 0`; некоректна схема URL (наприклад, `ftp://`); невалідний, дубльований або непідтримуваний query-параметр у `GET /api/v1/resources` (`status=up`, `status=PENDING`, `status=`, `status=UP&status=DOWN`, `?foo=bar`) чи будь-який query-параметр у `GET /api/v1/summary`. | `REQ-F-002`, `REQ-F-004`, `REQ-F-006`, `REQ-ADD-002` |
| `404 Not Found` | `RESOURCE_NOT_FOUND` | Звернення за `id`, який відсутній в оперативній пам'яті сервісу, або запит `GET /api/v1/resources/{id}/results` до завершення першої перевірки ресурсу. | `REQ-API-001`, `REQ-API-003`, `REQ-API-004` |
| `409 Conflict` | `DUPLICATE_RESOURCE_ID` | Спроба створити ресурс із `id`, що вже зареєстрований у пам'яті. | `REQ-F-003`, `REQ-API-002` |
| `422 Unprocessable Entity` | `CONFIG_ERROR` | Типи даних валідні, але порушено доменний інваріант: `warning_threshold_ms >= timeout_ms`. | `REQ-F-006`, `REQ-API-002` |

---

## 5. Таблиця простежуваності: API Operations ↔ REQ-ID ↔ BDD

| Operation ID | Метод та URI | Пов'язані вимоги SRS / `ADD-001` | BDD-сценарій | Сценарії верифікації |
| :--- | :--- | :--- | :--- | :--- |
| `listResources` | `GET /api/v1/resources` (`?status=...`) | `REQ-API-001`, `REQ-API-005`, `REQ-F-002`, `REQ-NF-005`, `REQ-NF-007`, `REQ-ADD-001`, `REQ-ADD-002`, `REQ-ADD-004` | `BDD-ADD-001`, `BDD-ADD-002`, `BDD-ADD-004` | `POS-002`, `POS-ADD-001`, `POS-ADD-003`, `NEG-ADD-001` |
| `createResource` | `POST /api/v1/resources` | `REQ-API-002`, `REQ-API-005`, `REQ-F-002..006`, `REQ-NF-006` | — | `POS-001`, `NEG-001`, `NEG-002`, `NEG-003`, `NEG-004`, `NEG-005` |
| `getResourceById` | `GET /api/v1/resources/{id}` | `REQ-API-001`, `REQ-API-005`, `REQ-F-002` | — | `POS-002`, `NEG-006` |
| `deleteResource` | `DELETE /api/v1/resources/{id}` | `REQ-API-003`, `REQ-API-005`, `REQ-F-009`, `REQ-NF-005` | — | `POS-006`, `NEG-006` |
| `runResourceCheck` | `POST /api/v1/resources/{id}/checks` | `REQ-API-004`, `REQ-API-005`, `REQ-F-007..014`, `REQ-NF-004`, `REQ-NF-007`, `REQ-NF-008` | `BDD-001`, `BDD-002`, `BDD-003` | `POS-003`, `POS-004`, `POS-005`, `NEG-006` |
| `getResourceLastResult` | `GET /api/v1/resources/{id}/results` | `REQ-API-004`, `REQ-API-005`, `REQ-F-010..014`, `REQ-NF-005`, `REQ-NF-007` | `BDD-001`, `BDD-002`, `BDD-003` | `POS-003`, `NEG-006` |
| `getHealthSummary` | `GET /api/v1/summary` | `REQ-ADD-002`, `REQ-ADD-003`, `REQ-ADD-004`, `REQ-API-005`, `REQ-NF-001`, `REQ-NF-005`, `REQ-NF-007` | `BDD-ADD-002`, `BDD-ADD-003`, `BDD-ADD-004` | `POS-ADD-002`, `POS-ADD-003`, `NEG-ADD-002` |

---

## 6. Сценарії верифікації `ADD-001` (`v1.1.0`) проти живого сервера (`127.0.0.1:8080`)

Нижче наведено сценарії для розширень `ADD-001` проти запущеного екземпляра `gouptime --config config.json --addr 127.0.0.1:8080`. Повний користувацький посібник по всіх 7 операціях — у [`docs/user_guide.md`](user_guide.md).

### POS-ADD-001 — Фільтрація ресурсів за останнім статусом (`REQ-ADD-001`, `BDD-ADD-001`)

```bash
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/resources?status=DOWN"
```

**Очікуваний результат:** `200 OK`, відсортований за `id` JSON-масив `Resource`, що містить лише ресурси з останнім `CheckResult.status == "DOWN"` (без `pending`).

### POS-ADD-002 — Отримання агрегованого зрізу `HealthSummary` (`REQ-ADD-003`, `REQ-ADD-004`, `BDD-ADD-003`)

```bash
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/summary"
```

**Очікуваний результат:** `200 OK`, JSON-об'єкт із 5 полями (`total`, `up`, `degraded`, `down`, `pending`), де `total == up + degraded + down + pending`; `0` викликів пробера та `0` байт у `stdout`.

### POS-ADD-003 — Порожній результат фільтрації та порожній зріз (`REQ-ADD-001`, `REQ-ADD-003`, `BDD-ADD-004`)

```bash
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/resources?status=DEGRADED"
```

**Очікуваний результат:** `200 OK` із тілом `[]` (не `null`), якщо жоден ресурс не перебуває у статусі `DEGRADED`. Для порожнього сховища `GET /api/v1/summary` повертає `{"total":0,"up":0,"degraded":0,"down":0,"pending":0}`.

### NEG-ADD-001 — Невалідний query-параметр `status` або зайві параметри на `/api/v1/resources` (`REQ-ADD-002`, `BDD-ADD-002`)

```bash
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/resources?status=PENDING"
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/resources?status=up"
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/resources?status=UP&status=DOWN"
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/resources?status=UP&foo=bar"
```

**Очікуваний результат:** `400 Bad Request`, `ErrorResponse` з `code: "VALIDATION_ERROR"`, масивом `details` та записом `api.validation.failed` рівня `WARN` у системному логері.

### NEG-ADD-002 — Заборонені query-параметри на `/api/v1/summary` (`REQ-ADD-002`, `BDD-ADD-002`)

```bash
curl --max-time 5 -i -sS "http://127.0.0.1:8080/api/v1/summary?status=UP"
```

**Очікуваний результат:** `400 Bad Request`, `ErrorResponse` з `code: "VALIDATION_ERROR"`, `details: [{"field":"status","issue":"unsupported query parameter"}]`.

---

## 7. Історичні сценарії верифікації базового контракту `v1.0.0` (Prism Mock API, ЛР № 4)

> **Історична примітка:** наведені нижче сценарії `POS-001..006` і `NEG-001..006` виконувалися на етапі API-First проєктування (ЛР № 4) проти Stoplight Prism Mock Server (`http://127.0.0.1:4010/api/v1`, заголовок `Prefer`). Проти реального сервера GoUptime (`http://127.0.0.1:8080/api/v1`) виконуються ті самі HTTP-запити без заголовка `Prefer` (див. [`docs/user_guide.md`](user_guide.md)).

### 7.1. Позитивні сценарії (`POS-001..006`)

- **POS-001 (`POST /api/v1/resources`, мінімальний JSON):** `{"id": "kpi-main", "url": "https://kpi.ua"}` → `201 Created` із дефолтами `interval_seconds: 10`, `timeout_ms: 2000`, `warning_threshold_ms: 800`.
- **POS-002 (`GET /api/v1/resources`, `GET /api/v1/resources/{id}`):** → `200 OK`, масив `Resource` або окремий `Resource`.
- **POS-003 (`POST /api/v1/resources/{id}/checks`, `GET /api/v1/resources/{id}/results`, `BDD-001`):** код `200`, `latency_ms <= warning_threshold_ms` → `200 OK`, `status: "UP"`, `error: ""`.
- **POS-004 (`POST /api/v1/resources/{id}/checks`, `BDD-002`):** редирект `301 -> 200` (<= 3), `warning_threshold_ms < latency_ms <= timeout_ms` → `200 OK`, `status: "DEGRADED"`, `http_code: 200`, `error: ""`.
- **POS-005 (`POST /api/v1/resources/{id}/checks`, `BDD-003`):** тайм-аут або `> 3` редиректів → `200 OK`, `status: "DOWN"`, `http_code: 0`, непорожній `error`.
- **POS-006 (`DELETE /api/v1/resources/{id}`):** → `204 No Content`, порожнє тіло.

### 7.2. Негативні сценарії (`NEG-001..006`)

- **NEG-001 (`POST /api/v1/resources`):** відсутній або порожній `id`/`url` → `400 Bad Request` (`VALIDATION_ERROR`).
- **NEG-002 (`POST /api/v1/resources`):** дубльований `id` → `409 Conflict` (`DUPLICATE_RESOURCE_ID`).
- **NEG-003 (`POST /api/v1/resources`):** схема `ftp://` або відсутній хост → `400 Bad Request` (`VALIDATION_ERROR`).
- **NEG-004 (`POST /api/v1/resources`):** `null` або число `<= 0` → `400 Bad Request` (`VALIDATION_ERROR`).
- **NEG-005 (`POST /api/v1/resources`):** `warning_threshold_ms >= timeout_ms` → `422 Unprocessable Entity` (`CONFIG_ERROR`).
- **NEG-006 (`GET`/`DELETE`/`POST checks`/`GET results` із невідомим `{id}`):** → `404 Not Found` (`RESOURCE_NOT_FOUND`).
