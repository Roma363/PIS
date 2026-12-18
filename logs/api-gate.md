# Звіт API-GATE

## Метадані

| Поле | Значення |
|---|---|
| Проєкт | GoUptime |
| Лабораторна робота | №4 → №5 (Етап 0 — закриття передумов API-GATE) |
| Гілка | `feature/lab5-gouptime-implementation` |
| Попередній аудит (Лаб №4) | 2026-11-02 (`BLOCKED / NO-GO` через обмеження Prism 5.16.0) |
| Повторна верифікація контракту | 2026-12-17 (WSL2 Linux: Redocly CLI + Go contract test `-race`) |
| Поточне рішення | **GO** |
| Людське схвалення | **Підтверджено людиною (`GO`, 2026-12-17)** |

## Критерії gate

| № | Критерій | Доказ | Статус | Наступна дія |
|---:|---|---|:---:|---|
| 1 | Існує контракт OpenAPI 3.0.3 | `spec/openapi.yaml`, `spec/srs.md` | **PASS — задокументовано** | Людський перегляд |
| 2 | Існують шість необхідних операцій та operationId | Шляхи та operationId в OpenAPI | **PASS — контракт** | Людський перегляд |
| 3 | Існують схеми, обов'язкові поля, enum та посилання | `spec/openapi.yaml`, `docs/api_design.md` | **PASS — контракт** | Runtime-тести в лабораторній №5 |
| 4 | Дефолти та обмеження описані | Дефолти/minimum в OpenAPI, SRS та опис API | **PASS — описано** | Перевірити дефолти та міжполе́вий інваріант у лабораторній №5 |
| 5 | Описані модель помилки та відповіді `400/404/409/422` | `ErrorResponse`, `ErrorCode`, `ErrorDetail`, відповіді операцій (`TestOpenAPIContract_ErrorResponseSchemaDefinition`) | **PASS — контракт + Go test** | Перевірити фактичне відображення кодів у лабораторній №5 |
| 6 | OpenAPI пройшла автоматичну валідацію | Нативний Linux Redocly lint (`spec/openapi.yaml: validated in 99ms`, exit code `0`); журнал збережено у `logs/openapi-validation.log` | **PASS — виконано і збережено** | Людський перегляд |
| 7 | Сценарії POS/BDD/NEG (включно з `NEG-001/003/004 → 400`) перевірені без послаблення контракту | `tests/openapi_contract_test.go` (`go test -v -race -count=1 ./tests/...`, PASS): парсить `spec/openapi.yaml`, доводить відхилення `NEG-001/003/004` схемою `ResourceCreateRequest` та наявність відповіді `400 VALIDATION_ERROR` зі схемою `ErrorResponse` | **PASS — Go contract test** | Runtime-перевірка реального Go API у `TASK-026..028` |
| 8 | Схемні та доменні обмеження перевірені | Redocly lint + `tests/openapi_contract_test.go` перевіряють `required`, `minLength`, `minimum`, `nullable: false`, `pattern`, `additionalProperties: false`, дефолти `10/2000/800` і документування `422 CONFIG_ERROR` (`warning_threshold_ms >= timeout_ms`) | **PASS (контракт) / PARTIAL (runtime)** | Міжпольовий runtime-тест у `TASK-005..006`, `TASK-026..028` |
| 9 | Матриця трасування відповідає OpenAPI | `spec/traceability_matrix.md`, усі `x-srs-requirements` мають записи в матриці | **PASS — трасування** | Людський перегляд |
| 10 | Обсяг робіт не містить БД/UI/дискового стану | SRS, опис API та OpenAPI | **PASS — межі задокументовано** | Перевірити під час лабораторної №5 |

