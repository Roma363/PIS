# GoUptime — Go Coding Convention & Style Guide

> **Статус:** Затверджена технічна конвенція кодування проєкту GoUptime (`github.com/Roma363/gouptime-pis`, Go `1.26.2`).  
> **Базові документи:** [`spec/srs.md`](../spec/srs.md), [`spec/addendum_001.md`](../spec/addendum_001.md), [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.1.0`).

---

## 1. Базові стандарти та інструменти перевірки

Кодова база GoUptime дотримується канонічних рекомендацій екосистеми Go:
- **Effective Go** — ідіоматичні структури, інтерфейси, обробка помилок та конкурентність;
- **Go Code Review Comments** — лаконічність, іменування, контексти, уникнення зайвих абстракцій;
- **Go Doc Comments** — стандартизовані коментарі для `go doc` на рівні пакетів та всіх експортованих символів.

### 1.1. Обов'язковий локальний гейт якості

У середовищі розробки (WSL2 Linux, `go1.26.2`) обов'язковими є такі перевірки перед кожним комітом:

```bash
# 1. Форматування та автоматичні спрощення (має повертати порожній вивід)
test -z "$(gofmt -s -l cmd internal tests)"

# 2. Статичний аналіз стандартного компілятора
go vet ./...

# 3. Перевірка політики нульових зовнішніх залежностей (лише сам модуль)
go list -m all

# 4. Перевірка документації всіх 9 виробничих пакетів
for pkg in ./cmd/gouptime ./internal/domain ./internal/config ./internal/logger \
           ./internal/probe ./internal/reporter ./internal/scheduler \
           ./internal/store ./internal/api; do
  go doc -all "$pkg" >/dev/null
done

# 5. Повний прогін тестів із детектором гонитви та без кешування
go test -v -race -count=1 ./...

# 6. Вимірювання покриття пакетів із тестами
# (пакет cmd/gouptime не має *_test.go; у мінімальному toolchain go1.26.2 відсутня утиліта covdata)
go test -v -race -cover -count=1 ./internal/... ./tests/...
```

### 1.2. Опційні зовнішні лінтери

Інструменти `golangci-lint`, `staticcheck`, `revive` та `govulncheck` **не встановлені** у базовому WSL2-середовищі та не є обов'язковими залежностями збірки. За наявності їх у CI або локальному оточенні рекомендовано використовувати набір правил `errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`, `revive` (правила `exported`, `package-comments`, `error-naming`, `context-as-argument`).

---

## 2. Архітектура пакетів і політика залежностей

### 2.1. Нуль зовнішніх залежностей (`RISK-011`)

- `go.mod` містить **0 зовнішніх модулів** — дозволена виключно стандартна бібліотека Go (`net/http`, `log/slog`, `encoding/json`, `context`, `sync`, `slices`, `cmp`, `flag`, `os/signal` тощо).
- Додавання будь-якої сторонньої бібліотеки заборонено без окремого обґрунтованого адендуму.

### 2.2. Структура та напрямок залежностей

- `cmd/gouptime` — єдина точка входу CLI (`package main`), відповідає за парсинг прапорців, збірку залежностей (Dependency Injection) та координацію Graceful Shutdown.
- `internal/domain` — доменні типи, константи, чиста функція `EvaluateStatus` і sentinel-помилки. **Не імпортує жодного іншого `internal/*` пакета** і не містить мутабельного глобального стану.
- `internal/config` — строгий Fail-Fast парсинг і валідація JSON (спільний для `config.json` і `POST /api/v1/resources`). Імпортує лише `internal/domain`.
- `internal/logger` — структурований JSON-логер поверх `log/slog`. Не імпортує інші `internal/*` пакети.
- `internal/probe`, `internal/reporter`, `internal/scheduler`, `internal/store`, `internal/api` — ізольовані підсистеми, що взаємодіють через вузькі інтерфейси (`probe.Prober`, `reporter.Reporter`, `store.ResourceStore`, `api.ResourceScheduler`).
- `tests/` — інтеграційні та black-box контрактні тести поверх публічних пакетів і `spec/openapi.yaml`.

### 2.3. Збереження меж Out-of-Scope (`spec/srs.md` §2.2)

У кодовій базі заборонено вводити:
- клієнти баз даних або збереження оперативного стану на диск (`database/sql`, SQLite, файли стану);
- вебпанель або HTML-шаблони (`html/template`);
- ICMP/TCP-перевірки замість HTTP/HTTPS GET;
- аналіз тіла або заголовків HTTP-відповіді для визначення доступності (`REQ-NF-008`);
- механізми retries/backoff або зовнішні канали нотифікацій (email, Telegram, webhook).

---

## 3. Іменування та узгодженість із глосарієм предметної області

### 3.1. Правила іменування в Go

- **Пакети:** короткі однослівні назви у нижньому регістрі без підкреслень (`domain`, `config`, `logger`, `probe`, `reporter`, `scheduler`, `store`, `api`).
- **Експортовані символи:** `PascalCase` (`Resource`, `CheckResult`, `HealthSummary`, `MemoryStore`, `NewHandler`); приватні символи — `camelCase` (`runWorker`, `writeJSON`, `parseResourcesQuery`).
- **Акроніми в іменах типів, полів і функцій:** `ID`, `URL`, `HTTP`, `JSON`, `JSONL`, `API` пишуться у верхньому регістрі (`Resource.ID`, `Resource.URL`, `CheckResult.HTTPCode`, `HTTPProber`, `JSONLReporter`, `NewJSONL`, `ErrDuplicateID`, `CodeDuplicateResourceID`).
- **Константи переліку `AvailabilityStatus`:** для збереження стабільності експортованого Go API та зворотної сумісності з тестами існуюча конвенція використовує префікс `Status` із `PascalCase`-словом — `StatusUp`, `StatusDegraded`, `StatusDown`. Їхні серіалізовані JSON/OpenAPI-значення суворо відповідають стабільній множині `REQ-NF-007`: `"UP"`, `"DEGRADED"`, `"DOWN"`. Перейменування цих експортованих констант не виконується, щоб не ламати стабільний інтерфейс пакета `domain`.
- **Конструктори та функціональні опції:** `New(...)` (або `NewMemory`, `NewJSONL`, `NewStdout`, `NewHandler`, коли пакет має кілька конструкторів) і типізований `type Option func(*T)` із функціями `WithLogger`, `WithTransport`, `WithIntervalUnit`.
- **JSON-теги:** суворо `snake_case`, синхронізований 1:1 зі `spec/openapi.yaml` (`interval_seconds`, `timeout_ms`, `warning_threshold_ms`, `http_code`, `latency_ms`, `timestamp`, `error`).

### 3.2. Таблиця відповідності глосарію предметної області

Узгодження термінів із [`spec/srs.md`](../spec/srs.md) (§3, §7.1) та [`spec/addendum_001.md`](../spec/addendum_001.md) (§2):

| Термін глосарію | Назва у SRS / OpenAPI | Реалізація в Go-коді | Примітка щодо узгодженості |
|---|---|---|---|
| Ресурс | `Resource` | `domain.Resource` | Точний збіг (5 JSON-полів). |
| Ідентифікатор ресурсу | `ResourceID` | `domain.Resource.ID` (`string`), path param `id` | Акронім `ID` у верхньому регістрі; унікальність гарантується `config.Parse` і `store.MemoryStore.Create`. |
| Конфігурація / Файл конфігурації | `Config` / `ConfigFile` | `config.LoadFile`, `config.Parse`, `config.DefaultPath` (`"config.json"`) | Прапорець `--config` у `cmd/gouptime`. |
| Інтервал / Тайм-аут / Поріг | `IntervalSeconds`, `TimeoutMs`, `WarningThresholdMs` | Поля `domain.Resource` + константи `domain.DefaultIntervalSeconds` (`10`), `DefaultTimeoutMs` (`2000`), `DefaultWarningThresholdMs` (`800`) | Точний збіг назв і дефолтів (`REQ-F-005`). |
| Перевірка / HTTP GET-перевірка | `Check` / `HTTPGetCheck` | `probe.Prober.Check`, `probe.HTTPProber` | Рівно один HTTP/HTTPS GET без аналізу тіла (`REQ-F-007`, `REQ-NF-008`). |
| Максимум редиректів | `MaxRedirects` | `domain.MaxRedirects` (`3`) | Перевіряється в `HTTPProber.Check` (`CheckRedirect`). |
| Стан доступності | `AvailabilityStatus` | `domain.AvailabilityStatus` (`StatusUp`=`"UP"`, `StatusDegraded`=`"DEGRADED"`, `StatusDown`=`"DOWN"`), `domain.ParseAvailabilityStatus` | Множина значень зафіксована (`REQ-NF-007`); `pending` не входить у `AvailabilityStatus`. |
| Результат перевірки | `CheckResult` | `domain.CheckResult` (рівно 7 JSON-полів) | Точний збіг полів `timestamp`, `id`, `url`, `status`, `http_code`, `latency_ms`, `error`. |
| Помилка конфігурації | `ConfigError` | `config.ConfigError`, `domain.ErrConfig` | `ConfigError.Unwrap()` повертає `domain.ErrConfig`. |
| Програмний інтерфейс API | `ManagementAPI` | `internal/api` (`api.NewHandler`, `/api/v1/*`) | 7 операцій OpenAPI `v1.1.0`. |
| Запит створення ресурсу | `ResourceCreateRequest` | Вхідний JSON для `config.ParseResource` | Спільний строгий парсер для CLI `config.json` і `POST /api/v1/resources`. |
| Помилка API / Код / Деталі | `ErrorResponse`, `ErrorCode`, `ErrorDetail` | `api.ErrorResponse`, `api.ErrorCode`, `api.ErrorDetail` | Плоскі поля верхнього рівня (`timestamp`, `code`, `message`, `details`); 4 публічні коди `CodeConfigError`, `CodeValidationError`, `CodeDuplicateResourceID`, `CodeResourceNotFound`. |
| Фільтр статусу | `status` (query param) | `parseResourcesQuery` → `store.ResourceStore.ListByStatus` | Регістрозалежна перевірка через `domain.ParseAvailabilityStatus`. |
| Очікуючий ресурс | `pending` | `domain.HealthSummary.Pending` | Лічильник активних ресурсів без запису в `MemoryStore.results`. |
| Агрегований зріз доступності | `HealthSummary` | `domain.HealthSummary` + `store.ResourceStore.Summary()` | Інваріант `Total == Up + Degraded + Down + Pending`. |

---

## 4. Обробка помилок

1. **Sentinel-помилки та обгортання:**
   - Доменні помилки оголошуються як змінні `Err*` у `internal/domain` (`ErrConfig`, `ErrDuplicateID`, `ErrNotFound`) та `internal/store` (`ErrResultNotFound`, яка обгортає `domain.ErrNotFound`).
   - Обгортання виконується виключно через `fmt.Errorf("%w: ...", sentinel, ...)`.
   - Перевірка типу помилки виконується виключно через `errors.Is` або `errors.As` (заборонено порівняння рядків `err.Error()`).
2. **Структурована помилка конфігурації (`*config.ConfigError`):**
   - Містить `Index`, `Field`, `Reason` та прапорець `Invariant`.
   - `Invariant == true` однозначно відокремлює порушення міжпольового інваріанта `warning_threshold_ms >= timeout_ms` (`422 CONFIG_ERROR`) від синтаксичних/польових помилок (`400 VALIDATION_ERROR`).
3. **Fail-Fast (до мережі):**
   - `config.LoadFile` і `store.Create` у `cmd/gouptime` виконуються до `net.Listen` і `scheduler.Start`. При помилці процес завершується з кодом `1` і `0` байт у `stdout`.
4. **Безпека REST API (`REQ-API-005`):**
   - Усі `4xx`/`5xx` відповіді формуються через `writeError` у структурі `ErrorResponse`.
   - Middleware `api.WithRecovery` перехоплює паніки, логує `api.panic.recovered` у системний логер і повертає безпечний `500 INTERNAL_ERROR` без стек-трейсів Go чи назв внутрішніх пакетів.

---

## 5. Конкурентність, життєвий цикл та ізоляція потоків

1. **Контекст як перший аргумент:** усі операції з мережею або життєвим циклом приймають `ctx context.Context` першим параметром (`Prober.Check`, `Scheduler.Start`).
2. **Ізоляція горутин:** `scheduler.Scheduler` запускає рівно одну горутину на активний ресурс (`REQ-NF-002`). Кожен воркер має власний дочірній контекст, скасовується окремо при `RemoveResource` або колективно при скасуванні `baseCtx`.
3. **Заборона фіктивного `DOWN` при завершенні:** якщо `ctx.Err() != nil` під час активного запиту і HTTP-відповідь не отримана (`HTTPCode == 0`), воркер не записує фіктивний `DOWN` у `stdout`/`store`.
4. **Потокобезпека та блокування:**
   - `store.MemoryStore` захищає обидві мапи (`resources`, `results`) єдиним `sync.RWMutex`, завжди повертає копії значень (ніколи — посилання на внутрішні мапи) і виконує `List`, `ListByStatus`, `Summary` під єдиним `RLock` (атомарність зрізу `REQ-ADD-004`).
   - `reporter.JSONLReporter` серіалізує кожен запис `CheckResult` під `sync.Mutex`, гарантуючи непошкоджені JSONL-рядки (`REQ-NF-003`).
   - `logger.New` обгортає вихідний `io.Writer` у потокобезпечний `syncWriter` (`sync.Mutex`) і надає ідемпотентний `closeFn` (`sync.Once`).
5. **Сувора ізоляція `stdout` від `stderr`:**
   - Єдиний споживач `os.Stdout` — `reporter.NewStdout()` (лише 7-польні JSONL-рядки `CheckResult`).
   - Усі системні логи (`internal/logger`), повідомлення прапорців (`flag.FlagSet.SetOutput(os.Stderr)`) і помилки ініціалізації пишуться виключно в `os.Stderr` та опційний `--log-file`.
   - Усі часові мітки (`CheckResult.Timestamp`, `ErrorResponse.Timestamp`, поле `time` системного логера) нормалізуються до **UTC** (`.UTC()`, формат RFC3339 із суфіксом `Z`).

---

## 6. Правила Go Doc Comments і технічних коментарів

1. **Коментар пакета:** кожен із 9 виробничих пакетів має doc-коментар `// Package <name> ...` (або `// Command gouptime ...` для `main`), що описує призначення пакета, ключові гарантії та прив'язку до вимог (`REQ-*`).
2. **Експортовані символи:** кожен експортований тип, інтерфейс, функція, метод, група констант і sentinel-змінна мають doc-коментар, що починається з імені символу (згідно з *Go Doc Comments*).
3. **Змістовність замість дублювання:** коментар до конструктора чи методу пояснює дефолти, поведінку при `nil`-параметрах, можливі помилки (`errors.Is`/`errors.As`), побічні ефекти та гарантії потокобезпеки, а не просто повторює назву функції.
4. **Посилання в коментарях:** дозволені посилання лише на версіоновані документи репозиторію (`spec/srs.md`, `spec/addendum_001.md`, `spec/openapi.yaml`, `docs/api_design.md`, `docs/api_reference.md`). Посилання на локальні невідстежувані файли (наприклад, `PLAN.md`) **заборонені**.

---

## 7. Конвенції тестування та простежуваності

- **Ідентифікатори тест-кейсів:** кожен top-level тест (`Test*`) супроводжується коментарем із унікальним `TC-<MOD>-NNN` (наприклад, `TC-CFG-001`, `TC-API-023`, `TC-OAPI-001`, `TC-OAPI-ADD-001`) та посиланням на вимоги `REQ-*` у повідомленнях `t.Fatalf`/`t.Errorf`.
- **Детермінованість:** жоден тест не залежить від зовнішнього інтернету — усі HTTP/HTTPS-перевірки виконуються проти локальних `httptest.NewServer` / `httptest.NewTLSServer`; планувальник тестується через шов `scheduler.WithIntervalUnit`.
- **Обов'язковий `-race`:** усі тестові прогони виконуються з прапорцями `-race -count=1`.
- **Чистота робочого дерева:** скомпільовані бінарники й тимчасові артефакти тестування створюються лише в `t.TempDir()` або `/tmp/` і ніколи не зберігаються у робочому дереві репозиторію.
