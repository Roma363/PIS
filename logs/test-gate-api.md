# Протокол `[STOP — HUMAN TEST-GATE (API)]` — RED-фаза Етапу 2B

> **Статус документа:** **ЗАТВЕРДЖЕНО ЛЮДИНОЮ (`GO`, 2026-12-17)**. Закриває `[STOP — HUMAN TEST-GATE (API)]` (RED-фаза Етапу 2B, `TASK-024`, `TASK-026`).
> `PLAN.md` у Git не додавався (`.git/info/exclude`).

## 1. Метадані

| Поле | Значення |
|---|---|
| Проєкт | GoUptime (`github.com/Roma363/gouptime-pis`) |
| Гілка | `feature/lab5-gouptime-implementation` (база `865e78d`) |
| Середовище | WSL2, Linux bash, `go1.26.2 linux/amd64`, `CGO_ENABLED=1` |
| Охоплення | RED-фаза Етапу 2B: `internal/store`, `internal/api` (6 операцій + middleware логування й recovery), `tests/contract_test.go` |
| Задачі плану | `TASK-024` (Red store), `TASK-026` (Red REST API та контрактні тести) |
| Поза охопленням | Реалізація `store`/`api` (`TASK-025`, `TASK-027` — після `GO`), повторний runtime `API-GATE` (`TASK-028`), `cmd/gouptime` та HTTP shutdown (`TASK-029..030`) |
| Дата | 2026-12-17 |
| Рішення людини | **GO** (підтверджено людиною, 2026-12-17) |

## 2. Створені інтерфейси та RED-заглушки (без реалізації логіки)

```text
internal/logger/logger.go     # + константи ComponentStore/ComponentAPI та події store.* / api.* (PLAN.md §3.3)
internal/store/memory.go      # ResourceStore interface, ErrResultNotFound, MemoryStore + RED-заглушки (errNotImplemented / nil)
internal/store/memory_test.go # 8 юніт- та race-тестів (TC-STR-001..008)
internal/api/errors.go        # ErrorCode (4 коди OpenAPI), ErrorDetail, ErrorResponse
internal/api/middleware.go    # WithLogging / WithRecovery (RED-заглушки, повертають next)
internal/api/handlers.go      # 6 stub-обробників -> 501 Not Implemented
internal/api/server.go        # ResourceScheduler interface, NewHandler(...) -> маршрути Go 1.22+ ServeMux на 501-заглушки
internal/api/api_test.go      # 17 HTTP-тестів обробників і middleware (TC-API-001..017)
tests/contract_test.go        # 5 наскрізних runtime-контрактних тестів із валідацією за spec/openapi.yaml (TC-CTR-001..005)
```

- Залежності: виключно стандартна бібліотека Go (`go.mod` без змін, `RISK-011`).
- Out-of-Scope (`RISK-015`): жодних БД, збереження на диск, UI чи зовнішніх нотифікацій.

## 3. Verify Red — результати прогону

```bash
go vet ./...                                                  # exit 0 (0 попереджень)
go test -v -count=1 ./...                                     # exit 1 (очікуваний RED)
go test -v -race -count=1 ./... > logs/test-gate-api-red.log 2>&1  # exit 1 (очікуваний RED)
```

Повний журнал `-race`: [test-gate-api-red.log](test-gate-api-red.log).

| Показник | Значення |
|---|---|
| Помилки компіляції / `go vet` | **0** |
| Паніки / `DATA RACE` | **0** / **0** |
| Тести ядра (`config`, `domain`, `logger`, `probe`, `reporter`, `scheduler`, `core_pipeline_test`, `openapi_contract_test`) | **78/78 `PASS`** (усі 6 пакетів ядра `ok`, регресії немає) |
| Нові тести Етапу 2B (`internal/store`, `internal/api`, `tests/contract_test.go`) | **30/30 top-level `FAIL`** (68 `FAIL` разом із 38 підтестами) |

## 4. Таблиця: ID тесту → REQ-API / SCENARIO → причина падіння

### 4.1. `internal/store/memory_test.go`

