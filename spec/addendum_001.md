# GoUptime — Адендум до специфікації №001 (Варіант B: Фільтрація ресурсів за статусом та агрегований зріз `HealthSummary`)

## Метадані документа

| Поле | Значення |
|---|---|
| Ідентифікатор адендуму | `ADD-001` |
| Базова специфікація | [`spec/srs.md`](srs.md) (Розділи 1–7) |
| Пов'язаний контракт API | [`spec/openapi.yaml`](openapi.yaml) (`v1.0.0` → `v1.1.0`) |
| Обраний варіант зміни | **Варіант B** — Фільтрація ресурсів за статусом (`GET /api/v1/resources?status=UP\|DEGRADED\|DOWN`) та агрегований зріз (`GET /api/v1/summary`, схема `HealthSummary`) |
| Статус документа | Затверджено (`GO`, GitHub Issue `#14`, протокол [`logs/spec-addendum-gate.md`](../logs/spec-addendum-gate.md)) |
| Дата підготовки | 2026-12-17 |

---

## 1. Обґрунтування зміни та ціль

### 1.1. Контекст і проблема

У базовій специфікації [`spec/srs.md`](srs.md) (включно з Розділом 7) REST API `GoUptime` надає 6 операцій (`REQ-API-001..005`), які дозволяють переглянути повний перелік зареєстрованих ресурсів (`GET /api/v1/resources`) та отримати останній результат перевірки кожного ресурсу окремо (`GET /api/v1/resources/{id}/results`).

Під час експлуатації сервісу з десятками ресурсів оператору або автоматизованому скрипту потрібні два типові read-only сценарії спостереження:
1. Швидко отримати лише проблемні або цільові ресурси за їхнім поточним статусом доступності (`DOWN`, `DEGRADED` або `UP`) без виконання `N + 1` HTTP-запитів (`GET /resources`, а далі `GET /resources/{id}/results` для кожного елемента).
2. Отримати миттєвий агрегований зріз стану всіх ресурсів у пам'яті (`total`, `up`, `degraded`, `down`, `pending`) одним запитом для діагностики, CLI-скриптів або інтеграції з зовнішнім моніторингом.

### 1.2. Мета зміни

Розширити read-only спостережуваність `ManagementAPI` двома зворотно сумісними можливостями поверх уже наявного `in-memory` сховища (`resources` та `results`):
- додати необов'язковий query-параметр `status` (`UP` | `DEGRADED` | `DOWN`) до `GET /api/v1/resources`;
- додати новий read-only ендпоінт `GET /api/v1/summary`, що повертає структуру `HealthSummary` (`total`, `up`, `degraded`, `down`, `pending`).

### 1.3. Межі зміни та підтвердження дотримання Out-of-Scope

Зміна суворо дотримується архітектурних меж [`spec/srs.md`](srs.md) (Розділ 2.2, `REQ-NF-001`, `REQ-NF-005`, `RISK-015`):

| Базове обмеження Out-of-Scope (`spec/srs.md` §2.2) | Статус у `ADD-001` | Підтвердження |
|---|---|---|
| Без зовнішніх БД і збереження стану на диск (`REQ-NF-001`, `REQ-NF-005`) | **Дотримано** | Фільтрація та підрахунок `HealthSummary` виконуються виключно по оперативним `map`-структурам у `internal/store/memory.go`. Після перезапуску стан не відновлюється. |
| Без вебпанелі або GUI (`REQ-NF-001`) | **Дотримано** | Додається виключно JSON REST-операція та query-фільтр; жодних HTML/UI-ресурсів не створюється. |
| Без зовнішніх алертів / нотифікацій (Email, Telegram, webhook) | **Дотримано** | Ендпоінти є пасивними (pull / read-only) і не надсилають жодних зовнішніх сповіщень. |
| Без ICMP та TCP-перевірок | **Дотримано** | Протокол перевірок (`internal/probe`, HTTP/HTTPS GET) не змінюється. |
| Без аналізу тіла/заголовків відповіді та без retries/backoff | **Дотримано** | `internal/probe`, `internal/domain/evaluator.go` та `internal/scheduler` не змінюються. |
| Без зовнішніх залежностей у `go.mod` (`RISK-011`) | **Дотримано** | Реалізація використовує виключно стандартну бібліотеку Go. |

