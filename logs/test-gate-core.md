# Протокол `[STOP — HUMAN TEST-GATE (Core)]` — Етап 1 + RED-фаза Етапу 2A

> **Статус документа:** **ЗАТВЕРДЖЕНО ЛЮДИНОЮ (`GO`, 2026-12-17)**. Закриває `TASK-002` (Етап 1 — Architecture & Test Strategy Gate) та `[STOP — HUMAN TEST-GATE (Core)]` (RED-фазу Етапу 2A).
> `PLAN.md` у Git не додавався (`.git/info/exclude`); `git push` не виконувався.

## 1. Метадані

| Поле | Значення |
|---|---|
| Проєкт | GoUptime (`github.com/Roma363/gouptime-pis`) |
| Гілка | `feature/lab5-gouptime-implementation` (HEAD `a8fbe88`) |
| Середовище | WSL2, Linux bash, `go1.26.2 linux/amd64`, `CGO_ENABLED=1` |
| Охоплення | Етап 1 (структура пакетів, інтерфейси, заглушки) + RED Етапу 2A — ядро без REST API: `domain`, `config`, `logger`, `probe`, `reporter`, `scheduler`, інтеграційні тести ядра |
| Задачі плану | `TASK-001` (матриця тестів), `TASK-002` (Architecture & Test Strategy Gate), `TASK-003`, `TASK-005`, `TASK-007`, `TASK-010`, `TASK-012`, `TASK-014`, `TASK-016`, `TASK-022` (Red) |
| Поза охопленням | `internal/store`, `internal/api`, REST API (`TASK-024..030`), реальний `cmd/gouptime` (Ітерація 2.5) |
| Дата | 2026-12-17 |
| Рішення людини | **GO** (підтверджено людиною, 2026-12-17) |

## 2. Етап 1 — архітектура (для `TASK-002`)

### 2.1. Створена структура

```text
cmd/gouptime/main.go            # stub: друкує в stderr "not implemented", exit 1
internal/domain/models.go       # Resource, CheckResult (7 полів), AvailabilityStatus, константи 10/2000/800/3, ErrConfig…
internal/domain/evaluator.go    # stub EvaluateStatus(...) -> ""
internal/config/loader.go       # stub LoadFile / Parse -> (nil, ErrNotImplemented)
internal/config/validator.go    # ConfigError{Index, Field, Reason}, Unwrap -> domain.ErrConfig
internal/logger/logger.go       # stub New(Config) -> Nop-логер; stub Event(...); константи component/event
internal/probe/prober.go        # Prober interface; HTTPProber (WithTransport, WithLogger); stub Check -> CheckResult{}
internal/reporter/jsonl.go      # Reporter interface; JSONLReporter (NewJSONL, NewStdout); stub Report -> nil
internal/scheduler/scheduler.go # Scheduler (New, Start, AddResource, RemoveResource, Wait; WithLogger, WithIntervalUnit); stubs
tests/core_pipeline_test.go     # black-box інтеграція ядра
```

- Залежності: **лише стандартна бібліотека** (`net/http`, `log/slog`, `encoding/json`, `context`, `sync`); `go.mod` не змінювався (`RISK-011`).
- Out-of-Scope (`RISK-015`): немає БД, UI, дискового стану, ICMP/TCP, retries, нотифікацій.
- Потоки виводу: `stdout` — лише `reporter` (JSONL); `logger` — лише `stderr`/`--log-file`.
- `src/probe.go` (прототип ЛР №1) **залишено без змін** — видалення заплановане на Green Ітерації 2.1 (рішення №7 Етапу 0).

### 2.2. Ключові контракти, що потребують схвалення