| ID тесту | Назва тесту | REQ-API / SCENARIO | Причина падіння (RED) |
|---|---|---|---|
| TC-STR-001 | `TestMemoryStore_CreateAndGet_ReturnsCopy` | `REQ-API-001`, `REQ-API-002`, `REQ-NF-005` | `Create valid resource failed: store: not implemented (TDD RED stub)` |
| TC-STR-002 | `TestMemoryStore_List_EmptyNonNilAndContainsAll` | `REQ-API-001`, `REQ-NF-005` | `List() on empty store returned nil slice, want non-nil empty []domain.Resource{}` |
| TC-STR-003 | `TestMemoryStore_CreateDuplicateID_ReturnsErrDuplicateID` | `REQ-F-003`, `REQ-API-002`, `NEG-002` | `first Create failed: store: not implemented (TDD RED stub)` |
| TC-STR-004 | `TestMemoryStore_GetUnknownID_ReturnsErrNotFound` | `REQ-API-001`, `NEG-006` | `got err=store: not implemented (TDD RED stub), want errors.Is(err, domain.ErrNotFound)` |
| TC-STR-005 | `TestMemoryStore_Delete_RemovesResourceAndStaleResult` | `REQ-API-003`, `POS-006`, `NEG-006` | `Delete unknown id: got err=store: not implemented (TDD RED stub), want domain.ErrNotFound` |
| TC-STR-006 | `TestMemoryStore_SaveAndLastResult_Lifecycle` | `REQ-API-004`, `REQ-NF-005`, `POS-003` | `LastResult for unknown resource: got err=store: not implemented (TDD RED stub), want domain.ErrNotFound` |
| TC-STR-007 | `TestMemoryStore_LogsStoreEvents` | PLAN §3.3, `TASK-024` | `Create failed: store: not implemented (TDD RED stub)` |
| TC-STR-008 | `TestMemoryStore_ConcurrentAccess_RaceFree` | `REQ-NF-005`, `RISK-003`, `TASK-024` | `setup Create stable-0: store: not implemented (TDD RED stub)` |

### 4.2. `internal/api/api_test.go`

| ID тесту | Назва тесту | REQ-API / SCENARIO | Причина падіння (RED) |
|---|---|---|---|
| TC-API-001 | `TestCreateResource_POS001_MinimalAppliesDefaultsAndNotifiesScheduler` | `REQ-API-002`, `REQ-F-005`, `POS-001` | `status = 501, want 201; body = "api: not implemented (TDD RED stub)"` |
| TC-API-002 | `TestCreateResource_FullCustomConfig` | `REQ-API-002`, `REQ-F-005` | `status = 501, want 201` |
| TC-API-003 | `TestListResources_POS002_EmptyIsArrayNotNull_AndReturnsAll` | `REQ-API-001`, `POS-002` | `empty list status = 501, want 200` |
| TC-API-004 | `TestGetResourceByID_POS002_ReturnsResource` | `REQ-API-001`, `POS-002` | `status = 501, want 200` |
| TC-API-005 | `TestDeleteResource_POS006_RemovesFromStoreAndScheduler` | `REQ-API-003`, `POS-006` | `status = 501, want 204` |
| TC-API-006 | `TestRunCheck_POS003_UpdatesLastResultAndWritesSingleJSONLLine` | `REQ-API-004`, `REQ-F-013`, `REQ-F-014`, `POS-003`, `BDD-001` | `status = 501, want 200` |
| TC-API-007 | `TestGetLastResult_BeforeFirstCheck_Returns404ResourceNotFound` | `REQ-API-004`, `REQ-API-005`, `docs/api_design.md §3.1` | `status = 501, want 404` |
| TC-API-008 | `TestCreateResource_NEG001_EmptyOrMissingIDOrURL_Returns400` (8 підтестів) | `REQ-API-002`, `REQ-API-005`, `REQ-F-002`, `REQ-NF-006`, `NEG-001` | `status = 501, want 400` (усі 8 підтестів) |
| TC-API-009 | `TestCreateResource_NEG002_DuplicateID_Returns409` | `REQ-API-002`, `REQ-API-005`, `REQ-F-003`, `NEG-002` | `status = 501, want 409` |
| TC-API-010 | `TestCreateResource_NEG003_InvalidURLSchemeOrHost_Returns400` (4 підтести) | `REQ-API-002`, `REQ-API-005`, `REQ-F-004`, `NEG-003` | `status = 501, want 400` (усі 4 підтести) |
| TC-API-011 | `TestCreateResource_NEG004_NullOrNonPositiveNumbers_Returns400` (7 підтестів) | `REQ-API-002`, `REQ-API-005`, `REQ-F-006`, `RISK-013`, `NEG-004` | `status = 501, want 400` (усі 7 підтестів) |
| TC-API-012 | `TestCreateResource_NEG005_ThresholdInvariant_Returns422` (4 підтести) | `REQ-API-002`, `REQ-API-005`, `REQ-F-006`, `RISK-001`, `NEG-005` | `status = 501, want 422` (усі 4 підтести) |
| TC-API-013 | `TestUnknownResourceID_NEG006_AllFourOperationsReturn404` (4 підтести) | `REQ-API-001`, `REQ-API-003`, `REQ-API-004`, `REQ-API-005`, `NEG-006` | `status = 501, want 404` (усі 4 підтести) |
| TC-API-014 | `TestListResources_InvalidQueryParams_Returns400` | `REQ-API-001`, `REQ-API-005`, OpenAPI `listResources` 400 | `status = 501, want 400` |
| TC-API-015 | `TestMiddleware_LogsEveryRequestAndError` | `REQ-API-005`, PLAN §3.3, `TASK-026` | `precondition POST 201 failed: status=501` |
| TC-API-016 | `TestMiddleware_RecoveryPreventsPanicCrashAndStackLeak` | `REQ-API-005`, PLAN §3.2/§3.3, `TASK-027` | `WithRecovery did not catch panic from handler` |
| TC-API-017 | `TestWithLogging_LogsMethodPathStatusAndDuration` | PLAN §3.3, `TASK-026` | `WithLogging recorded api.request=0 api.response=0, want 2 and 2` |

