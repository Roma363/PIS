# Протокол `[STOP — HUMAN TEST-GATE (Addendum)]` — RED-фаза Етапу 5 (`ADD-001`, Варіант B)

> **Статус документа:** **ЗАТВЕРДЖЕНО (`GO`, 2026-12-17)**. Закриває `[STOP — HUMAN TEST-GATE (Addendum)]` (RED-фаза Етапу 5, `TASK-033`, `TASK-034`, GitHub Issue `#14`).
> `PLAN.md` у Git не додавався (`.git/info/exclude`).

## 1. Метадані

| Поле | Значення |
|---|---|
| Проєкт | GoUptime (`github.com/Roma363/gouptime-pis`) |
| Гілка | `feature/lab5-gouptime-implementation` (база `3dacaae`, RED-коміт `b4852a5`) |
| Середовище | WSL2, Linux bash, `go1.26.2 linux/amd64`, `CGO_ENABLED=1` |
| Адендум | `ADD-001` — **Варіант B** ([`spec/addendum_001.md`](../spec/addendum_001.md), [`spec/openapi.yaml`](../spec/openapi.yaml) `v1.1.0`) |
| Задачі плану | `TASK-033` (RED-тести адендуму), `TASK-034` (`[STOP — HUMAN TEST-GATE (Addendum)]`) |
| Поза охопленням | Реалізація логіки адендуму (`TASK-035` — виконується виключно після `GO` людини), рефакторинг (Етап 6), фінальний Gate (`TASK-020`) |
| GitHub Issue | [`#14`](https://github.com/Roma363/PIS/issues/14) (`type:addendum`) |
| Дата | 2026-12-17 |
| Рішення людини | **GO** (затверджено, 2026-12-17) |

---

## 2. Мінімальні RED-заглушки та нові/розширені тести (без реалізації логіки адендуму)

```text
internal/domain/models.go         # + HealthSummary struct та RED-заглушка ParseAvailabilityStatus -> ("", false)
internal/domain/evaluator_test.go # + TC-DOM-ADD-001 (13 підтестів для ParseAvailabilityStatus)
internal/store/memory.go          # + методи ListByStatus/Summary у ResourceStore та RED-заглушки у MemoryStore (nil / Total:-1)
internal/store/memory_test.go     # + TC-STR-ADD-001..003 (ListByStatus, Summary lifecycle, -race стрес-тест)
internal/api/api_test.go          # + fakeStore.ListByStatus/Summary для компіляції та TC-API-ADD-001..006 (HTTP, валідація, логування)
tests/openapi_contract_test.go    # + TC-OAPI-ADD-001 (статичний контракт OpenAPI v1.1.0: HealthSummary, ResourceStatusQueryParam)
tests/contract_test.go            # + TC-CTR-ADD-001..004 (наскрізні POS-ADD-001..003, NEG-ADD-001..002, BDD-ADD-001..004)
```

- **Логіка адендуму НЕ реалізована:** `internal/api/server.go` і `internal/api/handlers.go` не змінювалися; у `internal/domain/models.go` та `internal/store/memory.go` додано лише мінімальні сигнатури/поля та заглушки для компіляції тестів.
- **Залежності (`RISK-011`):** `go.mod` без змін (лише стандартна бібліотека Go).
- **Out-of-Scope (`RISK-015`):** без БД, збереження на диск, UI, алертів, пагінації чи `status=PENDING`.

---

## 3. Verify Red — результати прогону

```bash
go vet ./...                                                            # exit 0 (0 попереджень)
go test -v -count=1 ./...                                               # exit 1 (очікуваний RED)
go test -v -race -count=1 ./... > logs/test-gate-addendum-red.log 2>&1  # exit 1 (очікуваний RED)
```

Повний журнал `-race`: [`test-gate-addendum-red.log`](test-gate-addendum-red.log).

| Показник | Значення |
|---|---|
| Помилки компіляції / `go vet` | **0** / **0** |
| Паніки / `DATA RACE` | **0** / **0** |
| Базові тести (регресія в усіх 8 пакетах: `config`, `domain`, `logger`, `probe`, `reporter`, `scheduler`, `store`, `api`, `tests`) | **108/108 top-level `PASS`** (0 регресій; `config`, `logger`, `probe`, `reporter`, `scheduler` — `ok`) |
| Новий статичний контрактний тест `spec/openapi.yaml` v1.1.0 (`TC-OAPI-ADD-001`) | **1/1 `PASS`** (підтверджує затверджений на Етапі 4 контракт `spec/openapi.yaml`) |
| Нові поведінкові/runtime тести адендуму (`domain`, `store`, `api`, `tests/contract_test.go`) | **14/14 top-level `FAIL`** (та **22 підтести `FAIL`**) саме з очікуваних RED-причин |

---

## 4. Мапа: ID тесту → `REQ-ADD-*` / `AC-ADD-*` / `BDD-ADD-*` → очікувана причина падіння

### 4.1. `internal/domain/evaluator_test.go`

| ID тесту | Назва тесту | Вимоги / Критерії / Сценарії | Очікувана причина падіння (RED) |
|---|---|---|---|
| `TC-DOM-ADD-001` | `TestParseAvailabilityStatus_CaseSensitiveStableSet` (13 підтестів; падають 3 позитивні) | `REQ-ADD-001`, `REQ-ADD-002`, `REQ-NF-007`, `AC-ADD-002.1` | RED-заглушка повертає `("", false)` для валідних `"UP"`, `"DEGRADED"`, `"DOWN"` замість `(Status*, true)` |

### 4.2. `internal/store/memory_test.go`

| ID тесту | Назва тесту | Вимоги / Критерії / Сценарії | Очікувана причина падіння (RED) |
|---|---|---|---|
| `TC-STR-ADD-001` | `TestMemoryStore_ListByStatus_FiltersSortsAndExcludesPending` | `REQ-ADD-001`, `AC-ADD-001.1..4`, `BDD-ADD-001`, `BDD-ADD-004` | RED-заглушка `ListByStatus` на порожньому сховищі повертає `nil` замість не-nil порожнього `[]domain.Resource{}` |
| `TC-STR-ADD-002` | `TestMemoryStore_Summary_EmptyMixedAndLifecycleTransitions` | `REQ-ADD-003`, `AC-ADD-003.1`, `AC-ADD-003.2`, `BDD-ADD-003`, `BDD-ADD-004` | RED-заглушка `Summary()` повертає `{Total:-1 Up:0 Degraded:0 Down:0 Pending:0}` (від'ємний лічильник і порушення інваріанта) |
| `TC-STR-ADD-003` | `TestMemoryStore_Addendum_ConcurrentSummaryAndListByStatus_RaceFree` | `REQ-ADD-004`, `AC-ADD-004.1`, `RISK-003` | Під `-race` (24 горутини, 0 `DATA RACE`) читачі отримують від RED-заглушки `Summary() = {Total:-1 ...}` замість атомарного інваріанта `Total >= stableCount` |

### 4.3. `internal/api/api_test.go`

| ID тесту | Назва тесту | Вимоги / Критерії / Сценарії | Очікувана причина падіння (RED) |
|---|---|---|---|
| `TC-API-ADD-001` | `TestListResources_POS_ADD001_FilterByStatusSortsAndExcludesPending` | `REQ-ADD-001`, `AC-ADD-001.1`, `AC-ADD-001.2`, `AC-ADD-001.4`, `AC-ADD-003.3`, `POS-ADD-001`, `BDD-ADD-001` | `GET /api/v1/resources?status=UP` повертає `400 VALIDATION_ERROR` (`"unsupported query parameter"`), очікується `200 OK` |
| `TC-API-ADD-002` | `TestListResources_POS_ADD003_EmptyFilteredResultIsArrayNotNull` | `REQ-ADD-001`, `AC-ADD-001.3`, `POS-ADD-003`, `BDD-ADD-004` | `GET /api/v1/resources?status=DOWN` повертає `400`, очікується `200 OK` з `[]` |
| `TC-API-ADD-003` | `TestListResources_NEG_ADD001_InvalidStatusAndExtraQueryParams_Returns400` (8 підтестів) | `REQ-ADD-002`, `REQ-API-005`, `AC-ADD-002.1`, `NEG-ADD-001`, `BDD-ADD-002` | Поточний `handleListResources` відхиляє `status` як `"unsupported query parameter"` (у т.ч. для валідного `status=UP` у `?status=UP&foo=bar`) замість валідації значення/дубліката параметра `status` |
| `TC-API-ADD-004` | `TestGetHealthSummary_POS_ADD002_POS_ADD003_EmptyMixedAndDynamic` | `REQ-ADD-003`, `AC-ADD-003.1..3`, `POS-ADD-002`, `POS-ADD-003`, `BDD-ADD-003`, `BDD-ADD-004` | Маршрут `GET /api/v1/summary` не зареєстровано: повертає `404 page not found`, очікується `200 OK` з `HealthSummary` |
| `TC-API-ADD-005` | `TestGetHealthSummary_NEG_ADD002_QueryParamsRejectedWith400` (4 підтести) | `REQ-ADD-002`, `REQ-API-005`, `AC-ADD-002.2`, `NEG-ADD-002`, `BDD-ADD-002` | Маршрут `GET /api/v1/summary` не зареєстровано: повертає `404 page not found` замість `400 VALIDATION_ERROR` (`ErrorResponse`) |
| `TC-API-ADD-006` | `TestAddendum_StructuredLoggingAndStdoutIsolation` | `REQ-ADD-004`, `AC-ADD-004.2`, `AC-ADD-003.3`, `BDD-ADD-002` | Передумова `GET /api/v1/resources?status=UP` повертає `400` замість `200` (фільтрація та `/api/v1/summary` ще не реалізовані) |

### 4.4. `tests/contract_test.go` (наскрізні HTTP-тести проти `spec/openapi.yaml`)

| ID тесту | Назва тесту | Вимоги / Критерії / Сценарії | Очікувана причина падіння (RED) |
|---|---|---|---|
| `TC-CTR-ADD-001` | `TestContract_BDD_ADD001_POS_ADD001_StatusFilterExcludesPending` | `REQ-ADD-001`, `AC-ADD-001.1..4`, `AC-ADD-003.3`, `POS-ADD-001`, `BDD-ADD-001` | `GET /api/v1/resources?status=DOWN` повертає `400` (`"unsupported query parameter"`), очікується `200 OK` |
| `TC-CTR-ADD-002` | `TestContract_BDD_ADD002_NEG_ADD001_NEG_ADD002_ValidationErrorsAndLogs` (7 підтестів) | `REQ-ADD-002`, `REQ-ADD-004`, `REQ-API-005`, `AC-ADD-002.1..2`, `AC-ADD-004.2`, `NEG-ADD-001..002`, `BDD-ADD-002` | 5 підтестів `NEG-ADD-001`: `status` відхиляється як `"unsupported query parameter"`; 2 підтести `NEG-ADD-002`: `GET /api/v1/summary?...` повертає `404` замість `400`; `WARN api.validation.failed` = `5` замість `>= 7` |
| `TC-CTR-ADD-003` | `TestContract_BDD_ADD003_POS_ADD002_HealthSummaryMixedAndDynamic` | `REQ-ADD-003`, `REQ-ADD-004`, `AC-ADD-003.1..3`, `AC-ADD-004.2`, `POS-ADD-002`, `BDD-ADD-003` | `GET /api/v1/summary` повертає `404 page not found`, очікується `200 OK` з `HealthSummary` (`{5,2,1,1,1}`) |
| `TC-CTR-ADD-004` | `TestContract_BDD_ADD004_POS_ADD003_EmptyFilterAndEmptySummary` | `REQ-ADD-001`, `REQ-ADD-003`, `AC-ADD-001.3`, `AC-ADD-003.2`, `POS-ADD-003`, `BDD-ADD-004` | `GET /api/v1/resources?status=DEGRADED` повертає `400`, очікується `200 OK` з `[]` |

### 4.5. `tests/openapi_contract_test.go` (статичний контракт `spec/openapi.yaml` v1.1.0)

| ID тесту | Назва тесту | Вимоги / Артефакт | Статус у RED |
|---|---|---|---|
| `TC-OAPI-ADD-001` | `TestOpenAPIContract_Addendum001_SummaryAndStatusFilter` | `REQ-ADD-001..004`, `spec/openapi.yaml` (`v1.1.0`) | **`PASS`** (підтверджує затверджений на `SPEC-ADDENDUM-GATE` контракт OpenAPI) |

---

## 5. Перевірка покриття вимог і критеріїв адендуму

| Вимога / Критерій | Покрито тестами |
|---|---|
| `REQ-ADD-001` (`AC-ADD-001.1..4`) | `TC-DOM-ADD-001`, `TC-STR-ADD-001`, `TC-API-ADD-001`, `TC-API-ADD-002`, `TC-CTR-ADD-001`, `TC-CTR-ADD-004`, `TC-OAPI-ADD-001` |
| `REQ-ADD-002` (`AC-ADD-002.1..2`) | `TC-DOM-ADD-001`, `TC-API-ADD-003`, `TC-API-ADD-005`, `TC-CTR-ADD-002`, `TC-OAPI-ADD-001` |
| `REQ-ADD-003` (`AC-ADD-003.1..3`) | `TC-STR-ADD-002`, `TC-API-ADD-001`, `TC-API-ADD-004`, `TC-CTR-ADD-001`, `TC-CTR-ADD-003`, `TC-CTR-ADD-004`, `TC-OAPI-ADD-001` |
| `REQ-ADD-004` (`AC-ADD-004.1..2`) | `TC-STR-ADD-003`, `TC-API-ADD-006`, `TC-CTR-ADD-002`, `TC-CTR-ADD-003`, `TC-OAPI-ADD-001` |
| `BDD-ADD-001..004` | `TC-STR-ADD-001..002`, `TC-API-ADD-001..006`, `TC-CTR-ADD-001..004` |
| Регресія базових вимог (`REQ-F-*`, `REQ-NF-*`, `REQ-API-001..005`) | Усі 108 базових тестів (`go test -v -race -count=1 ./...`) — 100% `PASS` |

---

## 6. Рішення людини (`[STOP — HUMAN TEST-GATE (Addendum)]`)

| Поле | Значення |
|---|---|
| Рішення | ☑ **`GO`** ☐ `REVISE` ☐ `STOP` |
| Статус `TEST-GATE (Addendum)` | **ЗАТВЕРДЖЕНО (`GO`)** — дозвіл на перехід до Green-фази реалізації адендуму `ADD-001` (`TASK-035`) |
| GitHub Issue (`type:addendum`) | [`#14`](https://github.com/Roma363/PIS/issues/14) |
| Коментарі / зауваження | Усі вимоги `REQ-ADD-001..004`, критерії `AC-ADD-001.1..AC-ADD-004.2` і сценарії `BDD-ADD-001..004` покриті тестами; 108/108 базових тестів зелені (0 регресій, 0 `DATA RACE`); 14/14 поведінкових тестів адендуму падають з очікуваних RED-причин. |
| Підпис / дата | `Roma363` (`romanbenza36@gmail.com`), 2026-12-17 |