| Контракт | Обґрунтування |
|---|---|
| `domain.EvaluateStatus(httpCode int, latencyMs int64, warningThresholdMs, timeoutMs int, checkErr error) AvailabilityStatus` | Чиста функція `REQ-F-010..012`; `checkErr != nil` завжди `DOWN`. |
| `config.LoadFile(path) ([]domain.Resource, error)`, `config.Parse([]byte)` | Будь-яка помилка → `errors.Is(err, domain.ErrConfig)`, `resources == nil`. |
| `*config.ConfigError{Index, Field, Reason}` | Тести перевіряють **саме те правило**, що спрацювало (індекс ресурсу + JSON-поле) — захист `RISK-009`. |
| `probe.New(opts...)`, `Prober.Check(ctx, r) CheckResult` | `WithTransport` — для `httptest.NewTLSServer`; `WithLogger` — події `probe.*`. |
| `reporter.NewJSONL(w)`, `NewStdout()`, `Report(res) error` | Помилка writer-а повертається викликачу. |
| `scheduler.New(p, r, opts...)`, `Start/AddResource/RemoveResource/Wait` | `WithIntervalUnit(d)` — **тестовий шов** (production `time.Second`), щоб тести інтервалів тривали мілісекунди. |
| `logger.New(Config{Stderr, FilePath, Level}) (*slog.Logger, close, error)`, `logger.Event(l, level, component, event, args...)` | Обов'язкові ключі запису: `time` (UTC `Z`), `level`, `msg`, `component`, `event`. `Stderr == nil` → `os.Stderr`. |

## 3. Verify Red — команди та підсумок

```bash
go vet ./...                                   # OK
go test -v -count=1 ./...        > /tmp/gouptime/red-v.log     2>&1   # exit 1
go test -v -race -count=1 ./...  > /tmp/gouptime/red-race.log  2>&1   # exit 1
```

Повний журнал `-race`: [test-gate-core-red.log](test-gate-core-red.log).

| Показник | Значення |
|---|---|
| Помилки компіляції / `go vet` | **0** (усі 7 тестових пакетів зібрано) |
| Паніки / `DATA RACE` | **0** / **0** |
| Нових top-level тестів | 73 (70 `FAIL`, 3 `PASS` — guard-тести, див. §5) |
| `FAIL` (top-level + підтести) | 164 |
| Наявні `tests/openapi_contract_test.go` (Етап 0) | 5/5 `PASS` — регресії немає |
| Пакети | `config`, `domain`, `logger`, `probe`, `reporter`, `scheduler`, `tests` — `FAIL` |

Усі падіння — **assertion-помилки** через заглушки: `not implemented (TDD RED stub)` замість `ConfigError`, статус `""` замість `UP/DEGRADED/DOWN`, `0` рядків JSONL / логів, `0` перевірок у scheduler.

## 4. Таблиця: ID тесту → REQ-ID → причина падіння

### 4.1. `internal/domain/evaluator_test.go`

| ID | Тест | REQ / BDD / RISK | Причина падіння (RED) |
|---|---|---|---|
| TC-DOM-001 | `TestEvaluateStatus_LatencyBoundaries` (0, **800**, **801**, **2000**, **2001**, 60000) | `REQ-F-010..012`, `RISK-001`, `RISK-008` | `EvaluateStatus(200, 0, …) = "", want "UP"` |
| TC-DOM-002 | `TestEvaluateStatus_HTTPCodeBoundaries` (100, **199**, **200**, 204, 304, **399**, **400**, 404, **500**, 503) | `REQ-F-010`, `REQ-F-012`, `RISK-008` | `EvaluateStatus(199, …) = "", want "DOWN"` |
| TC-DOM-003 | `TestEvaluateStatus_ErrorsAreDown` (network / timeout / redirect error, code 0) | `REQ-F-012`, `REQ-F-008`, `BDD-003` | `= "", want "DOWN"` |
| TC-DOM-004 | `TestEvaluateStatus_BDDScenarios` (650→UP, 1200→DEGRADED, timeout/redirect→DOWN) | `BDD-001`, `BDD-002`, `BDD-003` | `= "", want "UP"` |
| TC-DOM-005 | `TestEvaluateStatus_UsesResourceThresholds` (100/101/300/301 при 100/300) | `REQ-F-010..012`, `RISK-009` | `= "", want "UP"` |
| TC-DOM-006 | `TestEvaluateStatus_AlwaysInStableSet` | `REQ-NF-007` | `= "", want one of UP/DEGRADED/DOWN` |

