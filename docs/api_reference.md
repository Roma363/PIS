# GoUptime — Технічний довідник архітектури, Go API та REST API (`v1.1.0`)

> **Призначення:** Довідник для супроводу та інтеграції мікросервісу `GoUptime` (`module github.com/Roma363/gouptime-pis`, Go `1.26.2`, `0` зовнішніх залежностей).  
> **Синхронізовано з:** [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.1.0`), [`spec/srs.md`](../spec/srs.md), [`spec/addendum_001.md`](../spec/addendum_001.md) та виводом `go doc -all` для всіх 9 виробничих пакетів.

---

## 1. Архітектура та граф залежностей пакетів

GoUptime побудований як однобінарний консольний мікросервіс без зовнішніх залежностей, зовнішніх СУБД, UI та алертів (`REQ-NF-001`, `REQ-NF-005`). Усі компоненти збираються через ін'єкцію залежностей у `cmd/gouptime/main.go`.

```mermaid
flowchart TD
    Main["cmd/gouptime (main)"]
    Cfg["internal/config"]
    Dom["internal/domain"]
    Log["internal/logger"]
    Prb["internal/probe"]
    Rep["internal/reporter"]
    Sch["internal/scheduler"]
    Str["internal/store"]
    API["internal/api"]

    Main --> Cfg
    Main --> Dom
    Main --> Log
    Main --> Prb
    Main --> Rep
    Main --> Sch
    Main --> Str
    Main --> API

    Cfg --> Dom
    Prb --> Dom
    Prb --> Log
    Rep --> Dom
    Sch --> Dom
    Sch --> Log
    Sch --> Prb
    Sch --> Rep
    Str --> Dom
    Str --> Log
    API --> Cfg
    API --> Dom
    API --> Log
    API --> Prb
    API --> Rep
    API --> Str
```

### Ролі пакетів

| Пакет | Файли | Відповідальність |
|---|---|---|
| `cmd/gouptime` | `main.go` | CLI-прапорці (`--config`, `--addr`, `--log-file`), `GOUPTIME_ADDR`, Fail-Fast старт, збірка компонентів, обробка `SIGINT`/`SIGTERM`, Graceful Shutdown. |
| `internal/domain` | `models.go`, `evaluator.go` | Незмінні доменні структури (`Resource`, `CheckResult`, `HealthSummary`), перелік `AvailabilityStatus`, константи дефолтів, чиста функція `EvaluateStatus`, `ParseAvailabilityStatus`, sentinel-помилки. |
| `internal/config` | `loader.go`, `validator.go` | Строгий Fail-Fast JSON-парсер (`LoadFile`, `Parse`, `ParseResource`, `ConfigError`), застосування дефолтів (`10`/`2000`/`800`), заборона `null` і невідомих полів, перевірка інваріанта `warning_threshold_ms < timeout_ms`. |
| `internal/logger` | `logger.go` | Централізований потокобезпечний JSON-логер поверх `log/slog` (`stderr` + опційний `--log-file`), UTC-мітки часу, каталог 7 компонентів і 23 подій. |
| `internal/probe` | `prober.go` | Виконання рівно одного HTTP/HTTPS GET на перевірку через `net/http`, тайм-аут через `context.WithTimeout`, ліміт до 3 редиректів із виявленням циклів, ігнорування тіла відповіді. |
| `internal/reporter` | `jsonl.go` | Потокобезпечний JSONL-запис 7-польного `CheckResult` у `os.Stdout` (або довільний `io.Writer`) під `sync.Mutex` із UTC RFC3339 `Z`. |
| `internal/scheduler` | `scheduler.go` | Незалежний планувальник «1 горутина на активний ресурс», динамічні `AddResource`/`RemoveResource`, негайна перша перевірка, коректна зупинка без фіктивного `DOWN`. |
| `internal/store` | `memory.go` | Потокобезпечне in-memory сховище `MemoryStore` (`sync.RWMutex`): CRUD ресурсів, `LastResult`, атомарні `ListByStatus` і `Summary` (`Total == Up + Degraded + Down + Pending`). |
| `internal/api` | `server.go`, `handlers.go`, `errors.go`, `middleware.go` | HTTP REST API `/api/v1` (7 операцій OpenAPI `v1.1.0`), плоска модель `ErrorResponse`, middleware `WithLogging` та `WithRecovery`. |

---

## 2. Потоки даних, конкурентність і Graceful Shutdown

### 2.1. Розділення потоків виводу

- **`stdout` (виключно дані перевірок):** пишеться лише через `reporter.NewStdout()` (`JSONLReporter`). Кожен рядок — валідний JSON-об'єкт `CheckResult` із рівно 7 полями. Жодні системні логи чи повідомлення CLI туди не потрапляють (`REQ-F-013`, `REQ-NF-003`).
- **`stderr` та `--log-file` (системні події):** усі події `internal/logger` (формат JSON `log/slog`), довідка `flag.FlagSet` і повідомлення фатальних помилок ініціалізації пишуться в `stderr` і (за наявності `--log-file`) синхронно дублюються у файл із правами `0600`.

### 2.2. Модель конкурентності

| Механізм | Де застосовано | Гарантія |
|---|---|---|
| 1 горутина на ресурс + окремий `context.CancelFunc` | `internal/scheduler/scheduler.go` | Повільна перевірка одного ресурсу не блокує інші (`REQ-NF-002`); `RemoveResource` зупиняє лише цільовий воркер. |
| Єдиний `sync.RWMutex` на `resources` і `results` | `internal/store/memory.go` | Атомарний зріз `Summary()` (`Total == Up + Degraded + Down + Pending`) та узгоджений `ListByStatus()` під єдиним `RLock` (`REQ-ADD-004`). |
| `sync.Mutex` навколо `io.Writer.Write` | `internal/reporter/jsonl.go`, `internal/logger/logger.go` | Непошкоджені JSONL-рядки `stdout` (`REQ-NF-003`) і цілісні JSON-рядки системних логів. |
| `sync.Once` | `logger.New` (`closeFn`), `scheduler.Wait` | Ідемпотентне закриття лог-файлу та одноразова подія `scheduler.shutdown.complete`. |
| Обмеження тіла HTTP-запиту (`1 MiB`) | `internal/api/handlers.go` (`maxRequestBodyBytes`) | Захист пам'яті при `POST /api/v1/resources`. |

### 2.3. Послідовність запуску та Graceful Shutdown

1. Парсинг прапорців (`--config`, `--addr`, `--log-file`, `GOUPTIME_ADDR`). Помилка прапорців → код виходу `2`; `--help` → код `0`.
2. Ініціалізація `logger.New` (якщо `--log-file` невідкривний → Fail-Fast, код `1`).
3. **Fail-Fast валідація:** `config.LoadFile(*cfgPath)` та заповнення `MemoryStore` до `net.Listen` і до будь-яких HTTP-запитів. Помилка → код `1`, `0` байт у `stdout`.
4. `net.Listen("tcp", *addr)` → створення `HTTPProber`, `JSONLReporter`, `Scheduler` (через обгортку `storingReporter`, яка спершу оновлює `MemoryStore.SaveResult`, а потім пише JSONL у `stdout`) та `api.NewHandler`.
5. `sched.Start(runCtx, resources)` і запуск `http.Server.Serve(ln)` (`ReadHeaderTimeout: 5s`).
6. При отриманні `SIGINT` або `SIGTERM` (або фатальної помилки `Serve`):
   - `cancelRun()` негайно скасовує `runCtx` усіх активних воркерів (перевірки, перервані скасуванням без HTTP-відповіді, не емітять фіктивний `DOWN`);
   - `httpSrv.Shutdown(shutdownCtx)` із тайм-аутом `5s` завершує активні REST-запити;
   - `sched.Wait()` дочікується повного виходу всіх горутин-воркерів;
   - `defer closeLog()` закриває лог-файл; стан на диск не зберігається; процес завершується з кодом `0`.

---

## 3. REST API довідник `/api/v1` (`spec/openapi.yaml` `v1.1.0`)

### 3.1. Зведена таблиця операцій (7 маршрутів)

| Метод та шлях | `operationId` | Параметри | Коди відповідей | Побічні ефекти |
|---|---|---|---|---|
| `GET /api/v1/resources` | `listResources` | Query: `status` (optional: `UP` \| `DEGRADED` \| `DOWN`, регістрозалежно) | `200` (`Resource[]`), `400` (`VALIDATION_ERROR`) | Read-only; `0` probe-запитів, `0` байт у `stdout`. |
| `POST /api/v1/resources` | `createResource` | Body: `ResourceCreateRequest` (до `1 MiB`) | `201` (`Resource`), `400` (`VALIDATION_ERROR`), `409` (`DUPLICATE_RESOURCE_ID`), `422` (`CONFIG_ERROR`) | Зберігає ресурс у `MemoryStore` та запускає воркер у `Scheduler`. |
| `GET /api/v1/resources/{id}` | `getResourceById` | Path: `id` | `200` (`Resource`), `404` (`RESOURCE_NOT_FOUND`) | Read-only. |
| `DELETE /api/v1/resources/{id}` | `deleteResource` | Path: `id` | `204` (порожнє тіло), `404` (`RESOURCE_NOT_FOUND`) | Видаляє ресурс і `LastResult` із `MemoryStore`, зупиняє воркер у `Scheduler`. |
| `POST /api/v1/resources/{id}/checks` | `runResourceCheck` | Path: `id` | `200` (`CheckResult`), `404` (`RESOURCE_NOT_FOUND`) | Виконує синхронний HTTP GET, оновлює `LastResult` у `MemoryStore`, пише 1 JSONL-рядок у `stdout`. |
| `GET /api/v1/resources/{id}/results` | `getResourceLastResult` | Path: `id` | `200` (`CheckResult`), `404` (`RESOURCE_NOT_FOUND`) | Read-only; повертає `404`, якщо ресурс не існує або ще не має жодного завершеного `CheckResult`. |
| `GET /api/v1/summary` | `getHealthSummary` | Query-параметри заборонені | `200` (`HealthSummary`), `400` (`VALIDATION_ERROR`) | Read-only; `0` probe-запитів, `0` байт у `stdout`. |

### 3.2. JSON-схеми та контракти

- **`Resource`** (`additionalProperties: false`, усі 5 полів required): `id` (`string`), `url` (`string`), `interval_seconds` (`int >= 1`), `timeout_ms` (`int >= 1`), `warning_threshold_ms` (`int >= 1`, `< timeout_ms`).
- **`ResourceCreateRequest`** (`additionalProperties: false`, required: `id`, `url`): опційні `interval_seconds` (`10`), `timeout_ms` (`2000`), `warning_threshold_ms` (`800`); `null` заборонено.
- **`AvailabilityStatus`**: enum `{"UP", "DEGRADED", "DOWN"}`.
- **`CheckResult`** (`additionalProperties: false`, рівно 7 полів required): `timestamp` (RFC3339 UTC `Z`), `id`, `url`, `status`, `http_code` (`>= 0`), `latency_ms` (`>= 0`), `error` (`string`).
- **`HealthSummary`** (`additionalProperties: false`, 5 полів required): `total`, `up`, `degraded`, `down`, `pending` (усі `int >= 0`, `total == up + degraded + down + pending`).
- **`ErrorResponse`** (`additionalProperties: false`, required: `timestamp`, `code`, `message`; optional: `details`): плоска структура верхнього рівня (без обгортки `error`).
- **`ErrorCode`**: `CONFIG_ERROR`, `VALIDATION_ERROR`, `DUPLICATE_RESOURCE_ID`, `RESOURCE_NOT_FOUND` (плюс внутрішній `INTERNAL_ERROR` при HTTP `500`).
- **`ErrorDetail`**: `field` (`string`), `issue` (`string`).

---

## 4. Довідник Go-пакетів (`go doc -all`)

Нижче наведено точний перелік усіх експортованих символів та сигнатур усіх 9 виробничих пакетів модуля `github.com/Roma363/gouptime-pis`.

### 4.1. `cmd/gouptime` (`package main`)

Виконуваний бінарник CLI (`go build ./cmd/gouptime`). Експортованих Go-символів не містить.
- **Прапорці:** `--config` (дефолт `"config.json"`), `--addr` (дефолт `GOUPTIME_ADDR` або `"127.0.0.1:8080"`), `--log-file` (дефолт `""`).
- **Коди завершення:** `0` (штатне завершення / `--help`), `1` (помилка логера / Fail-Fast конфігурації / TCP listen / HTTP-сервера), `2` (некоректні прапорці CLI).

### 4.2. `internal/domain`

```go
// Константи
const (
    DefaultIntervalSeconds    = 10
    DefaultTimeoutMs          = 2000
    DefaultWarningThresholdMs = 800
    MaxRedirects              = 3
)

// Sentinel-помилки
var (
    ErrConfig      = errors.New("config error")
    ErrDuplicateID = errors.New("duplicate resource id")
    ErrNotFound    = errors.New("resource not found")
)

// Типи, константи та функції
type AvailabilityStatus string

const (
    StatusUp       AvailabilityStatus = "UP"
    StatusDegraded AvailabilityStatus = "DEGRADED"
    StatusDown     AvailabilityStatus = "DOWN"
)

func EvaluateStatus(httpCode int, latencyMs int64, warningThresholdMs, timeoutMs int, checkErr error) AvailabilityStatus
func ParseAvailabilityStatus(raw string) (AvailabilityStatus, bool)

type CheckResult struct {
    Timestamp time.Time          `json:"timestamp"`
    ID        string             `json:"id"`
    URL       string             `json:"url"`
    Status    AvailabilityStatus `json:"status"`
    HTTPCode  int                `json:"http_code"`
    LatencyMs int64              `json:"latency_ms"`
    Error     string             `json:"error"`
}

type HealthSummary struct {
    Total    int `json:"total"`
    Up       int `json:"up"`
    Degraded int `json:"degraded"`
    Down     int `json:"down"`
    Pending  int `json:"pending"`
}

type Resource struct {
    ID                 string `json:"id"`
    URL                string `json:"url"`
    IntervalSeconds    int    `json:"interval_seconds"`
    TimeoutMs          int    `json:"timeout_ms"`
    WarningThresholdMs int    `json:"warning_threshold_ms"`
}
```

### 4.3. `internal/config`

```go
const DefaultPath = "config.json"

func LoadFile(path string) ([]domain.Resource, error)
func Parse(data []byte) ([]domain.Resource, error)
func ParseResource(data []byte) (domain.Resource, error)

type ConfigError struct {
    Index     int
    Field     string
    Reason    string
    Invariant bool
}
func (e *ConfigError) Error() string
func (e *ConfigError) Unwrap() error
```

### 4.4. `internal/logger`

```go
const (
    ComponentConfig    = "config"
    ComponentProbe     = "probe"
    ComponentReporter  = "reporter"
    ComponentScheduler = "scheduler"
    ComponentStore     = "store"
    ComponentAPI       = "api"
    ComponentLifecycle = "lifecycle"
)

const (
    EventConfigLoadStart             = "config.load.start"
    EventConfigLoadSuccess           = "config.load.success"
    EventConfigLoadFailed            = "config.load.failed"
    EventProbeStart                  = "probe.start"
    EventProbeRedirect               = "probe.redirect"
    EventProbeCompleted              = "probe.completed"
    EventSchedulerWorkerStarted      = "scheduler.worker.started"
    EventSchedulerWorkerStopped      = "scheduler.worker.stopped"
    EventSchedulerShutdownDone       = "scheduler.shutdown.complete"
    EventStoreResourceCreated        = "store.resource.created"
    EventStoreResourceDeleted        = "store.resource.deleted"
    EventStoreResultUpdated          = "store.result.updated"
    EventAPIRequest                  = "api.request"
    EventAPIResponse                 = "api.response"
    EventAPIValidationFailed         = "api.validation.failed"
    EventAPIPanicRecovered           = "api.panic.recovered"
    EventLifecycleStartup            = "lifecycle.startup"
    EventLifecycleSignalReceived     = "lifecycle.signal.received"
    EventLifecycleShutdownDone       = "lifecycle.shutdown.complete"
    EventLifecycleListenFailed       = "lifecycle.listen.failed"
    EventLifecycleServerFailed       = "lifecycle.server.failed"
    EventLifecycleHTTPShutdownFailed = "lifecycle.http_shutdown.failed"
    EventReporterWriteFailed         = "reporter.write.failed"
)

type Config struct {
    Stderr   io.Writer
    FilePath string
    Level    slog.Level
}

func New(cfg Config) (*slog.Logger, func() error, error)
func Event(l *slog.Logger, level slog.Level, component, event string, args ...any)
func Nop() *slog.Logger
```

### 4.5. `internal/probe`

```go
type Prober interface {
    Check(ctx context.Context, r domain.Resource) domain.CheckResult
}

type Option func(*HTTPProber)
func WithLogger(l *slog.Logger) Option
func WithTransport(rt http.RoundTripper) Option

type HTTPProber struct {
    // Has unexported fields.
}
func New(opts ...Option) *HTTPProber
func (p *HTTPProber) Check(ctx context.Context, r domain.Resource) domain.CheckResult
```

### 4.6. `internal/reporter`

```go
type Reporter interface {
    Report(res domain.CheckResult) error
}

type JSONLReporter struct {
    // Has unexported fields.
}
func NewJSONL(w io.Writer) *JSONLReporter
func NewStdout() *JSONLReporter
func (r *JSONLReporter) Report(res domain.CheckResult) error
```

### 4.7. `internal/scheduler`

```go
type Option func(*Scheduler)
func WithIntervalUnit(d time.Duration) Option
func WithLogger(l *slog.Logger) Option

type Scheduler struct {
    // Has unexported fields.
}
func New(p probe.Prober, r reporter.Reporter, opts ...Option) *Scheduler
func (s *Scheduler) Start(ctx context.Context, initial []domain.Resource)
func (s *Scheduler) AddResource(r domain.Resource)
func (s *Scheduler) RemoveResource(id string)
func (s *Scheduler) Wait()
```

### 4.8. `internal/store`

```go
var ErrResultNotFound = fmt.Errorf("%w: no check results yet", domain.ErrNotFound)

type ResourceStore interface {
    List() []domain.Resource
    ListByStatus(status domain.AvailabilityStatus) []domain.Resource
    Summary() domain.HealthSummary
    Get(id string) (domain.Resource, error)
    Create(r domain.Resource) error
    Delete(id string) error
    SaveResult(res domain.CheckResult)
    LastResult(id string) (domain.CheckResult, error)
}

type Option func(*MemoryStore)
func WithLogger(l *slog.Logger) Option

type MemoryStore struct {
    // Has unexported fields.
}
func NewMemory(opts ...Option) *MemoryStore
func (s *MemoryStore) List() []domain.Resource
func (s *MemoryStore) ListByStatus(status domain.AvailabilityStatus) []domain.Resource
func (s *MemoryStore) Summary() domain.HealthSummary
func (s *MemoryStore) Get(id string) (domain.Resource, error)
func (s *MemoryStore) Create(r domain.Resource) error
func (s *MemoryStore) Delete(id string) error
func (s *MemoryStore) SaveResult(res domain.CheckResult)
func (s *MemoryStore) LastResult(id string) (domain.CheckResult, error)
```

### 4.9. `internal/api`

```go
func NewHandler(
    st store.ResourceStore,
    sched ResourceScheduler,
    prober probe.Prober,
    rep reporter.Reporter,
    log *slog.Logger,
) http.Handler
func WithLogging(log *slog.Logger, next http.Handler) http.Handler
func WithRecovery(log *slog.Logger, next http.Handler) http.Handler

type ErrorCode string

const (
    CodeConfigError         ErrorCode = "CONFIG_ERROR"
    CodeValidationError     ErrorCode = "VALIDATION_ERROR"
    CodeDuplicateResourceID ErrorCode = "DUPLICATE_RESOURCE_ID"
    CodeResourceNotFound    ErrorCode = "RESOURCE_NOT_FOUND"
)

type ErrorDetail struct {
    Field string `json:"field"`
    Issue string `json:"issue"`
}

type ErrorResponse struct {
    Timestamp time.Time     `json:"timestamp"`
    Code      ErrorCode     `json:"code"`
    Message   string        `json:"message"`
    Details   []ErrorDetail `json:"details,omitempty"`
}

type ResourceScheduler interface {
    AddResource(r domain.Resource)
    RemoveResource(id string)
}
```

---

## 5. Каталог подій системного логера (`internal/logger`)

Кожен запис системного логера — це один JSON-рядок у `stderr` (і опційно у `--log-file`) із обов'язковими ключами `time` (RFC3339 UTC), `level`, `msg`, `component`, `event`.

| Компонент (`component`) | Константа Go | Подія (`event`) | Рівень | Додаткові поля |
|---|---|---|---|---|
| `config` | `EventConfigLoadStart` | `config.load.start` | `INFO` | `path` |
| `config` | `EventConfigLoadSuccess` | `config.load.success` | `INFO` | `path`, `resources_count` |
| `config` | `EventConfigLoadFailed` | `config.load.failed` | `ERROR` | `path`, `error`, опційно `id` |
| `probe` | `EventProbeStart` | `probe.start` | `INFO` | `id`, `url`, `timeout_ms` |
| `probe` | `EventProbeRedirect` | `probe.redirect` | `INFO` / `WARN` | `id`, `redirect_count`, опційно `to`, `reason` |
| `probe` | `EventProbeCompleted` | `probe.completed` | `INFO` (`UP`) / `WARN` (`DEGRADED`) / `ERROR` (`DOWN`) | `id`, `status`, `http_code`, `latency_ms`, `error` |
| `scheduler` | `EventSchedulerWorkerStarted` | `scheduler.worker.started` | `INFO` | `id`, `url`, `interval_seconds` |
| `scheduler` | `EventSchedulerWorkerStopped` | `scheduler.worker.stopped` | `INFO` | `id` |
| `scheduler` | `EventSchedulerShutdownDone` | `scheduler.shutdown.complete` | `INFO` | — |
| `store` | `EventStoreResourceCreated` | `store.resource.created` | `INFO` | `id`, `url`, `interval_seconds`, `timeout_ms`, `warning_threshold_ms` |
| `store` | `EventStoreResourceDeleted` | `store.resource.deleted` | `INFO` | `id` |
| `store` | `EventStoreResultUpdated` | `store.result.updated` | `INFO` | `id`, `status`, `http_code`, `latency_ms` |
| `api` | `EventAPIRequest` | `api.request` | `INFO` | `method`, `path` |
| `api` | `EventAPIResponse` | `api.response` | `INFO` (`<400`) / `WARN` (`4xx`) / `ERROR` (`5xx`) | `method`, `path`, `status_code`, `duration_ms`, опційно `resource_id`, `error_code` |
| `api` | `EventAPIValidationFailed` | `api.validation.failed` | `WARN` | `method`, `path`, `error_code`, опційно `details_count`, `message`, `resource_id` |
| `api` | `EventAPIPanicRecovered` | `api.panic.recovered` | `ERROR` | `method`, `path`, `panic` |
| `lifecycle` | `EventLifecycleStartup` | `lifecycle.startup` | `INFO` | `addr`, `config_path`, `resources_count` |
| `lifecycle` | `EventLifecycleSignalReceived` | `lifecycle.signal.received` | `INFO` | `signal` |
| `lifecycle` | `EventLifecycleShutdownDone` | `lifecycle.shutdown.complete` | `INFO` | `exit_code` |
| `lifecycle` | `EventLifecycleListenFailed` | `lifecycle.listen.failed` | `ERROR` | `addr`, `error` |
| `lifecycle` | `EventLifecycleServerFailed` | `lifecycle.server.failed` | `ERROR` | `error` |
| `lifecycle` | `EventLifecycleHTTPShutdownFailed` | `lifecycle.http_shutdown.failed` | `ERROR` | `error` |
| `reporter` | `EventReporterWriteFailed` | `reporter.write.failed` | `ERROR` | `id`, `error` |