**Явно поза межами `ADD-001`:**
- фільтрація за значенням `status=PENDING` (параметр `status` обмежений стабільною множиною `AvailabilityStatus = {UP, DEGRADED, DOWN}` із `REQ-NF-007`; кількість ще не перевірених ресурсів відображається полем `pending` у `GET /api/v1/summary`);
- комбінована фільтрація через кілька значень (`?status=UP,DOWN` або `?status=UP&status=DOWN`), пагінація, пошук за URL чи сортування за затримкою;
- зміна схеми `Resource` або 7-польної схеми `CheckResult` (`REQ-F-013`).

---

## 2. Доповнення до глосарію предметної області

| Термін | Назва в коді / OpenAPI | Визначення |
|---|---|---|
| Фільтр статусу | `status` (query parameter) | Необов'язковий регістрозалежний параметр запиту `GET /api/v1/resources` зі значенням із множини `AvailabilityStatus` (`UP`, `DEGRADED`, `DOWN`). |
| Очікуючий ресурс (без перевірки) | `pending` (лічильник у `HealthSummary`) | Активний зареєстрований у пам'яті `Resource`, для якого ще не збережено жодного завершеного `CheckResult` у поточному процесі. Не є значенням `AvailabilityStatus`. |
| Агрегований зріз доступності | `HealthSummary` | Незмінний (snapshot) JSON-об'єкт зведеної статистики активних ресурсів у пам'яті: `total`, `up`, `degraded`, `down`, `pending` з інваріантом `total == up + degraded + down + pending`. |

---

## 3. Нові функціональні та нефункціональні вимоги (`REQ-ADD-*`)

| ID | Категорія | Вимога | Пов'язані базові вимоги |
|---|---|---|---|
| `REQ-ADD-001` | Функціональна (API) | Операція `GET /api/v1/resources` (`listResources`) має підтримувати необов'язковий query-параметр `status` із множини `{"UP", "DEGRADED", "DOWN"}` (регістрозалежне точне збігання). За наявності валідного параметра повертається `200 OK` із JSON-масивом `Resource`, останній збережений `CheckResult` яких має вказаний статус, у детермінованому порядку за `id` за зростанням. Ресурси без завершеного `CheckResult` не потрапляють до відфільтрованого результату; за відсутності збігів повертається `[]` (не `null`). За відсутності query-параметрів повертаються всі зареєстровані ресурси (повна зворотна сумісність із `REQ-API-001`). | `REQ-API-001`, `REQ-F-002`, `REQ-NF-005`, `REQ-NF-007` |
| `REQ-ADD-002` | Функціональна (API Validation) | Сервіс має виконувати сувору валідацію query-параметрів для `GET /api/v1/resources` та `GET /api/v1/summary`. Для `GET /api/v1/resources` дозволено не більше одного входження параметра `status` зі значенням із `{"UP", "DEGRADED", "DOWN"}`; будь-яке інше значення (порожній рядок, інший регістр, `PENDING`, довільний текст), повторний ключ `status` або будь-який невідомий query-параметр мають відхилятися з `400 Bad Request` у форматі `ErrorResponse` (`code: "VALIDATION_ERROR"`, масив `details`). Для `GET /api/v1/summary` будь-які query-параметри заборонені й так само відхиляються з `400 Bad Request` (`VALIDATION_ERROR`). | `REQ-API-001`, `REQ-API-005`, `REQ-NF-007` |
| `REQ-ADD-003` | Функціональна (API) | Сервіс має надавати read-only операцію `GET /api/v1/summary` (`getHealthSummary`), яка повертає `200 OK` із JSON-об'єктом `HealthSummary`, що містить рівно 5 обов'язкових невід'ємних цілочислових полів: `total`, `up`, `degraded`, `down`, `pending` (`additionalProperties: false`, `nullable: false`, `minimum: 0`), для яких завжди виконується інваріант `total == up + degraded + down + pending`. Операція читає лише поточний in-memory стан, не виконує HTTP-перевірок цільових ресурсів і не записує дані в `stdout`. | `REQ-NF-001`, `REQ-NF-005`, `REQ-NF-007`, `REQ-F-013` |
| `REQ-ADD-004` | Нефункціональна (Concurrency & Logging) | Читання відфільтрованого списку ресурсів та обчислення `HealthSummary` мають виконуватися потокобезпечно під єдиним read-блокуванням (`sync.RWMutex`) без data race (`go test -race ./...`), гарантуючи атомарну узгодженість зрізу (`total == up + degraded + down + pending`) під час конкурентних операцій `Create`, `Delete` та `SaveResult`. Усі запити (включно з `400 VALIDATION_ERROR`) мають логуватися системним JSON-логером у `stderr`/файл без забруднення JSONL-потоку `stdout`. | `REQ-F-013`, `REQ-NF-002`, `REQ-NF-003`, `REQ-NF-005`, `REQ-API-005` |