### 4.2. `internal/config/config_test.go`

| ID | Тест | REQ / RISK | Причина падіння (RED) |
|---|---|---|---|
| TC-CFG-001 | `TestLoadFile_MissingFile_ConfigError` | `REQ-F-001` | `expected errors.Is(err, domain.ErrConfig), got: not implemented` |
| TC-CFG-002 | `TestLoadFile_UnreadableFile_ConfigError` (chmod 000) | `REQ-F-001` | те саме |
| TC-CFG-003 | `TestLoadFile_PathIsDirectory_ConfigError` | `REQ-F-001` | те саме |
| TC-CFG-004 | `TestLoadFile_MalformedJSON_ConfigError` (порожній, обрізаний, кома, масив, сміття) | `REQ-F-001` | те саме |
| TC-CFG-005 | `TestLoadFile_ResourcesMissingOrNull_ConfigError` | `REQ-F-002` | те саме |
| TC-CFG-006 | `TestLoadFile_EmptyOrMissingIDOrURL_ConfigError` (missing / `""` / `null`) | `REQ-F-002` | те саме |
| TC-CFG-007 | `TestLoadFile_InvalidSecondResource_FailsWhole` (`resources[1].url`) | `REQ-F-002`, `REQ-NF-006` | те саме |
| TC-CFG-008 | `TestLoadFile_DuplicateID_ConfigError` (`resources[2].id`) | `REQ-F-003` | те саме |
| TC-CFG-009 | `TestLoadFile_InvalidURL_ConfigError` (`ftp`, `file`, `ws`, без схеми, без хоста, синтаксис) | `REQ-F-004` | те саме |
| TC-CFG-010 | `TestLoadFile_ValidHTTPAndHTTPSURLs_Accepted` | `REQ-F-004` | `LoadFile returned unexpected error: not implemented` |
| TC-CFG-011 | `TestLoadFile_DefaultsApplied` (**10 / 2000 / 800**) | `REQ-F-005` | те саме |
| TC-CFG-012 | `TestLoadFile_DefaultsPerField` | `REQ-F-005` | те саме |
| TC-CFG-013 | `TestLoadFile_MultipleResourcesPreserveOrder` | `REQ-F-002` | те саме |
| TC-CFG-014 | `TestLoadFile_NullNumericFields_ConfigError` (`null` × 3 поля) | `REQ-F-006`, `RISK-013` | `expected errors.Is(err, domain.ErrConfig)…` |
| TC-CFG-015 | `TestLoadFile_NonPositiveNumericFields_ConfigError` (`0`, `-1`, `-5` × 3 поля) | `REQ-F-006` | те саме |
| TC-CFG-016 | `TestLoadFile_WarningNotLessThanTimeout_ConfigError` (`==`, `>`, взаємодія з дефолтами `500/800`, `800/800`, `2000/2000`) | `REQ-F-006`, `NEG-005` | те саме |
| TC-CFG-017 | `TestLoadFile_WarningJustBelowTimeout_Accepted` (`timeout=801`, дефолт `800`) | `REQ-F-006` | `LoadFile returned unexpected error` |
| TC-CFG-018 | `TestLoadFile_WrongTypes_ConfigError` (`"2000"`, `1.5`, `42`, `true`) | `REQ-F-006` | `expected errors.Is(err, domain.ErrConfig)…` |
| TC-CFG-019 | `TestLoadFile_UnknownFields_ConfigError` (`retries`, `database`) | `REQ-F-006`, `RISK-015` | те саме |
| TC-CFG-020 | `TestParse_ValidAndInvalid` | `REQ-F-005`, `REQ-F-006` | `Parse valid: res=[] err=not implemented` |
| TC-CFG-021 | `TestLoadFile_InvalidConfig_NoHTTPRequests` (лічильник `httptest` = 0) | `REQ-NF-006`, `RISK-004` | `expected errors.Is(err, domain.ErrConfig)…` |

