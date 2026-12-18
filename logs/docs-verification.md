# Звіт верифікації документації проти коду, інтерфейсу та живого виконання команд (ЛР № 6)

> **Дата верифікації:** 2026-12-18  
> **Гілка:** `feature/lab6-docs-convention-final-validation`  
> **Середовище:** WSL2 Linux (`go1.26.2 linux/amd64`, `gcc`, `curl`, `python3`), ізольована директорія `/tmp/gouptime-lab6-verify-*` (видалена після прогону)  
> **Охоплені документи:** [`README.md`](../README.md), [`docs/user_guide.md`](../docs/user_guide.md), [`docs/api_design.md`](../docs/api_design.md), [`docs/api_reference.md`](../docs/api_reference.md), [`docs/coding_convention.md`](../docs/coding_convention.md)  
> **Підсумок:** **100% PASS (0 розбіжностей)** — усі команди, контракти, 103 експортовані Go-символи, 7 маршрутів REST API та 5 поверхонь інтерфейсу підтверджені.

---

## Частина 1. Живе виконання команд `README.md` та `docs/user_guide.md` (п. 8)

У чистому тимчасовому каталозі `/tmp/gouptime-lab6-verify-*` скомпільовано бінарник із детектором гонитви (`go build -race -o "$WORKDIR/gouptime" ./cmd/gouptime`) і запущено локальний багатопотоковий Python HTTP stub-сервер із контрольованими маршрутами:
- `/ok` (`200 OK`, миттєво → `UP`);
- `/slow` (`180ms` + `200 OK` при `warning_threshold_ms=80`, `timeout_ms=600` → `DEGRADED`);
- `/pending-hold` (`1.8s` + `200 OK` при `timeout_ms=5000` — детермінована фіксація стану `pending` та `404 RESOURCE_NOT_FOUND` до завершення негайної першої перевірки воркера);
- `/redirect3` (`302 -> /r2 -> /r3 -> /ok`, 3 переходи → `UP`);
- `/redirect4` (`302 -> /redirect3`, 4 переходи → `DOWN`, `http_code=0`, `stopped after 3 redirects`);
- `/fail500` (`500` → `DOWN`, `http_code=500`);
- `/timeout` (`1.2s` при `timeout_ms=300` → `DOWN`, `http_code=0`, `context deadline exceeded`).

### 1.1. Таблиця фактичних результатів (52/52 PASS)