---

## 4. Бінарні критерії прийняття (`AC-ADD-*`)

| ID | Вимога | Бінарний критерій прийняття (PASS / FAIL) |
|---|---|---|
| `AC-ADD-001.1` | `REQ-ADD-001` | Запит `GET /api/v1/resources?status=UP` (та окремо `DEGRADED`, `DOWN`) повертає HTTP `200 OK`, `Content-Type: application/json` та JSON-масив об'єктів `Resource`, що містить рівно ті й лише ті активні ресурси, чий останній `CheckResult.status` збігається з параметром, відсортовані за `id` за зростанням. |
| `AC-ADD-001.2` | `REQ-ADD-001` | Активний ресурс, для якого ще не завершено жодної перевірки (`pending`), присутній у відповіді `GET /api/v1/resources` (без параметрів), але **відсутній** у відповідях `GET /api/v1/resources?status=UP`, `?status=DEGRADED` та `?status=DOWN`. |
| `AC-ADD-001.3` | `REQ-ADD-001` | Якщо жоден ресурс не має запитаного статусу (або сховище порожнє), `GET /api/v1/resources?status=DOWN` повертає HTTP `200 OK` і тіло `[]` (валідний порожній JSON-масив, не `null`). |
| `AC-ADD-001.4` | `REQ-ADD-001` | Після зміни останнього статусу ресурсу (наприклад, `UP` → `DOWN`) або його видалення (`DELETE /api/v1/resources/{id}`) наступний запит `GET /api/v1/resources?status=...` негайно відображає актуальний стан без застарілих записів. |
| `AC-ADD-002.1` | `REQ-ADD-002` | Кожен із некоректних запитів до `GET /api/v1/resources` — порожній `?status=`, нижній/змішаний регістр (`?status=up`, `?status=Up`), непідтримуване значення (`?status=PENDING`, `?status=UNKNOWN`), дубльований ключ (`?status=UP&status=DOWN`), невідомий параметр (`?unknown=1`, `?status=UP&foo=bar`) — повертає HTTP `400 Bad Request` із `ErrorResponse` (`timestamp` у RFC3339 UTC, `code: "VALIDATION_ERROR"`, непорожній `message`, непорожній `details` із проблемним полем, без стек-трейсів та внутрішніх назв Go). |
| `AC-ADD-002.2` | `REQ-ADD-002` | Будь-який запит `GET /api/v1/summary` із query-параметрами (наприклад, `?status=UP`, `?foo=1`, `?=`) повертає HTTP `400 Bad Request` із `ErrorResponse` (`code: "VALIDATION_ERROR"`, `details`, без внутрішніх деталей Go). |
| `AC-ADD-003.1` | `REQ-ADD-003` | Запит `GET /api/v1/summary` без query-параметрів повертає HTTP `200 OK`, `Content-Type: application/json` та JSON-об'єкт `HealthSummary` рівно з 5 полями (`total`, `up`, `degraded`, `down`, `pending`), кожне з яких є цілим числом `>= 0`, і виконується рівність `total == up + degraded + down + pending`. |
| `AC-ADD-003.2` | `REQ-ADD-003` | При порожньому сховищі `GET /api/v1/summary` повертає `{"total":0,"up":0,"degraded":0,"down":0,"pending":0}`. Кожен життєвий цикл коректно змінює лічильники: `Create` (+1 `total`, +1 `pending`); перша перевірка (-1 `pending`, +1 відповідний статус); повторна перевірка зі зміною статусу (-1 старий статус, +1 новий статус); `Delete` (-1 `total`, -1 поточний лічильник ресурсу). |
| `AC-ADD-003.3` | `REQ-ADD-003` | Виконання `GET /api/v1/summary` та `GET /api/v1/resources?status=...` спричиняє рівно `0` викликів `Prober.Check` та записує рівно `0` байтів у `stdout` (JSONL-репортер не викликається). |
| `AC-ADD-004.1` | `REQ-ADD-004` | Конкурентний стрес-тест (`Create`, `Delete`, `SaveResult`, `ListByStatus`, `Summary` із `>= 20` горутин) під `go test -race ./...` завершується з `PASS` (0 `DATA RACE`), і для кожного повернутого зрізу виконується `total == up + degraded + down + pending`. |
| `AC-ADD-004.2` | `REQ-ADD-004` | Кожен HTTP-запит `GET /api/v1/resources?status=...` і `GET /api/v1/summary` створює структуровані JSON-записи `api.request` та `api.response` (а при `400` — також `api.validation.failed` рівня `WARN`) у системному логері (`stderr`/файл), не змішуючи їх із `stdout`. |