### 4.3. `internal/probe/prober_test.go` (локальні `httptest`-сервери)

| ID | Тест | REQ / BDD / RISK | Причина падіння (RED) |
|---|---|---|---|
| TC-PRB-001 | `TestCheck_OK_UP_FullResult` (1 GET, id/url, UTC timestamp, latency) | `REQ-F-007`, `REQ-F-010`, `REQ-F-014`, `BDD-001` | `status = "", want "UP"` (порожній `CheckResult`, 0 запитів) |
| TC-PRB-002 | `TestCheck_ServerError_DOWN_NoRetry` (400/404/500/503, рівно 1 запит) | `REQ-F-007`, `REQ-F-012` | `status = "", want "DOWN"` |
| TC-PRB-003 | `TestCheck_SlowWithinTimeout_DEGRADED` (250 мс при 100/1500) | `REQ-F-011`, `RISK-002` | `status = "", want "DEGRADED"` |
| TC-PRB-004 | `TestCheck_Timeout_DOWN_Code0_Cancelled` (300 мс, ≤ timeout+400 мс, 1 запит) | `REQ-NF-004`, `REQ-F-012`, `BDD-003` | `status = "", want "DOWN"` |
| TC-PRB-005 | `TestCheck_ConnectionRefused_DOWN_Code0` | `REQ-F-012` | `status = "", want "DOWN"` |
| TC-PRB-006 | `TestCheck_ConnectionReset_DOWN_Code0_NoRetry` (hijack+close) | `REQ-F-007`, `REQ-F-012` | `status = "", want "DOWN"` |
| TC-PRB-007 | `TestCheck_HTTPS_UP` (`NewTLSServer`) | `REQ-F-007` | `status = "", want "UP"` |
| TC-PRB-008 | `TestCheck_BodyIndependence` (empty / JSON "DOWN" / HTML / 2 МБ) | `REQ-NF-008` | `status = "", want "UP"` |
| TC-PRB-009 | `TestCheck_RedirectsUpToLimit_FinalResponse` (0/1/2/3 редиректи 301/302/307) | `REQ-F-008`, `RISK-005` | `status = "", want "UP"` |
| TC-PRB-010 | `TestCheck_RedirectToServerError_UsesFinalCode` (301→500 → `http_code=500`) | `REQ-F-008`, `REQ-F-012` | `status = "", want "DOWN"` |
| TC-PRB-011 | `TestCheck_BDD002_RedirectThenSlow_DEGRADED` | `BDD-002` | `status = "", want "DEGRADED"` |
| TC-PRB-012 | `TestCheck_FourRedirects_DOWN_Code0` (4-й не виконується, ≤ 4 запити) | `REQ-F-008`, `BDD-003` | `status = "", want "DOWN"` |
| TC-PRB-013 | `TestCheck_RedirectLoop_DOWN_Code0` (A→B→A, ≤ 4 запити, < 1 с) | `REQ-F-008`, `BDD-003` | `status = "", want "DOWN"` |
| TC-PRB-014 | `TestCheck_ContextCancelled_AbortsImmediately` | `REQ-F-015`, `RISK-006` | `cancelled check = {…}, want DOWN, http_code=0, non-empty error` |
| TC-PRB-015 | `TestCheck_LogsProbeEvents` (`probe.start/redirect/completed`) | PLAN §3.3, `TASK-022` | `status = "", want UP` + відсутні події |
| TC-PRB-016 | `TestCheck_ConcurrentUse_RaceFree` (20 горутин) | `REQ-NF-002`, `RISK-003` | `concurrent checks UP = 0, want 20` |

### 4.4. `internal/logger/logger_test.go`