| Група перевірок | Сценарій / команда | Фактичний результат | Статус |
|---|---|---|:---:|
| **Збірка та CLI** | `go build -race -o $WORKDIR/gouptime ./cmd/gouptime` | `exit=0`, бінарник створено поза робочим деревом Git | **PASS** |
| **CLI довідка / помилка** | `gouptime --help` та `gouptime --unknown-flag` | `--help`: `exit=0`, `stdout=0 B`, прапорці `-config`, `-addr`, `-log-file` у `stderr`; `--unknown-flag`: `exit=2`, `stdout=0 B` | **PASS** |
| **Fail-Fast конфіг** | Відсутній `missing.json` та невалідний `bad-config.json` (`ftp://`, `warning >= timeout`) | В обох випадках `exit=1`, `stdout=0 B`, подія `config.load.failed` у `stderr`, `stub_hits=0` | **PASS** |
| **Адреса bind** | `GOUPTIME_ADDR=127.0.0.1:<p1>` та перевизначення через `--addr 127.0.0.1:<p2>` | `GET /api/v1/summary` → `200` (`{"total":0,"up":0,"degraded":0,"down":0,"pending":0}`); `--addr` перевизначив `GOUPTIME_ADDR`, `GET /api/v1/resources` → `200 []` | **PASS** |
| **Початковий стан & Read-Only Summary** | `GET /api/v1/summary`, `GET /api/v1/resources` | Після завершення стартових перевірок: `{"total":6,"up":2,"degraded":1,"down":3,"pending":0}`; повторний `GET /api/v1/summary` додав `0` рядків у `checks.jsonl` (`6->6`) і `0` хітів на stub (`12->12`); список відсортовано за `id` | **PASS** |
| **`pending` до першої перевірки** | `POST /api/v1/resources` (`/pending-hold`, `timeout_ms=5000`) → миттєві `GET /api/v1/summary` і `GET /api/v1/resources/res-pending/results` | `POST` → `201 Created`; `GET /summary` → `{"total":7,"up":2,"degraded":1,"down":3,"pending":1}`; `GET /results` → `404 RESOURCE_NOT_FOUND` (плоский `ErrorResponse`) | **PASS** |
| **Дефолти та `GET /{id}`** | `POST /api/v1/resources` (`{"id":"res-default","url":".../ok"}`) → `GET /api/v1/resources/res-default` | `201 Created` з `interval_seconds=10`, `timeout_ms=2000`, `warning_threshold_ms=800`; `GET /{id}` → `200 OK` | **PASS** |
| **Синхронні перевірки та `LastResult`** | `POST /api/v1/resources/{id}/checks` + `GET .../results` для всіх 6 кейсів | `res-ok` (`UP/200/3ms`), `res-slow` (`DEGRADED/200/184ms`), `res-redir3` (`UP/200/14ms`), `res-500` (`DOWN/500/1ms`), `res-timeout` (`DOWN/0/300ms`), `res-redir4` (`DOWN/0/14ms`); кожен виклик додав рівно 1 JSONL-рядок із 7 полями і UTC `Z`, `GET /results` збігся з останнім результатом | **PASS** |
| **Фільтрація `?status=...` і `DELETE`** | `GET /api/v1/resources?status=UP\|DEGRADED\|DOWN`, `DELETE /api/v1/resources/res-slow`, повторні `GET ?status=DEGRADED`, `GET /res-slow`, `GET /summary` | `UP`→4 id, `DEGRADED`→`["res-slow"]`, `DOWN`→3 id (усі відсортовані); `DELETE`→`204` (порожнє тіло); `?status=DEGRADED`→`200 []` (не `null`); `GET /res-slow`→`404 RESOURCE_NOT_FOUND`; `/summary`→`total=7, degraded=0` | **PASS** |
| **Негативні кейси `POST` (7)** | `empty_id`, `ftp_url`, `zero_timeout`, `null_timeout`, `unknown_field` (`400 VALIDATION_ERROR`); `duplicate_id` (`409 DUPLICATE_RESOURCE_ID`); `threshold_ge_timeout` (`422 CONFIG_ERROR`) | 7/7 повернули точний HTTP-код і плоский `ErrorResponse` верхнього рівня (`timestamp` UTC `Z`, `code`, `message`, без вкладеного `error`) | **PASS** |
| **Негативні кейси `404` (4)** | `GET`, `DELETE`, `POST /checks`, `GET /results` для `no-such-id` | 4/4 повернули `404 RESOURCE_NOT_FOUND` | **PASS** |
| **Негативні query `ADD-001` (6)** | `?status=up`, `?status=PENDING`, `?status=`, `?status=UP&status=DOWN`, `?status=UP&foo=bar`, `/summary?foo=1` | 6/6 повернули `400 VALIDATION_ERROR` із непорожнім `details` | **PASS** |
| **Ізоляція `stdout` JSONL** | Автоматичний парсинг `$WORKDIR/checks.jsonl` | 14/14 рядків — валідний JSON, рівно 7 ключів `{"timestamp","id","url","status","http_code","latency_ms","error"}`, UTC `Z`, `status ∈ {UP,DEGRADED,DOWN}`, `0` ключів системного логера | **PASS** |
| **Системні логи (`stderr` + `--log-file`)** | Автоматичний парсинг `gouptime.sys.log` і `stderr.log` | 100% валідний JSON, UTC `time`, зафіксовано 17 подій із 6 активних компонентів (`api`, `config`, `lifecycle`, `probe`, `scheduler`, `store`), `0` панік (`api.panic.recovered` відсутня) | **PASS** |
| **Graceful Shutdown (`SIGTERM` + `SIGINT`)** | Окремі сигнали `SIGTERM` і `SIGINT` | Обидва завершилися з `exit=0`; у логах `lifecycle.signal.received` (`terminated` / `interrupt`), `scheduler.shutdown.complete`, `lifecycle.shutdown.complete`; **0** файлів стану створено на диску | **PASS** |

---

## Частина 2. Перевірка API-документації проти коду та `spec/openapi.yaml` (п. 9)

