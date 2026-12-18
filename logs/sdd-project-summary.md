# Підсумковий журнал SDD-проєкту GoUptime (ЛР № 1 – ЛР № 6)

> **Проєкт:** GoUptime (`github.com/Roma363/gouptime-pis`)  
> **Контракт API:** [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.1.0`)  
> **Цільовий стабільний релізний тег:** `v1.1.0` (гілка верифікації `feature/lab6-docs-convention-final-validation`, коміт верифікації `2f0c1cb`, базовий `main` `77d9898`)  
> **Дата завершення:** 2026-12-18  
> **Відповідальний (Decision Maker):** `Roma363` (`romanbenza36@gmail.com`)

---

## 1. Хронологія життєвого циклу SDD (ЛР № 1 → ЛР № 6)

| Етап / ЛР | Ціль етапу | Ключові створені / оновлені артефакти | Контрольна точка |
|---|---|---|---|
| **ЛР № 1** | Початковий задум системи, контроль версій і розв'язання змістовного конфлікту за еталоном специфікації | `logs/git-gate.md`, `logs/agent_profile.md`, прототип `EvaluateStatus` (конфлікт `feature/agent-change` vs `feature/human-change`, пізніше замінений на модульну архітектуру `internal/*`) | `GIT-GATE` (**GO**) |
| **ЛР № 2** | Формалізація вимог через SKED-діалог (`2026-10-17 00:24:22`–`00:58:41`, 15 model turns, 13 tool calls, 0 errors — [`logs/SKED-dialogue_summary.png`](SKED-dialogue_summary.png)) | [`spec/srs.md`](../spec/srs.md) (Розділи 1–6: глосарій, `REQ-F-001..015`, `REQ-NF-001..008`, `BDD-001..003`, чіткі межі In-Scope / Out-of-Scope) | Затверджено SRS |
| **ЛР № 3** | Декомпозиція задач у TDD-порядку, оцінка критичного шляху та аналіз ризиків | [`docs/implementation_plan.md`](../docs/implementation_plan.md) (`TASK-001..021`, далі розширено `TASK-022..035`), [`docs/risk_register.md`](../docs/risk_register.md) (`RISK-001..017`) | `PLAN-GATE` (**GO**) |
| **ЛР № 4** | API-First проєктування REST API, формалізація OpenAPI та mock-верифікація | [`spec/srs.md`](../spec/srs.md) (§7 `REQ-API-001..005`), [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.0.0`), [`docs/api_design.md`](../docs/api_design.md), [`logs/mock-api-verification.md`](mock-api-verification.md), [`logs/openapi-validation.log`](openapi-validation.log) | `API-GATE` (**GO**) |
| **ЛР № 5** | Модульна TDD-реалізація ядра, in-memory store, REST API, системного логера та кероване впровадження адендуму `ADD-001` | `cmd/gouptime/main.go`, `internal/{domain,config,logger,probe,reporter,scheduler,store,api}`, `tests/*`, [`spec/addendum_001.md`](../spec/addendum_001.md), [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.1.0`), [`logs/lab5-final-gate.md`](lab5-final-gate.md) | `TEST-GATE` (Core / API / Addendum), `SPEC-ADDENDUM-GATE`, `Lab 5 FINAL GATE` (**GO**) |
| **ЛР № 6** | Coding Convention, аудит Go doc comments і термінології, технічна та користувацька документація, жива верифікація, автоматичний аудит 7-ланкової матриці, змістовна валідація проти задуму та стабільний реліз `v1.1.0` | [`docs/coding_convention.md`](../docs/coding_convention.md), оновлений [`docs/api_design.md`](../docs/api_design.md), [`docs/api_reference.md`](../docs/api_reference.md), оновлений [`README.md`](../README.md), [`docs/user_guide.md`](../docs/user_guide.md), [`logs/docs-verification.md`](docs-verification.md), [`spec/traceability_matrix.md`](../spec/traceability_matrix.md), [`logs/traceability-audit.md`](traceability-audit.md), [`logs/sdd-project-summary.md`](sdd-project-summary.md), [`logs/lab6-final-gate.md`](lab6-final-gate.md) | **`Lab 6 FINAL-GATE` (`GO`)** → PR у `main` + тег `v1.1.0` |

---

## 2. Реєстр усіх контрольних точок (Gates)

| № | Контрольна точка | Протокол | Рішення | Основний предмет перевірки |
|---:|---|---|:---:|---|
| 1 | `GIT-GATE` | [`logs/git-gate.md`](git-gate.md) | **GO** | Розв'язання конфлікту `EvaluateStatus` за еталонним задумом (врахування `latencyMs > timeoutMs` і `2xx–3xx`) та фіксація питань щодо редиректів і `DEGRADED`. |
| 2 | `PLAN-GATE` | [`logs/plan-gate.md`](plan-gate.md) | **GO** | Затвердження декомпозиції `TASK-001..021`, TDD-залежностей і реєстру ризиків `RISK-001..017`. |
| 3 | `API-GATE` | [`logs/api-gate.md`](api-gate.md) | **GO** | OpenAPI 3.0.3, нативний Redocly CLI (`exit 0`), контрактні тести `tests/openapi_contract_test.go`. |
| 4 | `TEST-GATE (Core)` | [`logs/test-gate-core.md`](test-gate-core.md) | **GO** | 73 RED-тести ядра (`logs/test-gate-core-red.log`), архітектура пакетів і стратегія логування. |
| 5 | `TEST-GATE (API)` | [`logs/test-gate-api.md`](test-gate-api.md) | **GO** | 30 RED-тестів `store`, `api` і `tests/contract_test.go` (`logs/test-gate-api-red.log`). |
| 6 | `SPEC-ADDENDUM-GATE` | [`logs/spec-addendum-gate.md`](spec-addendum-gate.md) | **GO** | Адендум `ADD-001` (Варіант B, GitHub Issue `#14`), OpenAPI `v1.1.0`, `TASK-031..035`, Impact Analysis. |
| 7 | `TEST-GATE (Addendum)` | [`logs/test-gate-addendum.md`](test-gate-addendum.md) | **GO** | 14 RED-тестів адендуму (`REQ-ADD-001..004`, `logs/test-gate-addendum-red.log`). |
| 8 | `Lab 5 FINAL GATE` | [`logs/lab5-final-gate.md`](lab5-final-gate.md) | **GO** | Повна реалізація 32/32 вимог, 298/298 тестів під `-race`, жива перевірка у WSL2 (історичний протокол не змінювався). |
| 9 | **`Lab 6 FINAL-GATE`** | [`logs/lab6-final-gate.md`](lab6-final-gate.md) | **GO** | Конвенція, документація, 52/52 живі перевірки, 6/6 інваріантів аудиту матриці (123/123 тестів), змістовна валідація проти задуму, допуск до релізу `v1.1.0`. |

---

## 3. Адендуми та аналіз їхнього впливу

1. **Адендум §7 у [`spec/srs.md`](../spec/srs.md) (`REQ-API-001..005`, ЛР № 4):**
   - Додав програмне керування in-memory реєстром ресурсів і синхронними перевірками через 6 базових операцій REST API `/api/v1` без порушення `REQ-NF-001` / `REQ-NF-005` (без БД, без збереження на диск, без GUI).
   - Породив задачі `TASK-022..030` (`internal/logger`, `internal/store`, `internal/api`, інтеграція в `cmd/gouptime`).
2. **Адендум № 001 [`spec/addendum_001.md`](../spec/addendum_001.md) (`ADD-001`, Варіант B, GitHub Issue `#14`, `REQ-ADD-001..004`, ЛР № 5):**
   - Адитивно підвищив контракт `spec/openapi.yaml` з `v1.0.0` до `v1.1.0`: додав опційний фільтр `GET /api/v1/resources?status=UP|DEGRADED|DOWN` і read-only ендпоінт `GET /api/v1/summary` (`HealthSummary`).
   - Повністю зберіг зворотну сумісність: `GET /api/v1/resources` без параметрів не змінився; `AvailabilityStatus` залишився стабільною множиною `{"UP","DEGRADED","DOWN"}` (`REQ-NF-007`), а стан `pending` виділено в окремий лічильник `HealthSummary.pending` замість розширення enum.

---

## 4. Ключові архітектурні та інженерні рішення

1. **Нуль зовнішніх залежностей (`go.mod`):** реалізовано виключно на стандартній бібліотеці Go (`go1.26.2`), включно з власним мінімальним YAML-парсером у `tests/openapi_contract_test.go` для контрактної валідації `spec/openapi.yaml`.
2. **Сувора ізоляція `stdout` (дані) та `stderr`/`--log-file` (системні події):** `os.Stdout` належить виключно `reporter.JSONLReporter` (рівно 7 полів `CheckResult`, RFC3339 UTC `Z`, `sync.Mutex`), тоді як `internal/logger` (`log/slog`, `syncWriter`) пише лише у `stderr` та опційний файл.
3. **Fail-Fast до мережевих запитів:** спільний суворий JSON-парсер `internal/config` (відрізняє відсутні поля від `null`, відхиляє невідомі поля, перевіряє `warning_threshold_ms < timeout_ms` з урахуванням дефолтів) використовується як при старті CLI, так і в `POST /api/v1/resources` (`ConfigError.Invariant` розділяє `422 CONFIG_ERROR` та `400 VALIDATION_ERROR`).
4. **Єдиний `RLock` для атомарності зрізів:** `MemoryStore.ListByStatus` і `MemoryStore.Summary` виконують прохід по `resources` і `results` під одним `sync.RWMutex.RLock()`, що математично гарантує інваріант `Total == Up + Degraded + Down + Pending` під конкурентним навантаженням.
5. **Контракт `404 RESOURCE_NOT_FOUND` до першої перевірки:** `GET /api/v1/resources/{id}/results` для ресурсу без завершеного `CheckResult` повертає `404` із `store.ErrResultNotFound` (обгортає `domain.ErrNotFound`), зберігаючи чисту схему `CheckResult` без `null`-полів.
6. **Відмова від `status=PENDING`:** збережено незмінність `REQ-NF-007` (`{"UP","DEGRADED","DOWN"}`); кількість ще не перевірених ресурсів спостерігається через `HealthSummary.pending`.
7. **Координований Graceful Shutdown без фіктивного `DOWN`:** при `SIGINT`/`SIGTERM` скасування `runCtx` перериває активні запити; якщо перевірка перервана скасуванням без HTTP-відповіді (`HTTPCode == 0`), воркер не записує помилковий `DOWN`.

---

## 5. Підсумок закриття ризиків (`RISK-001..017`) та відомі технічні нюанси

Усі 17 ризиків із [`docs/risk_register.md`](../docs/risk_register.md) переведено у контрольований/закритий стан:
- **Доменні й мережеві (`RISK-001`, `RISK-002`, `RISK-004`, `RISK-005`, `RISK-006`, `RISK-013`, `RISK-014`, `RISK-016`):** закрито 298 автоматизованими тестами з `-race` (покриття `88.1%–100.0%`) та 52 живими сценаріями у WSL2 (`logs/docs-verification.md`).
- **Конкурентність (`RISK-003`):** `0 DATA RACE` у всіх 9 тестових пакетах, включно з 24-горутинним стрес-тестом `MemoryStore` і 50×20 конкурентним тестом `JSONLReporter`.
- **Залежності та межі (`RISK-011`, `RISK-015`):** `0` зовнішніх залежностей у `go.mod`, `OUT_OF_SCOPE_CLEAN`.
- **Процесні й артефактні (`RISK-007`, `RISK-008`, `RISK-009`, `RISK-010`, `RISK-012`, `RISK-017`):** закрито 9 контрольними точками (Gates), автоматичним аудитом 7-ланкової матриці (6/6 інваріантів, 123/123 тестів) і змістовною валідацією у [`logs/lab6-final-gate.md`](lab6-final-gate.md).

### Відомі технічні нюанси середовища (чесно задокументовані)
1. **`covdata` на `cmd/gouptime`:** у мінімальному toolchain `go1.26.2` відсутня допоміжна утиліта `covdata`, через що `go test -race -cover ./...` завершується помилкою на пакеті без `*_test.go`. Покриття вимірюється командою `go test -v -race -cover -count=1 ./internal/... ./tests/...`, а `cmd/gouptime` перевіряється живим виконанням бінарника `go build -race`.
2. **Попередження версії Node у Redocly CLI:** у локальному WSL2 встановлено `/usr/bin/node v18.19.1`, тому `@redocly/cli` виводить попередження `Expected: ">=22.13.0"`, але повністю виконує валідацію `spec/openapi.yaml` із кодом виходу `0` (`Woohoo! Your API description is valid.`).

---

## 6. Зведена таблиця 10 фінальних артефактів ЛР № 6

| № | Артефакт ЛР № 6 | Шлях / Git-об'єкт |
|---:|---|---|
| 1 | Coding Convention та приведений код | [`docs/coding_convention.md`](../docs/coding_convention.md), `cmd/gouptime/main.go`, `internal/**/*.go`, `tests/*.go` |
| 2 | Актуалізовані Go doc comments і технічні коментарі | Усі 9 виробничих пакетів (`103/103` експортованих символів) + `TC-OAPI-001..005` у `tests/openapi_contract_test.go` |
| 3 | API-довідник та технічна документація архітектури | [`docs/api_design.md`](../docs/api_design.md) (`v1.1.0`), [`docs/api_reference.md`](../docs/api_reference.md) |
| 4 | Оновлений `README.md` із розгортанням та запуском | [`README.md`](../README.md) |
| 5 | Документація користувача | [`docs/user_guide.md`](../docs/user_guide.md) |
| 6 | Звіт перевірки документації проти коду, інтерфейсу та живого виконання | [`logs/docs-verification.md`](docs-verification.md) |
| 7 | Завершена матриця простежуваності + звіт автоматичного аудиту | [`spec/traceability_matrix.md`](../spec/traceability_matrix.md), [`logs/traceability-audit.md`](traceability-audit.md) |
| 8 | Підсумковий журнал SDD-проєкту | [`logs/sdd-project-summary.md`](sdd-project-summary.md) |
| 9 | Протокол фінальної контрольної точки `FINAL-GATE` | [`logs/lab6-final-gate.md`](lab6-final-gate.md) *(історичний [`logs/lab5-final-gate.md`](lab5-final-gate.md) не змінювався)* |
| 10 | Стабільне Git-посилання (PR у `main` + анотований тег) | Цільовий релізний тег `v1.1.0` на `main` (`https://github.com/Roma363/PIS/releases/tag/v1.1.0`) |