| ID | Тест | REQ / RISK | Причина падіння (RED) |
|---|---|---|---|
| TC-LOG-001 | `TestEvent_JSONFormat_UTC` (`time.Local=EET` → `Z`) | PLAN §3.3, `TASK-022` | `expected exactly 1 log record, got 0` |
| TC-LOG-002 | `TestEvent_LevelFiltering` | PLAN §3.3 | `expected 2 records (WARN, ERROR), got 0` |
| TC-LOG-003 | `TestNew_WritesToStderrAndFile` | PLAN §3.3 (`--log-file`) | `read log file: … no such file or directory` |
| TC-LOG-004 | `TestNew_FileAppends` | PLAN §3.3 | `expected existing line preserved + 1 new record` |
| TC-LOG-005 | `TestNew_InvalidFilePath_Error` | Fail-Fast логера | `expected error for unopenable log file` |
| TC-LOG-006 | `TestLogger_NeverWritesToStdout` | `REQ-F-013`, `REQ-NF-003` | `expected 4 records in stderr writer, got 0` |
| TC-LOG-007 | `TestNew_NilStderr_DefaultsToStderrNotStdout` | `REQ-F-013` | `default logger must write to os.Stderr, got ""` |
| TC-LOG-008 | `TestEvent_ConcurrentWrites_NoInterleaving` (50×20) | `RISK-003` | `expected 1000 records, got 0` |

### 4.5. `internal/reporter/jsonl_test.go`

| ID | Тест | REQ / RISK | Причина падіння (RED) |
|---|---|---|---|
| TC-REP-001 | `TestReport_SingleLineSevenFields` | `REQ-F-013`, `BDD-001` | `expected exactly 1 line, got 0` |
| TC-REP-002 | `TestReport_TimestampRFC3339UTC` (вхід `+02:00` → `…Z`) | `REQ-F-014` | `expected 1 line, got 0` |
| TC-REP-003 | `TestReport_DownResultKeepsZeroAndError` | `REQ-F-013`, `BDD-003` | `expected 1 line, got 0` |
| TC-REP-004 | `TestReport_EscapesSpecialCharacters` (`\n`, `"`) | `REQ-NF-003` | `got 0 lines` |
| TC-REP-005 | `TestReport_OneLinePerCall` | `REQ-F-013` | `expected 5 lines, got 0` |
| TC-REP-006 | `TestReport_WriterErrorPropagated` | PLAN §3.3 (ERROR при збої stdout) | `expected writer error to be propagated, got <nil>` |
| TC-REP-007 | `TestReport_ConcurrentWrites_NoInterleaving` (50×20, не потокобезпечний chunky-writer) | `REQ-NF-003`, `RISK-003`, `RISK-014` | `expected 1000 lines, got 0` |
| TC-REP-008 | `TestNewStdout_WritesToStdout` | `REQ-F-013` | `expected 1 JSONL line in stdout, got ""` |

### 4.6. `internal/scheduler/scheduler_test.go` (fake Prober/Reporter, `WithIntervalUnit(20ms)`)

| ID | Тест | REQ / RISK | Причина падіння (RED) |
|---|---|---|---|
| TC-SCH-001 | `TestScheduler_SlowResourceDoesNotBlockFast` | `REQ-NF-002`, `RISK-016` | `fast resource checked 0 times …, want >= 5` |
| TC-SCH-002 | `TestScheduler_IndividualIntervals` (1 vs 5) | `REQ-F-009` | `interval=1 … checked 0 times, want >= 15` |
| TC-SCH-003 | `TestScheduler_EachCheckReportedOnceUnchanged` (DOWN→UP→DEGRADED) | `REQ-F-009`, `REQ-F-013` | `expected >= 3 checks in 300ms, got 0` |
| TC-SCH-004 | `TestScheduler_ShutdownCancelsActiveChecksImmediately` (< 300 мс, ctx observed, 0 нових) | `REQ-F-015`, `REQ-NF-005`, `RISK-006` | `precondition: hanging check never started` |
| TC-SCH-005 | `TestScheduler_NoGoroutineLeak` | `REQ-NF-002`, `RISK-006` | `expected >= 10 goroutines while running, got 2` |
| TC-SCH-007 | `TestScheduler_AddResourceAfterStart` | `REQ-NF-002` (підготовка `REQ-API-002`) | `dynamically added resource checked 0 times` |
| TC-SCH-008 | `TestScheduler_RemoveResourceStopsOnlyThatWorker` | `REQ-F-009` (підготовка `REQ-API-003`) | `precondition: 'drop' was never checked` |
| TC-SCH-009 | `TestScheduler_LogsLifecycleEvents` | PLAN §3.3 | `worker.started events = 0, want 2` |