### 4.3. `tests/contract_test.go` (наскрізні HTTP-тести + валідація за `spec/openapi.yaml`)

| ID тесту | Назва тесту | REQ-API / SCENARIO | Причина падіння (RED) |
|---|---|---|---|
| TC-CTR-001 | `TestContract_POS001_POS002_POS006_ResourceLifecycle` | `REQ-API-001..003`, `REQ-F-005`, `POS-001`, `POS-002`, `POS-006` | `empty GET /api/v1/resources status = 501, want 200` |
| TC-CTR-002 | `TestContract_POS003_BDD001_SyncCheckUP_UpdatesLastResultAndStdoutJSONL` | `REQ-API-004`, `REQ-F-010`, `REQ-F-013`, `REQ-F-014`, `POS-003`, `BDD-001` | `setup POST resource status = 501, want 201` |
| TC-CTR-003 | `TestContract_POS004_BDD002_RedirectAndLatencyDEGRADED` | `REQ-API-004`, `REQ-F-008`, `REQ-F-011`, `POS-004`, `BDD-002` | `setup POST resource status = 501, want 201` |
| TC-CTR-004 | `TestContract_POS005_BDD003_TimeoutAndRedirectLimitDOWN` | `REQ-API-004`, `REQ-F-008`, `REQ-F-012`, `REQ-NF-004`, `POS-005`, `BDD-003` | `setup timeout resource status = 501, want 201` |
| TC-CTR-005 | `TestContract_NEG001_to_NEG006_AllErrorResponsesConformToOpenAPI` (11 підтестів) | `REQ-API-001..005`, `REQ-F-002..006`, `REQ-NF-006`, `NEG-001..006` | `status = 501` замість `400/201/422/404` + `api.response logged = 0, want >= 12` |

## 5. Питання для підтвердження людиною до переходу на Green

1. **`TC-API-014` (`GET /api/v1/resources?unknown_param=1` → `400 VALIDATION_ERROR`)**: підтвердити відхилення непідтримуваних query-параметрів для `listResources` (узгоджено зі `spec/openapi.yaml` 400 Bad Request).
2. **`store.ErrResultNotFound`**: підтвердити обгортання `domain.ErrNotFound`, щоб `GET .../results` повертав `404 RESOURCE_NOT_FOUND` із повідомленням про відсутність результатів (`docs/api_design.md §3.1`).
3. **`TC-API-016` (panic recovery → `500` JSON без стек-трейсу)**: підтвердити формат відповіді (`timestamp`, `code`, `message` без витоку Go-деталей) і запис події рівня `ERROR` у системний логер.

## 6. Рішення людини

| Поле | Значення |
|---|---|
| Рішення | ☑ **`GO`** ☐ `REVISE` ☐ `STOP` |
| Статус `TEST-GATE (API)` | **ЗАТВЕРДЖЕНО (`GO`)** — дозвіл на перехід до Green-фази `internal/store` та `internal/api` (`TASK-025`, `TASK-027`) |
| Підпис / дата | `Roma363` (`romanbenza36@gmail.com`), 2026-12-17 |

### 6.1. Затверджені людиною відповіді на §5 та правила для Green-фази

1. **Невідомі query-параметри у `GET /api/v1/resources`** — відхиляти з `400 Bad Request` (`VALIDATION_ERROR`, `TC-API-014`) — **підтверджено**.
2. **`store.ErrResultNotFound`** (обгортає `domain.ErrNotFound`) для `GET /api/v1/resources/{id}/results` до першої перевірки → `404 Not Found` (`RESOURCE_NOT_FOUND` з інформативним `message`, `docs/api_design.md §3.1`) — **підтверджено**.
3. **Формат `500` у `WithRecovery`** — єдина JSON-структура `ErrorResponse` без стек-трейсів і внутрішніх деталей Go (`REQ-API-005`, `TC-API-016`) + запис події рівня `ERROR` у системний логер — **підтверджено**.