Статуси PASS у критеріях 1–10 підтверджують коректність формального контракту OpenAPI 3.0.3 та автоматизованого контрактного тесту `tests/openapi_contract_test.go`, але не означають, що runtime-поведінка Go реалізована або перевірена. Поведінка реального Go REST API, `in-memory store`, scheduler, probe, JSONL у `stdout` і системного логера перевіряється в Етапі 2 (`TASK-003..030`, включно з повторним runtime-gate `TASK-028`).

## Ризики

| Ризик | Доказ | Статус | Наступна дія |
|---|---|:---:|---|
| `RISK-001` / `RISK-008`: межі статусів та `warning_threshold_ms < timeout_ms` | Правила задокументовані; порівняння двох полів не виражається окремими `minimum` | **PARTIAL** | Граничні та міжполе́ві тести в лабораторній №5 |
| `RISK-013`: null та непозитивні значення | Схема має `nullable: false`, `minimum: 1`, `additionalProperties: false`; `tests/openapi_contract_test.go` підтверджує відхилення `NEG-001/003/004` і мапінг `400 VALIDATION_ERROR` (`ErrorResponse`) без послаблення `spec/openapi.yaml` | **PASS (контракт)** | Runtime Go API-тести в `TASK-005..006`, `TASK-026..028` |
| `RISK-015`: розширення обсягу робіт | Контракт не містить БД, UI або зовнішніх сповіщень | **PASS — задокументовано** | Перевірити під час реалізації та перегляду |

## Відтворюваність (WSL2 Linux / bash)

Історичний звіт mock-перевірки Prism збережено у [`mock-api-verification.md`](mock-api-verification.md). Для відтворення контрактної верифікації Етапу 0 у WSL2 виконайте:

```bash
# 1. Валідація OpenAPI через нативний Linux Redocly CLI (не викликати Windows /mnt/.../npx)
PATH="/usr/bin:/bin:/usr/local/bin" /usr/bin/npx --yes @redocly/cli lint spec/openapi.yaml 2>&1 | tee logs/openapi-validation.log

# 2. Автоматизований контрактний Go-тест із детектором гонитви даних (-race)
go test -v -race -count=1 ./tests/...
```

*Примітка щодо Redocly CLI:* під час запуску на нативному `/usr/bin/node v18.19.1` `@redocly/cli` виводить попередження про версію рушія (`>=22.13.0`), але успішно виконує валідацію `spec/openapi.yaml` за 99 ms із кодом повернення `0` (повний вивід збережено у [`openapi-validation.log`](openapi-validation.log)).

## Рішення (`API-GATE` — **GO**)

Усі контрактні блокери попереднього звіту усунуто без послаблення `spec/openapi.yaml` та `spec/srs.md`:
- збережено фактичний вивід автоматичної валідації OpenAPI у [`logs/openapi-validation.log`](openapi-validation.log) (`exit 0`, `validated in 99ms`);
- автоматизований контрактний Go-тест [`tests/openapi_contract_test.go`](../tests/openapi_contract_test.go) (`go test -v -race -count=1 ./tests/...`) успішно перевірив структуру схеми `ErrorResponse` (`ErrorCode`, `ErrorDetail`), довів відхилення невалідних запитів `NEG-001`, `NEG-003`, `NEG-004` схемою `ResourceCreateRequest` із мапінгом на `400 VALIDATION_ERROR` (`ErrorResponse`), а також узгодженість усіх 6 операцій, дефолтів `10/2000/800`, `POS-001..006`, `NEG-002/005/006` та `BDD-001..003`.

**Рішення людини (Decision Maker / Roma363):**
- [x] **GO** — затвердити контрактний `API-GATE` і дозволити перехід до Етапу 1 (архітектура й `TASK-002`) та Етапу 2 (реалізація GoUptime, із повторним runtime-gate `TASK-028`).
- [ ] **REVISE** — повернути на доопрацювання (вказати зауваження).
- [ ] **STOP** — зупинити перехід до наступного етапу.

**Підпис арбітра:** **Human (Decision Maker) / Benza Roman (`Roma363`)**