### 4.7. `tests/core_pipeline_test.go` (black-box інтеграція ядра)

| ID | Тест | REQ / BDD / RISK | Причина падіння (RED) |
|---|---|---|---|
| TC-INT-001 | `TestCorePipeline_StdoutJSONLIsolatedFromSystemLogs` (UP/DOWN/DEGRADED сервери) | `REQ-F-013`, `REQ-NF-002`, `REQ-NF-003`, `BDD-001..003` | `LoadFile valid config: not implemented` |
| TC-INT-002 | `TestCorePipeline_FailFast_InvalidConfig_NoHTTPRequests` | `REQ-F-003`, `REQ-NF-006`, `RISK-004` | `expected ConfigError for duplicate id, got err=not implemented` |
| TC-INT-003 | `TestCorePipeline_GracefulShutdownCancelsInFlightHTTP` | `REQ-F-015`, `REQ-NF-004`, `RISK-006` | `precondition: no HTTP check reached the server within 2s` |

## 5. Тести, що проходять уже зараз (не RED — guard-тести)

| ID | Тест | Чому `PASS` |
|---|---|---|
| TC-DOM-007 | `TestDomainConstants` | Фіксує значення констант SRS (`UP/DEGRADED/DOWN`, `10/2000/800`, `3`), що є частиною скелета Етапу 1 — захист від регресії. |
| TC-CFG-022 | `TestConfigError_Contract` | Перевіряє контракт типу помилки (`Unwrap → ErrConfig`), визначеного на Етапі 1. |
| TC-SCH-006 | `TestScheduler_EmptyResources_ShutdownOK` | Заглушка `Wait()` повертається одразу; тест захищає від зависання після реалізації. |

## 6. Відповідність ризикам

> [!NOTE]
> У запиті граничні значення позначено як `RSK-004`, а JSONL — як `RSK-001`. У чинному `docs/risk_register.md`: межі статусів — **`RISK-001`**, передчасний запуск перевірок (Fail-Fast) — **`RISK-004`**, конкурентний JSONL — **`RISK-003` / `RISK-014`**. Протокол використовує нумерацію реєстру.

| Ризик | Тести |
|---|---|
| `RISK-001` межі часу | TC-DOM-001, TC-DOM-005, TC-PRB-003 |
| `RISK-002` latency | TC-PRB-001, TC-PRB-003, TC-PRB-004 |
| `RISK-003` / `RISK-014` гонитва / JSONL | TC-REP-001..008, TC-LOG-008, TC-PRB-016, TC-INT-001; усе під `-race` |
| `RISK-004` Fail-Fast | TC-CFG-021, TC-INT-002 |
| `RISK-005` редиректи | TC-PRB-009..013 |
| `RISK-006` timeout / shutdown | TC-PRB-004, TC-PRB-014, TC-SCH-004, TC-SCH-005, TC-INT-003 |
| `RISK-008` / `RISK-009` oracle | Явні приклади замість формул; перевірка `ConfigError.Field/Index`; власні пороги (TC-DOM-005) |
| `RISK-013` валідація | TC-CFG-005..009, TC-CFG-014..019 |
| `RISK-016` паралельність | TC-SCH-001, TC-SCH-002 |

## 7. Відкриті питання для людини (рішення до Green)