---

## 5. BDD-сценарії (`BDD-ADD-*`)

### `BDD-ADD-001` — Фільтрація ресурсів за статусом із виключенням `pending` (`REQ-ADD-001`, `POS-ADD-001`)

**Given**

- У пам'яті зареєстровано 4 ресурси:
  - `res-up` (останній `CheckResult.status = "UP"`);
  - `res-deg` (останній `CheckResult.status = "DEGRADED"`);
  - `res-down` (останній `CheckResult.status = "DOWN"`);
  - `res-new` (жодної завершеної перевірки ще не було).

**When**

- Клієнт виконує `GET /api/v1/resources?status=DOWN`.

**Then**

- Сервіс повертає `200 OK`.
- Тіло відповіді є JSON-масивом із рівно 1 елементом `Resource` з `id="res-down"`.
- Ресурси `res-up`, `res-deg` і `res-new` відсутні у відповіді.
- Наступний запит `GET /api/v1/resources` без параметрів повертає всі 4 ресурси (включно з `res-new`).

---

### `BDD-ADD-002` — Відхилення невалідного фільтра `status` або зайвих query-параметрів (`REQ-ADD-002`, `NEG-ADD-001`, `NEG-ADD-002`)

**Given**

- Сервіс запущений із активним `ManagementAPI`.

**When**

- Клієнт виконує один із запитів:
  - `GET /api/v1/resources?status=PENDING`, або
  - `GET /api/v1/resources?status=up`, або
  - `GET /api/v1/resources?status=UP&status=DOWN`, або
  - `GET /api/v1/resources?status=UP&foo=bar`, або
  - `GET /api/v1/summary?status=UP`.

**Then**