Автоматизований Go AST-аудитор та скрипт звірки контрактів перевірили відповідність [`docs/api_reference.md`](../docs/api_reference.md) і [`docs/api_design.md`](../docs/api_design.md) фактичному коду та [`spec/openapi.yaml`](../spec/openapi.yaml) (`v1.1.0`):

| Перевірка | Обсяг звірки | Результат | Статус |
|---|---|---|:---:|
| Експортовані Go-символи (типи, інтерфейси, функції, методи експортованих типів, константи, sentinel-помилки) у 8 пакетах `internal/*` + CLI `cmd/gouptime` | `103` експортовані символи проти `docs/api_reference.md` | `103/103` задокументовано (`MISSING_IN_API_REF=0`) | **PASS** |
| Зареєстровані маршрути `mux.HandleFunc` у `internal/api/server.go` | 7 маршрутів `/api/v1/*` проти `spec/openapi.yaml`, `docs/api_reference.md`, `docs/api_design.md`, `README.md`, `docs/user_guide.md` | 7/7 маршрутів повністю збігаються у всіх 4 документах і OpenAPI | **PASS** |
| JSON-теги структур (`domain.Resource`, `domain.CheckResult`, `domain.HealthSummary`, `api.ErrorResponse`, `api.ErrorDetail`) | 5 структур проти `spec/openapi.yaml` та `docs/api_reference.md` | `5/5` структур — 100% збіг імен полів JSON | **PASS** |
| Коди помилок (`ErrorCode`) та плоска схема `ErrorResponse` | `CONFIG_ERROR`, `VALIDATION_ERROR`, `DUPLICATE_RESOURCE_ID`, `RESOURCE_NOT_FOUND` | 4/4 коди узгоджені; історичну помилку `README.md` (`error.code`/`error.message`) повністю усунуто | **PASS** |
| Валідація `spec/openapi.yaml` через Redocly CLI | `@redocly/cli lint spec/openapi.yaml` | `exit=0` (`validated in 148ms`, 0 помилок) | **PASS** |

---

## Частина 3. Перевірка користувацької документації проти фактичного інтерфейсу (п. 10)

Оскільки GUI належить до Out-of-Scope (`spec/srs.md` §2.2), перевірено всі 5 поверхонь інтерфейсу системи у [`README.md`](../README.md) та [`docs/user_guide.md`](../docs/user_guide.md):

| Поверхня інтерфейсу | Фактична реалізація в коді | Стан документації | Статус |
|---|---|---|:---:|
| 1. CLI-прапорці, env та коди виходу | `--config` (`config.json`), `--addr` (`127.0.0.1:8080`), `--log-file` (`""`), `GOUPTIME_ADDR`, коди `0`/`1`/`2` (`cmd/gouptime/main.go`) | Точно описано і перевірено живим запуском | **PASS** |
| 2. Конфігурація `config.json` | `resources`, `id`, `url`, `interval_seconds=10`, `timeout_ms=2000`, `warning_threshold_ms=800`, заборона `null` і невідомих полів (`internal/config/`) | Точно описано включно з Fail-Fast та інваріантом `warning < timeout` | **PASS** |
| 3. Потік `stdout` JSONL | 7 полів (`timestamp`, `id`, `url`, `status`, `http_code`, `latency_ms`, `error`), UTC `Z`, `UP`/`DEGRADED`/`DOWN` (`internal/domain/`, `internal/reporter/`) | Точно описано з прикладами `python3` (без залежності від `jq`) | **PASS** |
| 4. Системний логер (`stderr` / `--log-file`) | 7 компонентів (`config`, `probe`, `reporter`, `scheduler`, `store`, `api`, `lifecycle`) і 23 події (`internal/logger/logger.go`) | Усі 7 компонентів і 23 події задокументовано в `docs/api_reference.md`, ключові сценарії — у `docs/user_guide.md` | **PASS** |
| 5. REST API `/api/v1` (`v1.1.0`) | Усі 7 операцій, `ADD-001` (`?status=...`, `/summary`), плоский `ErrorResponse` (`internal/api/`) | Усі 7 операцій, приклади `curl` і коди помилок повністю відповідають реальному серверу | **PASS** |

**Висновок Етапу 4:** виправлень у документації не потрібно — усі 52 живі перевірки, 103 Go-символи, 7 маршрутів та 5 поверхонь інтерфейсу пройшли верифікацію зі 100% відповідністю.
