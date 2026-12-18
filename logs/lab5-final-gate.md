# Підсумковий протокол контрольної точки `[STOP — HUMAN FINAL GATE]` — Лабораторна робота №5 (`GoUptime`)

> **Статус документа:** **ЗАТВЕРДЖЕНО (`GO`, 2026-12-18)**.  
> Етапи 7–8 (`TASK-020`): комплексна технічна верифікація, оновлення матриці простежуваності [`spec/traceability_matrix.md`](../spec/traceability_matrix.md) та жива валідація скомпільованого бінарника у WSL2 завершені з результатом **`PASS`**. Фінальне рішення **`GO`** зафіксовано за дорученням користувача (`Roma363`).

---

## 1. Метадані

| Поле | Значення |
|---|---|
| Проєкт | **GoUptime** (`github.com/Roma363/gouptime-pis`) |
| Лабораторна робота | №5 — SDD + TDD + Логування + Модульна архітектура + Керований адендум (`ADD-001`) |
| Робоча гілка | `feature/lab5-gouptime-implementation` (базовий `HEAD` до фінального коміту: `c2d1e1c`, відгалужено від `main` `7104919`) |
| Середовище верифікації | WSL2 Linux (`x86_64`), `go1.26.2 linux/amd64`, `CGO_ENABLED=1`, `gcc`, `/usr/bin/node v18.19.1` |
| Ключові специфікації | [`spec/srs.md`](../spec/srs.md) (§1–§7), [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.1.0`), [`spec/addendum_001.md`](../spec/addendum_001.md) (Варіант B, Issue [`#14`](https://github.com/Roma363/PIS/issues/14)) |
| Задача плану | `TASK-020` (Фінальний інтеграційний Gate) |
| Дата верифікації | 2026-12-18 |
| Рішення | **GO** (затверджено, 2026-12-18) |

### Попередні пройдені контрольні точки

| Gate | Протокол | Рішення | Охоплення |
|---|---|:---:|---|
| `GIT-GATE` | [`logs/git-gate.md`](git-gate.md) | **GO** | Розв'язання конфлікту `EvaluateStatus` за еталонною специфікацією |
| `PLAN-GATE` | [`logs/plan-gate.md`](plan-gate.md) | **GO** | Декомпозиція `TASK-001..021`, TDD-залежності, реєстр ризиків `RISK-001..017` |
| `API-GATE` (Contract) | [`logs/api-gate.md`](api-gate.md) | **GO** | OpenAPI 3.0.3, нативний Redocly CLI, `tests/openapi_contract_test.go` (`NEG-001/003/004 → 400`) |
| `TASK-002` + `TEST-GATE (Core)` | [`logs/test-gate-core.md`](test-gate-core.md) | **GO** | Архітектура пакетів, стратегія логування, 73 RED-тести ядра ([`logs/test-gate-core-red.log`](test-gate-core-red.log)) |
| `TEST-GATE (API)` | [`logs/test-gate-api.md`](test-gate-api.md) | **GO** | 30 RED-тестів `store`, `api` та `tests/contract_test.go` ([`logs/test-gate-api-red.log`](test-gate-api-red.log)) |
| `SPEC-ADDENDUM-GATE` | [`logs/spec-addendum-gate.md`](spec-addendum-gate.md) | **GO** | Адендум `ADD-001` (Варіант B), `spec/openapi.yaml` `v1.1.0`, `TASK-031..035`, GitHub Issue `#14` |
| `TEST-GATE (Addendum)` | [`logs/test-gate-addendum.md`](test-gate-addendum.md) | **GO** | 14 RED-тестів адендуму (`REQ-ADD-001..004`, [`logs/test-gate-addendum-red.log`](test-gate-addendum-red.log)) |

---

## 2. Зведення автоматизованої верифікації (`go vet`, `go test -race -cover`, `go build -race`)

### 2.1. Статичний аналіз, форматування, залежності та збірка

| Перевірка | Команда | Результат | Статус |
|---|---|---|:---:|
| Статичний аналіз | `go vet ./...` | `0` попереджень, `exit 0` | **PASS** |
| Форматування | `gofmt -l cmd internal tests` | Порожній вивід (усі файли відформатовані) | **PASS** |
| Збірка бінарника з `-race` | `go build -race -o /tmp/gouptime-verify ./cmd/gouptime` | Успішна збірка, `exit 0` | **PASS** |
| Залежності (`RISK-011`) | `cat go.mod` | `module github.com/Roma363/gouptime-pis`, `go 1.26.2` — **0 зовнішніх залежностей** (лише stdlib) | **PASS** |
| Прототип ЛР №1 (`src/probe.go`) | `test -e src/probe.go` | Видалено (замінено модулями `internal/*`) | **PASS** |

### 2.2. Прогін тестів із детектором гонитви (`-race`) та покриттям (`-cover`)

| Команда | Результат |
|---|---|
| `go test -v -race -count=1 ./...` | **`exit 0`** — **123 top-level тестів + 175 підтестів = 298 `PASS`**, **`0 FAIL`**, **`0 DATA RACE`** (`cmd/gouptime` — `[no test files]`) |
| `go test -v -race -cover -count=1 ./internal/... ./tests/...` | **`exit 0`** — усі 9 тестових пакетів `PASS`, покриття `internal/*` від **88.1%** до **100.0%** |
| `go test -v -race -cover -count=1 ./...` | Усі 9 тестових пакетів `PASS` (`0 FAIL`, `0 DATA RACE`); для `cmd/gouptime` (`[no test files]`) автозавантажений `GOTOOLCHAIN` `go1.26.2` виводить `go: no such tool "covdata"` (`exit 1` — особливість мінімальної збірки toolchain, яка не містить утиліти `covdata`, потрібної лише для `-cover` на пакетах без `*_test.go`) |

#### Деталізація за пакетами (`go test -v -race -cover -count=1 ./internal/... ./tests/...`)

| Пакет | Top-level `PASS` | Підтестів `PASS` | Покриття операторів | `DATA RACE` | Статус |
|---|---:|---:|---:|---:|:---:|
| `internal/domain` | 8 | 51 | **100.0%** | 0 | **PASS** |
| `internal/store` | 11 | 0 | **98.7%** | 0 | **PASS** |
| `internal/probe` | 16 | 17 | **98.0%** | 0 | **PASS** |
| `internal/logger` | 8 | 0 | **94.1%** | 0 | **PASS** |
| `internal/config` | 22 | 52 | **93.0%** | 0 | **PASS** |
| `internal/scheduler` | 9 | 0 | **92.5%** | 0 | **PASS** |
| `internal/reporter` | 8 | 0 | **90.9%** | 0 | **PASS** |
| `internal/api` | 23 | 39 | **88.1%** | 0 | **PASS** |
| `tests` (black-box: OpenAPI, contract, core pipeline) | 18 | 16 | *(black-box)* | 0 | **PASS** |
| `cmd/gouptime` | *(entrypoint)* | — | *(перевіряється live WSL2)* | 0 (`build -race`) | **PASS (live smoke)** |
| **Разом** | **123** | **175** | **88.1%–100.0%** | **0** | **PASS** |

---

## 3. Контрактна перевірка (`spec/openapi.yaml` `v1.1.0`) та звірка зі специфікаціями

### 3.1. Валідація OpenAPI 3.0.3 та runtime-контракт

| Перевірка | Інструмент / тест | Фактичний результат | Статус |
|---|---|---|:---:|
| Статичний лінтинг OpenAPI | `PATH="/usr/bin:/bin:/usr/local/bin" /usr/bin/npx --yes @redocly/cli lint spec/openapi.yaml` | `spec/openapi.yaml: validated in 171ms`, `exit 0` ([`logs/openapi-validation.log`](openapi-validation.log)) | **PASS** |
| Статичний Go-тест контракту | `tests/openapi_contract_test.go` (6 тестів, включно з `TC-OAPI-ADD-001`) | Перевірено 7 операцій, схеми `Resource`, `ResourceCreateRequest`, `CheckResult`, `HealthSummary`, `ErrorResponse`, `ErrorCode`, `ErrorDetail`, `ResourceStatusQueryParam`, дефолти `10/2000/800`, `NEG-001..006`, `POS-001..006`, `BDD-001..003` | **PASS** |
| Runtime-контрактні тести Go REST API | `tests/contract_test.go` (`TC-CTR-001..005`, `TC-CTR-ADD-001..004`) | Усі позитивні (`POS-001..006`, `POS-ADD-001..003`), негативні (`NEG-001..006` → `400/404/409/422`, `NEG-ADD-001..002` → `400`) і BDD (`BDD-001..003`, `BDD-ADD-001..004`) пройшли проти реального `api.NewHandler` | **PASS** |

### 3.2. Звірка вимог `spec/srs.md`, `spec/addendum_001.md` і меж Out-of-Scope

| Категорія | Діапазон вимог | Покриття | Примітки верифікації |
|---|---|---:|---|
| Базові функціональні | `REQ-F-001..015` | **15 / 15 (100%)** | Перевірені границі `800/801/2000/2001`, коди `199/200/399/400/500`, редиректи `0..3` vs `4`/цикл, Fail-Fast (`0` HTTP-запитів), 7-польний JSONL UTC у `stdout`, `SIGINT`/`SIGTERM`. |
| Нефункціональні | `REQ-NF-001..008` | **8 / 8 (100%)** | Паралельні воркери без блокування, `sync.Mutex` JSONL (50×20 записів без інтерлівінгу), `context.WithTimeout`, чистий in-memory `MemoryStore`, незалежність від response body (`drainAndClose`), стабільна множина `{"UP","DEGRADED","DOWN"}`. |
| Базовий REST API | `REQ-API-001..005` | **5 / 5 (100%)** | Усі 6 базових операцій, єдина `ErrorResponse` без стек-трейсів Go, `WithRecovery` на panic, `404` для `GET .../results` до першої перевірки, побічні ефекти `POST .../checks` (`LastResult` + 1 JSONL у `stdout`). |
| Адендум `ADD-001` (Варіант B) | `REQ-ADD-001..004` | **4 / 4 (100%)** | `GET /api/v1/resources?status=UP\|DEGRADED\|DOWN` (регістрозалежно, без `pending`, детерміноване сортування за `id`, `[]` замість `null`), `GET /api/v1/summary` (`total == up + degraded + down + pending` під одним `RLock`, `0` probe-викликів, `0` байт у `stdout`), сувора валідація query → `400 VALIDATION_ERROR`. |
| Межі Out-of-Scope (`RISK-015`) | `spec/srs.md` §2.2 | **Дотримано** | Відсутні БД, збереження стану на диск, вебпанель/UI, ICMP/TCP, retries/backoff, зовнішні сповіщення (Email/Telegram/webhook), сторонні залежності (`go.mod`). |
| Реєстр ризиків | `RISK-001..017` | **17 / 17** | Усі технічні ризики закриті тестами та code review; організаційні ризики (`RISK-007`, `RISK-012`) контролюються цією контрольною точкою `FINAL GATE`. |

*Незначне косметичне зауваження (не блокує функціональність):* у коментарі до `api.NewHandler` ([`internal/api/server.go#L29-L30`](../internal/api/server.go#L29-L30)) згадується «6 операцій OpenAPI», хоча фактично зареєстровано всі **7** операцій (6 базових + `GET /api/v1/summary`).

---

## 4. Аналіз структурованих логів та ізоляції потоків (`stdout` vs `stderr`/лог-файл)

Під час автоматичних тестів (`internal/logger`, `internal/api`, `tests/core_pipeline_test.go`, `tests/contract_test.go`) та живого smoke-прогону скомпільованого `go build -race ./cmd/gouptime` у WSL2 підтверджено:

1. **Fail-Fast запуск із невалідним `config.json` (`ftp://example.com`):**
   - Код виходу процесу: **`1`**, у `stdout` записано **`0` байтів**, цільових HTTP-запитів — **`0`**.
   - У системний лог записано рівно 2 JSON-події: `config.load.start` (`INFO`) та `config.load.failed` (`ERROR`) із точним описом поля `resources[0].url`.
2. **Робочий цикл сервісу + REST API + `kill -TERM`:**
   - Код виходу після `SIGTERM`: **`0`** (координоване скасування контексту → `httpSrv.Shutdown` → `sched.Wait()` → закриття лог-файлу).
   - **`stdout` JSONL:** `3` валідні JSON-рядки `CheckResult`, кожен містить **рівно 7 полів** (`timestamp` у RFC3339 UTC `Z`, `id`, `url`, `status`, `http_code`, `latency_ms`, `error`) і **0** ключів системного логера (`component`, `level`, `event`).
   - **Системний лог (`stderr` + `--log-file`):** зафіксовано `45` структурованих JSON-записів UTC із повним ланцюжком усіх `16` обов'язкових подій:
     `config.load.start`, `config.load.success`, `lifecycle.startup`, `store.resource.created`, `store.result.updated`, `store.resource.deleted`, `scheduler.worker.started`, `scheduler.worker.stopped`, `scheduler.shutdown.complete`, `probe.start`, `probe.completed`, `api.request`, `api.response`, `api.validation.failed`, `lifecycle.signal.received`, `lifecycle.shutdown.complete`.
   - **Аномалії / паніки / неперехоплені `ERROR`:** **`0`**.

---

## 5. Аудит історії Git (`git log --oneline --graph -n 20`)

### 5.1. Перевірені інваріанти Git-дисципліни

| Перевірка | Результат | Статус |
|---|---|---|:---:|
| Послідовність розробки в `main..HEAD` (15 комітів) | Чіткий цикл `вимоги/специфікація → failing-тести → HUMAN GATE → реалізація → рефакторинг` як для бази (`135d320`..`3d8bf37`), так і для адендуму `ADD-001` (`f7fec22`..`c2d1e1c`) | **PASS** |
| Автор і комітер усіх комітів `main..HEAD` | **15/15** від `Roma363 <romanbenza36@gmail.com>` | **PASS** |
| Відсутність `Co-Authored-By` і згадок про AI | **0** збігів у всіх повідомленнях `main..HEAD` | **PASS** |
| Локальність `PLAN.md` | Додано в `.git/info/exclude`; **0** згадок у `git log --all` та `git status` | **PASS** |

### 5.2. Граф останніх 20 комітів (`main..HEAD` + контекст `main`)

```text
* c2d1e1c (HEAD -> feature/lab5-gouptime-implementation) refactor(addendum): extract shared sorted collection in MemoryStore
* 9115661 feat(addendum): implement status filter and health summary endpoint (REQ-ADD-001..004)
* 1884647 gate: approve TEST-GATE for addendum_001 with RED evidence (TASK-034, #14)
* b4852a5 test: add failing tests for addendum_001 requirements (TASK-033, #14)
* 3dacaae gate: approve SPEC-ADDENDUM-GATE for addendum_001 (TASK-032, #14)
* f7fec22 spec: add addendum_001 and update OpenAPI contract, plan and traceability matrix (TASK-031)
* 3d8bf37 refactor: deduplicate resource validation and clean up API/scheduler internals
* 9c32836 feat(api): implement in-memory store, REST API, middleware and cmd/gouptime entrypoint (TASK-019, TASK-025, TASK-027, TASK-029, TASK-030)
* 185d0a7 gate: approve API TEST-GATE with RED evidence for store and REST API (TASK-024, TASK-026)
* 40a84bc test: add in-memory store, REST API stubs and contract failing tests (TASK-024, TASK-026, POS-001..006, NEG-001..006)
* 865e78d feat(core): implement domain, config, logger, probe, reporter, and scheduler packages (TASK-004, TASK-006, TASK-008, TASK-011, TASK-013, TASK-015, TASK-017, TASK-023)
* f6599d5 test: add core skeleton stubs, failing tests and approve core TEST-GATE (TASK-001, TASK-002, TASK-003, TASK-005, TASK-007, TASK-010, TASK-012, TASK-014, TASK-016, TASK-022)
* a8fbe88 gate: approve contract API-GATE with Redocly log and Go contract test evidence
* 7ec6e8d test: add OpenAPI contract schema tests for ErrorResponse and NEG-001/003/004
* 135d320 docs: align API design runtime rules, add TASK-022..030 and map REQ-API traceability
*   7104919 (origin/main, main) Merge pull request #13 from Roma363/feature/api-specification
|\
| * b6b10d8 docs: set API gate to blocked with evidence
| * fb1b80b docs: record mock API verification evidence
| * f2e9521 docs: make mock API verification reproducible on Windows
| * 8d27ead docs: align API traceability with SRS evidence
```

---

## 6. Валідація у WSL2 (жива перевірка скомпільованого сервісу)

Виконано на скомпільованому бінарнику `go build -race -o /tmp/gouptime ./cmd/gouptime` у WSL2 Linux (за дорученням користувача `Roma363`):

- [x] **Fail-Fast при невалідному `config.json` (`ftp://example.com`):** процес завершився з кодом `1`, `stdout` — `0` байтів, у системному лозі зафіксовано `config.load.start` (`INFO`) та `config.load.failed` (`ERROR`).
- [x] **Базовий REST API (`/api/v1`):** перевірено `GET /resources` (`200`), `POST /resources` з дефолтами `10/2000/800` (`201`), `POST .../checks` (`200`, 7 полів `CheckResult`, UTC `Z`), `GET .../results` (`200`), `DELETE /resources/{id}` (`204` → повторний `GET` `404`).
- [x] **Негативні кейси (`400 / 404 / 409 / 422`):** підтверджено єдиний формат `ErrorResponse` без стек-трейсів і внутрішніх деталей Go (`400 VALIDATION_ERROR` для порожнього `id`, `ftp://`, `timeout_ms: 0`; `409 DUPLICATE_RESOURCE_ID`; `422 CONFIG_ERROR` для `warning_threshold_ms >= timeout_ms`; `404 RESOURCE_NOT_FOUND`).
- [x] **Сценарій адендуму `ADD-001` (Варіант B):** перевірено `GET /api/v1/summary` для змішаного стану (`{"total":4,"up":2,"degraded":1,"down":1,"pending":0}`) і після `DELETE` (`{"total":3,"up":2,"degraded":1,"down":0,"pending":0}`); `GET /api/v1/resources?status=UP|DEGRADED|DOWN` (детерміноване сортування за `id`, порожній `[]` після видалення `res-down`); відхилення `?status=PENDING`, `?status=up`, `/summary?foo=1` із `400 VALIDATION_ERROR`.
- [x] **Ізоляція `stdout` JSONL та системних логів:** у `stdout` зафіксовано `5` валідних 7-польних JSONL-рядків `CheckResult` (UTC `Z`, підтверджені всі 3 статуси `UP`, `DEGRADED`, `DOWN`, `0` домішок системного логера); у `--log-file` — `88` структурованих JSON-записів із усіма `16` обов'язковими подіями (`config.*`, `api.*`, `store.*`, `probe.*`, `scheduler.*`, `lifecycle.*`) та `0` панік.
- [x] **Graceful Shutdown (`SIGTERM` та `SIGINT`):** `kill -TERM` завершив процес із кодом `0` (`lifecycle.signal.received`, `scheduler.shutdown.complete`, `lifecycle.shutdown.complete`), `kill -INT` завершив процес із кодом `0` (`signal=interrupt`, `12` записів логу), файлів стану на диску не створено.
- [x] **Відповідність початковому задуму та межам Out-of-Scope:** підтверджено 100% відповідність `spec/srs.md`, `spec/openapi.yaml` (`v1.1.0`) і `spec/addendum_001.md`.

---

## 7. Фінальне рішення (`[STOP — HUMAN FINAL GATE]`, `TASK-020`)

| Поле | Значення |
|---|---|
| **Фінальне рішення** | ☑ **`GO`** &nbsp;&nbsp; ☐ `REVISE` &nbsp;&nbsp; ☐ `STOP` |
| **Коментарі / зауваження** | Усі 32/32 вимоги (`REQ-F-001..015`, `REQ-NF-001..008`, `REQ-API-001..005`, `REQ-ADD-001..004`), 298/298 тестів під `-race` (`0 FAIL`, `0 DATA RACE`, покриття `88.1%–100.0%`), Redocly OpenAPI lint (`exit 0`), жива валідація у WSL2 (`Fail-Fast`, базовий API, `400/404/409/422`, адендум `ADD-001`, `stdout` JSONL vs системний лог, `SIGTERM` і `SIGINT`) та аудит Git-історії пройшли без зауважень. Дозволено фінальний коміт і публікацію гілки `feature/lab5-gouptime-implementation`. |
| **Підпис арбітра (Decision Maker)** | `Roma363` (`romanbenza36@gmail.com`) *(фінальну валідацію та фіксацію рішення виконано за прямим дорученням користувача)* |
| **Дата затвердження** | 2026-12-18 |