- Сервіс повертає `400 Bad Request`.
- Тіло відповіді відповідає схемі `ErrorResponse` з `code="VALIDATION_ERROR"`, `timestamp` у RFC3339 UTC, непорожнім `message` і масивом `details` із проблемним параметром.
- У тілі відповіді відсутні стек-трейси Go, назви внутрішніх пакетів або структур синхронізації.
- У системний лог (`stderr`/файл) записано подію `api.validation.failed` рівня `WARN`.

---

### `BDD-ADD-003` — Агрегований зріз `HealthSummary` для змішаного стану та динамічне оновлення (`REQ-ADD-003`, `REQ-ADD-004`, `POS-ADD-002`)

**Given**

- У пам'яті зареєстровано 5 ресурсів:
  - 2 ресурси з останнім статусом `UP`;
  - 1 ресурс з останнім статусом `DEGRADED`;
  - 1 ресурс з останнім статусом `DOWN`;
  - 1 ресурс без завершеної перевірки (`pending`).

**When**

- Клієнт виконує `GET /api/v1/summary`.

**Then**

- Сервіс повертає `200 OK` із тілом:
  `{"total":5,"up":2,"degraded":1,"down":1,"pending":1}`.
- Виконується інваріант `5 == 2 + 1 + 1 + 1`.
- Жодного HTTP GET-запиту до цільових ресурсів не виконано, у `stdout` не записано жодного JSONL-рядка.
- Після завершення синхронної перевірки для `pending`-ресурсу зі статусом `UP` та видалення `down`-ресурсу наступний `GET /api/v1/summary` повертає `{"total":4,"up":3,"degraded":1,"down":0,"pending":0}`.

---

### `BDD-ADD-004` — Порожній результат фільтрації та порожній агрегований зріз (`REQ-ADD-001`, `REQ-ADD-003`, `POS-ADD-003`)

**Given**

- В оперативній пам'яті немає жодного зареєстрованого ресурсу (або всі активні ресурси мають статус `UP`).

**When**

- Клієнт виконує `GET /api/v1/resources?status=DEGRADED` та `GET /api/v1/summary`.

**Then**

- `GET /api/v1/resources?status=DEGRADED` повертає `200 OK` із тілом `[]` (не `null`).
- При порожньому сховищі `GET /api/v1/summary` повертає `200 OK` із тілом `{"total":0,"up":0,"degraded":0,"down":0,"pending":0}`.

---

## 6. Аналіз впливу (Impact Analysis)

### 6.1. Вплив на `spec/srs.md`

- **Зміни у тексті `spec/srs.md`:** не потрібні. Базовий документ `spec/srs.md` (Розділи 1–7) залишається незмінною відправною специфікацією, а всі нові вимоги ізольовано в цьому адендумі (`REQ-ADD-001..004`) з явною прив'язкою до базових вимог.
- **Зворотна сумісність:**
  - `REQ-F-001..015` (CLI, `config.json`, probe, 3 редиректи, класифікація `UP`/`DEGRADED`/`DOWN`, 7 полів JSONL у `stdout`, `SIGINT`/`SIGTERM`) — **без змін**.
  - `REQ-NF-001..008` (in-memory, без БД/UI/алертів, паралельність, `AvailabilityStatus = {UP, DEGRADED, DOWN}`) — **повністю збережено**.
  - `REQ-API-001..005` — усі 6 наявних операцій, їхні URI, схеми `Resource`, `ResourceCreateRequest`, `CheckResult`, `ErrorResponse` та `ErrorCode` залишаються повністю зворотно сумісними; `GET /api/v1/resources` без параметрів поводиться ідентично базовій специфікації.

### 6.2. Вплив на `spec/openapi.yaml`