1. **`"resources": []`** — валідна конфігурація (ресурси можна додати через API) чи `ConfigError`? Зараз **не тестується**.
2. **`id` з одних пробілів** (`"   "`) — вважати порожнім? Зараз **не тестується**.
3. **Перша перевірка** — одразу після `Start` чи після першого інтервалу? Тести навмисно толерантні до обох варіантів.
4. **Overlap** (перевірка довша за інтервал, `RISK-016`) — пропускати тік чи запускати паралельно? Тести це не фіксують.
5. **Кінцевий 3xx** (напр. `304`) → `UP` за формальним правилом `[200,400)` (TC-DOM-002) — підтвердити.
6. **Код `0` без помилки** → `DOWN` (захисне правило, TC-DOM-003) — підтвердити.
7. **Невідомі поля в `config.json`** → `ConfigError` (TC-CFG-019; PLAN 2.1.1 / `additionalProperties: false`; у SRS явно не сказано) — підтвердити.
8. Схвалити тестовий шов **`scheduler.WithIntervalUnit`** та контракт **`ConfigError{Index, Field, Reason}`**.
9. Тести з таймінгами (TC-SCH-001/002, TC-PRB-004) мають допуски; за флейків під навантаженням WSL2 допуски розширюються лише з рішенням Gate.
10. Етап 1 (`TASK-002`) закривається цим самим протоколом чи окремим `logs/architecture-test-strategy-gate.md`?

## 8. Рішення людини

| Поле | Значення |
|---|---|
| Рішення | ☑ **`GO`** ☐ `REVISE` ☐ `STOP` |
| Статус `TASK-002` та `TEST-GATE (Core)` | **ЗАТВЕРДЖЕНО (`GO`)** — дозвіл на перехід до Green-фази ядра |
| Підпис / дата | `Roma363` (`romanbenza36@gmail.com`), 2026-12-17 |

### 8.1. Затверджені людиною відповіді на §7 та правила для Green-фази

1. **`"resources": []`** — валідна конфігурація (відсутній ключ `resources` або `null` залишаються `ConfigError`).
2. **`id` з одних пробілів (`"   "`)** — відхиляти як `ConfigError` (`strings.TrimSpace(id) == ""`).
3. **Перша перевірка** — виконується одразу після `Start` / `AddResource`, далі періодично за інтервалом.
4. **Overlap (`RISK-016`)** — без паралельних дублікатів для одного ресурсу (послідовно в межах одного воркера; пропущені тіки не накопичуються).
5. **Кінцевий `3xx` (напр. `304`)** → `UP` за правилом `[200, 400)` — підтверджено.
6. **Код `0` без помилки** → `DOWN` — підтверджено.
7. **Невідомі поля в `config.json`** → `ConfigError` — підтверджено.
8. **`scheduler.WithIntervalUnit` та `ConfigError{Index, Field, Reason}`** — схвалено.
9. **Допуски таймінгів у WSL2** — схвалено.
10. **Закриття Етапу 1 (`TASK-002`)** — закривається цим самим протоколом `logs/test-gate-core.md`.
11. **Додаткове правило для Green (`scheduler` + shutdown):** якщо контекст воркера або shutdown скасовано під час виконання `Check` (`ctx.Err() != nil`), `scheduler` **не репортить** перервану перевірку в `stdout` (запобігає помилковому запису `DOWN` у `TC-INT-001` під час зупинки сервісу).

### 8.2. Локальний коміт після `GO` (без `Co-Authored-By`, без `--author`, без `git push`)

```bash
git status --short            # PLAN.md відсутній
git add cmd internal tests/core_pipeline_test.go logs/test-gate-core.md logs/test-gate-core-red.log
git commit -m "test: add core skeleton stubs, failing tests and approve core TEST-GATE (TASK-001, TASK-002, TASK-003, TASK-005, TASK-007, TASK-010, TASK-012, TASK-014, TASK-016, TASK-022)"
git log -1 --format="%H | %an <%ae> | %s%n%b"
```