| Ділянка `spec/openapi.yaml` | Зміна | Зворотна сумісність |
|---|---|---|
| `info.version` | Підвищення `1.0.0` → `1.1.0` (адитивне minor-розширення) | Сумісно |
| `tags` | Додано тег `Summary` для ендпоінта агрегованого зрізу | Сумісно |
| `paths./api/v1/resources.get` | Додано необов'язковий query-параметр `$ref: '#/components/parameters/ResourceStatusQueryParam'`; розширено `x-srs-requirements` (`REQ-ADD-001`, `REQ-ADD-002`, `REQ-ADD-004`, `REQ-API-005`, `REQ-NF-007`); додано приклади для `200` (фільтрація, порожній масив) та `400` (`InvalidStatusFilter`, `UnsupportedQueryParam`) | Повністю сумісно (параметр необов'язковий, наявні приклади `ResourcesList` і `BadRequestError` збережено) |
| `paths./api/v1/summary.get` | Додано нову read-only операцію `getHealthSummary` (`200 HealthSummary`, `400 ErrorResponse`) з `x-srs-requirements: [REQ-ADD-002, REQ-ADD-003, REQ-ADD-004, REQ-API-005, REQ-NF-001, REQ-NF-005, REQ-NF-007]` | Нова операція |
| `components.parameters.ResourceStatusQueryParam` | Новий reusable query-параметр `status` із `$ref: '#/components/schemas/AvailabilityStatus'` | Адитивно |
| `components.schemas.HealthSummary` | Нова схема з 5 обов'язковими невід'ємними полями (`total`, `up`, `degraded`, `down`, `pending`), `additionalProperties: false`, `nullable: false` | Адитивно |
| `components.schemas.ErrorCode` | **Без змін** — повторно використовується наявний код `VALIDATION_ERROR` | Повністю сумісно |

### 6.3. Вплив на компоненти коду (реалізація запланована на Етап 5 після `SPEC-ADDENDUM-GATE` та `TEST-GATE`)

| Компонент / файл | Зачеплено? | Суть запланованих змін на Етапі 5 |
|---|:---:|---|
| `internal/domain/models.go` | **Так (мінімально)** | Додати незмінну структуру `HealthSummary` (`Total`, `Up`, `Degraded`, `Down`, `Pending` з JSON-тегами) та допоміжну чисту функцію `ParseAvailabilityStatus(s string) (AvailabilityStatus, bool)` (або `IsValid()`). Множина `AvailabilityStatus` не змінюється. |
| `internal/store/memory.go` | **Так** | Розширити `ResourceStore` двома read-only методами: `ListByStatus(status domain.AvailabilityStatus) []domain.Resource` (повертає відсортований не-nil слайс під `RLock`) та `Summary() domain.HealthSummary` (під одним `RLock` проходить `s.resources` і `s.results`, забезпечуючи атомарний інваріант `total == up + degraded + down + pending`). |
| `internal/api/server.go` | **Так** | Зареєструвати маршрут `GET /api/v1/summary` → `s.handleGetHealthSummary` у `http.NewServeMux()`. |
| `internal/api/handlers.go` | **Так** | Оновити `handleListResources` для парсингу/валідації єдиного опційного query-параметра `status` (з викликом `store.ListByStatus` або `store.List` та відхиленням невалідних/дубльованих/зайвих параметрів із `400 VALIDATION_ERROR`); додати `handleGetHealthSummary` (відхилення будь-яких query-параметрів із `400 VALIDATION_ERROR`, виклик `store.Summary()` → `200 OK`). |
| `internal/api/errors.go`, `internal/api/middleware.go` | **Ні** | Наявні `writeValidationError`, `writeJSON`, `WithLogging`, `WithRecovery` уже покривають усі потреби `REQ-ADD-002` та `REQ-ADD-004`. |
| `internal/config/*` | **Ні** | Схема `config.json` і Fail-Fast валідація не змінюються. |
| `internal/probe/*` | **Ні** | HTTP/HTTPS GET, редиректи та latency не змінюються. |
| `internal/reporter/*` | **Ні** | JSONL-формат у `stdout` (7 полів) не змінюється. |
| `internal/scheduler/*` | **Ні** | Воркери, тікери та динамічне `AddResource`/`RemoveResource` не змінюються. |
| `internal/logger/*` | **Ні** | Наявні події `api.request`, `api.response`, `api.validation.failed` повністю покривають логування нових операцій. |
| `cmd/gouptime/main.go` | **Ні** | Точка входу передає `MemoryStore` в `api.NewHandler(...)`; жодних нових CLI-прапорів або змін shutdown не потрібно. |

### 6.4. Вплив на наявні та нові тести

| Тестовий файл | Вплив на наявні тести | Нові тести (Етап 5 — TDD Red/Green) |
|---|---|---|
| `internal/store/memory_test.go` | Наявні 8 тестів (`TC-STR-001..008`) залишаються зеленими без змін. | `ListByStatus` для `UP`/`DEGRADED`/`DOWN`, виключення `pending`, порожній не-nil слайс, сортування за `id`; `Summary` для порожнього та змішаного стану, оновлення після перевірки/видалення; конкурентний `-race` тест з перевіркою інваріанта `total == up + degraded + down + pending`. |
| `internal/api/api_test.go` | Наявні 17 тестів (`TC-API-001..017`), включно з `TC-API-014` (`?unknown_param=1` → `400`), залишаються повністю сумісними (потрібно лише доповнити fake-store, якщо тест використовує власний stub `ResourceStore`). | Тести для `GET /api/v1/resources?status=UP|DEGRADED|DOWN`, порожнього масиву `[]`, виключення `pending`, усіх негативних кейсів (`status=`, `status=up`, `status=PENDING`, `status=UP&status=DOWN`, `status=UP&extra=1`), `GET /api/v1/summary` (порожній/змішаний/динамічний, `0` викликів `Prober.Check`, `0` байтів у `stdout`), `GET /api/v1/summary?foo=1` → `400`, перевірка системного логера. |
| `tests/openapi_contract_test.go` | Усі наявні 5 контрактних тестів залишаються зеленими без змін. | Контрактні перевірки для `GET /api/v1/summary`, схеми `HealthSummary` (`5` обов'язкових полів, `minimum: 0`, `additionalProperties: false`), query-параметра `ResourceStatusQueryParam` та нових прикладів у `spec/openapi.yaml`. |
| `tests/contract_test.go` | Усі наявні 5 наскрізних тестів (`TC-CTR-001..005`) залишаються зеленими без змін. | Наскрізні runtime-контрактні сценарії `POS-ADD-001..003`, `NEG-ADD-001..002`, `BDD-ADD-001..004` із валідацією відповідей проти `spec/openapi.yaml`. |
| `internal/config`, `internal/domain`, `internal/logger`, `internal/probe`, `internal/reporter`, `internal/scheduler`, `tests/core_pipeline_test.go` | Без змін; перевіряються повним регресійним прогоном `go test -v -race -count=1 ./...`. | Мінімальний unit-тест для `ParseAvailabilityStatus` (якщо додається в `internal/domain`). |

### 6.5. Аналіз ризиків (`RISK-*` із `docs/risk_register.md` та специфічні ризики адендуму)

| Ризик | Оцінка впливу в `ADD-001` | Захід пом'якшення (Mitigation) |
|---|---|---|
| `RISK-003` (Race condition у горутинах) | **Середній:** одночасні `Create`/`Delete`/`SaveResult` і читання `ListByStatus`/`Summary` можуть дати розбіжний зріз (`total != up + degraded + down + pending`), якщо не тримати єдиний `RLock`. | Виконувати ітерацію по `s.resources` та `s.results` у `ListByStatus` і `Summary` атомарно під одним `s.mu.RLock()`; перевірити конкурентним тестом під `go test -race ./...` (`AC-ADD-004.1`). |
| `RISK-008` / `RISK-009` (Хибне тлумачення вимог або корельовані тести) | **Середній:** ризик прийняти нижній регістр `?status=up`, повернути `null` замість `[]`, включити `pending` у `DOWN`, або дозволити `?status=UP&status=DOWN`. | Зафіксовано явні бінарні `AC-ADD-001..004` і `BDD-ADD-001..004`; усі граничні кейси перевіряються людиною на `SPEC-ADDENDUM-GATE` та `TEST-GATE (Addendum)`. |
| `RISK-011` (Зайві залежності) | **Низький:** задача повністю вирішується засобами stdlib (`net/url`, `slices`, `sync`). | `go.mod` не змінюється; перевірка на кожному Gate. |
| `RISK-014` (Забруднення JSONL у `stdout`) | **Низький:** read-only ендпоінти не повинні торкатися `Reporter`. | Явний критерій `AC-ADD-003.3` та `AC-ADD-004.2` перевіряють `0` байтів у `stdout` і запис подій у `stderr`/файл. |
| `RISK-015` (Scope Creep) | **Низький:** чітко окреслено read-only межі без БД, UI, алертів, пагінації чи `status=PENDING`. | Перевіряється людиною на `[STOP — HUMAN SPEC-ADDENDUM-GATE]`. |
| `RISK-017` (Застарілі артефакти / розсинхрон контракту) | **Середній:** додавання нового ендпоінта без оновлення `openapi.yaml`, `traceability_matrix.md` і `implementation_plan.md`. | Усі пов'язані артефакти (`spec/addendum_001.md`, `spec/openapi.yaml`, `spec/traceability_matrix.md`, `docs/implementation_plan.md`, `logs/openapi-validation.log`) оновлюються одним узгодженим пакетом змін у Етапі 4. |

---

## 7. Сценарії верифікації адендуму (для Етапу 5)

| ID сценарію | Тип | Операція | Пов'язані вимоги / BDD | Очікуваний результат |
|---|---|---|---|---|
| `POS-ADD-001` | Позитивний | `GET /api/v1/resources?status=UP\|DEGRADED\|DOWN` | `REQ-ADD-001`, `BDD-ADD-001` | `200 OK`, відсортований масив `Resource` лише з відповідним останнім статусом (без `pending`). |
| `POS-ADD-002` | Позитивний | `GET /api/v1/summary` | `REQ-ADD-003`, `REQ-ADD-004`, `BDD-ADD-003` | `200 OK`, `HealthSummary` із 5 невід'ємними полями та інваріантом `total == up + degraded + down + pending`; `0` probe-запитів і `0` байтів у `stdout`. |
| `POS-ADD-003` | Позитивний (граничний) | `GET /api/v1/resources?status=DEGRADED` (немає збігів) та `GET /api/v1/summary` (порожній store) | `REQ-ADD-001`, `REQ-ADD-003`, `BDD-ADD-004` | `200 OK` із `[]` (не `null`) та `200 OK` із `{"total":0,"up":0,"degraded":0,"down":0,"pending":0}`. |
| `NEG-ADD-001` | Негативний | `GET /api/v1/resources?status=` / `up` / `PENDING` / `UP&status=DOWN` / `UP&foo=bar` | `REQ-ADD-002`, `REQ-API-005`, `BDD-ADD-002` | `400 Bad Request`, `ErrorResponse` (`code: "VALIDATION_ERROR"`, `details`, без внутрішніх деталей Go), лог `api.validation.failed`. |
| `NEG-ADD-002` | Негативний | `GET /api/v1/summary?status=UP` або `?foo=bar` | `REQ-ADD-002`, `REQ-API-005`, `BDD-ADD-002` | `400 Bad Request`, `ErrorResponse` (`code: "VALIDATION_ERROR"`, `details`, без внутрішніх деталей Go), лог `api.validation.failed`. |
