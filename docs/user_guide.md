# GoUptime — Посібник користувача (User Guide)

> **Версія контракту:** `v1.1.0` (`spec/openapi.yaml`)  
> **Середовище:** Linux / WSL2 (`go1.26.2`, стандартні утиліти `curl` та `python3` — без обов'язкової залежності від `jq`).

---

## 1. Огляд можливостей та інтерфейсу системи

**GoUptime** — консольний фоновий мікросервіс для періодичного моніторингу доступності HTTP/HTTPS-ресурсів із повним зберіганням оперативного стану в пам'яті процесу (`REQ-NF-001`, `REQ-NF-005`).

Графічний інтерфейс (вебпанель / GUI) свідомо не входить до меж системи (`spec/srs.md` §2.2). Взаємодія користувача й автоматизованих скриптів із GoUptime відбувається через **5 поверхонь інтерфейсу**:

1. **CLI-прапорці та змінні середовища** (`--config`, `--addr`, `--log-file`, `GOUPTIME_ADDR`).
2. **Локальний файл конфігурації** (`config.json`).
3. **Потік результатів перевірок `stdout`** (JSON Lines, рівно 7 полів на рядок).
4. **Потік системних подій `stderr` / `--log-file`** (структурований JSON `log/slog`).
5. **REST API `/api/v1`** (7 HTTP-операцій керування ресурсами, синхронних перевірок, фільтрації за статусом та агрегованого зрізу).

---

## 2. Підготовка файлу конфігурації `config.json`

### 2.1. Мінімальний приклад (із застосуванням дефолтів)

Якщо вказати лише обов'язкові поля `id` та `url`, GoUptime автоматично підставляє дефолтні параметри (`REQ-F-005`): `interval_seconds = 10`, `timeout_ms = 2000`, `warning_threshold_ms = 800`.

```json
{
  "resources": [
    {
      "id": "kpi-main",
      "url": "https://kpi.ua"
    }
  ]
}
```

### 2.2. Повний приклад

```json
{
  "resources": [
    {
      "id": "service-fast",
      "url": "http://127.0.0.1:9000/ok",
      "interval_seconds": 10,
      "timeout_ms": 2000,
      "warning_threshold_ms": 800
    },
    {
      "id": "service-slow",
      "url": "http://127.0.0.1:9000/slow",
      "interval_seconds": 15,
      "timeout_ms": 600,
      "warning_threshold_ms": 80
    }
  ]
}
```

### 2.3. Правила Fail-Fast валідації

Конфігурація перевіряється повністю **до** відкриття HTTP-порту й до виконання першого мережевого запиту (`REQ-NF-006`). За будь-якого порушення процес виводить подію `config.load.failed` у `stderr`, записує `0` байт у `stdout` і завершується з кодом `1`:

| Порушення | Причина відхилення |
|---|---|
| Файл не існує або нечитабельний | Помилка читання (`REQ-F-001`). |
| Відсутнє поле `resources`, `resources: null` або не масив | Обов'язковий кореневий масив (`REQ-F-002`). |
| Порожній або пробільний `id` чи `url`, або їх відсутність | Обов'язкові непорожні рядки (`REQ-F-002`). |
| Повторюваний `id` у масиві `resources` | Ідентифікатори мають бути унікальними (`REQ-F-003`). |
| URL не `http://` / `https://` (наприклад, `ftp://`) або порожній хост | Підтримуються лише HTTP/HTTPS із валідним хостом (`REQ-F-004`). |
| Значення `null`, неціле число або `<= 0` у числових полях | Числові поля мають бути цілими `> 0` і не `null` (`REQ-F-006`). |
| `warning_threshold_ms >= timeout_ms` (включно з комбінацією з дефолтами, наприклад `timeout_ms: 500` при дефолтному `warning_threshold_ms: 800`) | Порушення доменного інваріанта `warning_threshold_ms < timeout_ms` (`REQ-F-006`). |
| Будь-яке невідоме поле на кореневому рівні або всередині ресурсу | Сувора схема `additionalProperties: false`. |

Приклад перевірки Fail-Fast запуску:

```bash
/tmp/gouptime --config /tmp/missing.json
echo "exit_code=$?"
# Очікується: exit_code=1, stdout порожній, у stderr — подія config.load.failed
```

---

## 3. Збірка, запуск та керування адресою

### 3.1. Збірка та довідка CLI

```bash
go build -race -o /tmp/gouptime ./cmd/gouptime

# Довідка прапорців (виводиться у stderr, код виходу 0)
/tmp/gouptime --help

# Невідомий прапорець (код виходу 2)
/tmp/gouptime --unknown-flag
```

### 3.2. Пріоритет адреси HTTP-сервера (`--addr` vs `GOUPTIME_ADDR`)

```bash
# 1. За замовчуванням слухає 127.0.0.1:8080
/tmp/gouptime --config config.json

# 2. Через змінну середовища GOUPTIME_ADDR
GOUPTIME_ADDR=127.0.0.1:18081 /tmp/gouptime --config config.json

# 3. Явний прапорець --addr завжди перевизначає GOUPTIME_ADDR
GOUPTIME_ADDR=127.0.0.1:18081 /tmp/gouptime --config config.json --addr 127.0.0.1:18082
```

### 3.3. Рекомендований запуск із розділенням потоків

```bash
/tmp/gouptime \
  --config /tmp/config.json \
  --addr 127.0.0.1:8080 \
  --log-file /tmp/gouptime.sys.log \
  > /tmp/checks.jsonl \
  2> /tmp/stderr.log &
GOUPTIME_PID=$!
```

- `/tmp/checks.jsonl` — лише чистий потік JSONL-результатів перевірок (`stdout`).
- `/tmp/gouptime.sys.log` і `/tmp/stderr.log` — ідентичний потік системних JSON-подій (`log/slog`).

---

## 4. Читання й аналіз потоку `stdout` JSONL

Кожна завершена перевірка (як фонова з планувальника, так і синхронна через `POST /api/v1/resources/{id}/checks`) додає у `stdout` рівно один JSON-рядок із **7 полями**:

| Поле | Тип | Опис |
|---|---|---|
| `timestamp` | `string` | Час завершення перевірки у форматі RFC3339 UTC (суфікс `Z`). |
| `id` | `string` | Ідентифікатор перевіреного ресурсу. |
| `url` | `string` | Цільовий URL ресурсу. |
| `status` | `string` | Один із трьох станів: `"UP"`, `"DEGRADED"` або `"DOWN"`. |
| `http_code` | `int` | Кінцевий HTTP-код після обробки до 3 редиректів, або `0` за відсутності відповіді. |
| `latency_ms` | `int` | Загальна виміряна затримка запиту в мілісекундах (`>= 0`). |
| `error` | `string` | Порожній рядок `""` при успішній HTTP-відповіді або текст помилки при тайм-ауті / мережевому збої / перевищенні 3 редиректів. |

### Приклади рядків `checks.jsonl`

```json
{"timestamp":"2026-12-18T12:00:01.102Z","id":"svc-ok","url":"http://127.0.0.1:9000/ok","status":"UP","http_code":200,"latency_ms":4,"error":""}
{"timestamp":"2026-12-18T12:00:01.290Z","id":"svc-slow","url":"http://127.0.0.1:9000/slow","status":"DEGRADED","http_code":200,"latency_ms":182,"error":""}
{"timestamp":"2026-12-18T12:00:01.305Z","id":"svc-500","url":"http://127.0.0.1:9000/fail500","status":"DOWN","http_code":500,"latency_ms":2,"error":""}
{"timestamp":"2026-12-18T12:00:01.701Z","id":"svc-timeout","url":"http://127.0.0.1:9000/timeout","status":"DOWN","http_code":0,"latency_ms":301,"error":"Get \"http://127.0.0.1:9000/timeout\": context deadline exceeded"}
```

### Швидка перевірка JSONL через `python3`

```bash
python3 -c '
import json, sys
for i, line in enumerate(open("/tmp/checks.jsonl"), 1):
    rec = json.loads(line)
    print(f"{i}: {rec[\"timestamp\"]} {rec[\"id\"]} -> {rec[\"status\"]} (http={rec[\"http_code\"]}, {rec[\"latency_ms\"]}ms)")
'
```

---

## 5. Читання системних JSON-логів (`stderr` / `--log-file`)

Кожен рядок системного логу є валідним JSON-об'єктом із полями `time` (UTC), `level`, `msg`, `component`, `event` та контекстними атрибутами. Ключові групи подій:

- **Конфігурація (`config`):** `config.load.start`, `config.load.success`, `config.load.failed`.
- **Життєвий цикл (`lifecycle`):** `lifecycle.startup`, `lifecycle.signal.received`, `lifecycle.shutdown.complete`, `lifecycle.listen.failed`, `lifecycle.server.failed`, `lifecycle.http_shutdown.failed`.
- **Сховище (`store`):** `store.resource.created`, `store.resource.deleted`, `store.result.updated`.
- **Планувальник (`scheduler`):** `scheduler.worker.started`, `scheduler.worker.stopped`, `scheduler.shutdown.complete`.
- **Перевірки (`probe`):** `probe.start`, `probe.redirect`, `probe.completed`.
- **REST API (`api`):** `api.request`, `api.response`, `api.validation.failed`, `api.panic.recovered`.

Приклад перегляду подій помилок і попереджень через `python3`:

```bash
python3 -c '
import json
for line in open("/tmp/gouptime.sys.log"):
    ev = json.loads(line)
    if ev.get("level") in ("WARN", "ERROR"):
        print(ev["time"], ev["level"], ev["component"], ev["event"], ev)
'
```

---

## 6. Керування ресурсами й перевірками через REST API (`/api/v1`)

Усі приклади нижче використовують базову адресу `BASE=http://127.0.0.1:8080`.

### 6.1. Отримати список усіх ресурсів (`GET /api/v1/resources`)

```bash
curl --max-time 5 -sS "$BASE/api/v1/resources" | python3 -m json.tool
```

Повертає `200 OK` і JSON-масив `Resource`, відсортований за `id` за зростанням (`[]`, якщо ресурсів немає).

### 6.2. Зареєструвати новий ресурс (`POST /api/v1/resources`)

```bash
# Мінімальний запит — числові поля отримають дефолти (10 / 2000 / 800)
curl --max-time 5 -i -sS -X POST "$BASE/api/v1/resources" \
  -H "Content-Type: application/json" \
  -d '{"id":"new-service","url":"http://127.0.0.1:9000/ok"}'
```

Повертає `201 Created`, повний об'єкт `Resource` із підставленими дефолтами, та негайно запускає фоновий воркер ресурсу в планувальнику.

### 6.3. Отримати конфігурацію одного ресурсу (`GET /api/v1/resources/{id}`)

```bash
curl --max-time 5 -sS "$BASE/api/v1/resources/new-service" | python3 -m json.tool
```

Повертає `200 OK` із `Resource` або `404 Not Found` (`RESOURCE_NOT_FOUND`).

### 6.4. Виконати позачергову синхронну перевірку (`POST /api/v1/resources/{id}/checks`)

```bash
curl --max-time 5 -sS -X POST "$BASE/api/v1/resources/new-service/checks" | python3 -m json.tool
```

Повертає `200 OK` із `CheckResult` (навіть якщо цільовий ресурс повернув `500` чи тайм-аут — у цьому випадку `status: "DOWN"`), оновлює `LastResult` у пам'яті та додає 1 JSONL-рядок у `stdout`.

### 6.5. Отримати останній результат перевірки (`GET /api/v1/resources/{id}/results`)

```bash
curl --max-time 5 -sS "$BASE/api/v1/resources/new-service/results" | python3 -m json.tool
```

Повертає `200 OK` з останнім `CheckResult`. Якщо ресурс щойно створений і перша перевірка ще не завершилася, повертає `404 Not Found` (`code: "RESOURCE_NOT_FOUND"`).

### 6.6. Видалити ресурс (`DELETE /api/v1/resources/{id}`)

```bash
curl --max-time 5 -i -sS -X DELETE "$BASE/api/v1/resources/new-service"
```

Повертає `204 No Content` без тіла відповіді, зупиняє воркер ресурсу та видаляє ресурс і його `LastResult` із пам'яті. Повторний `GET` або `DELETE` поверне `404 RESOURCE_NOT_FOUND`.

---

## 7. Сценарії спостереження `ADD-001` (`?status=...` та `/api/v1/summary`)

### 7.1. Фільтрація ресурсів за статусом (`GET /api/v1/resources?status=...`)

```bash
# Дозволені лише точні значення у верхньому регістрі: UP, DEGRADED, DOWN
curl --max-time 5 -sS "$BASE/api/v1/resources?status=UP" | python3 -m json.tool
curl --max-time 5 -sS "$BASE/api/v1/resources?status=DEGRADED" | python3 -m json.tool
curl --max-time 5 -sS "$BASE/api/v1/resources?status=DOWN" | python3 -m json.tool
```

Особливості поведінки:
- ресурси без жодної завершеної перевірки (`pending`) **не входять** у жоден відфільтрований список (`?status=UP|DEGRADED|DOWN`), але присутні у загальному `GET /api/v1/resources`;
- якщо ресурсів із запитаним статусом немає, повертається `200 OK` і порожній масив `[]` (не `null`);
- параметр **регістрозалежний**: `?status=up`, `?status=PENDING`, `?status=`, дублікати `?status=UP&status=DOWN` та зайві параметри `?status=UP&foo=bar` повертають `400 VALIDATION_ERROR`.

### 7.2. Агрегований зріз стану (`GET /api/v1/summary`)

```bash
curl --max-time 5 -sS "$BASE/api/v1/summary" | python3 -m json.tool
```

Приклад відповіді (`200 OK`):

```json
{
  "total": 4,
  "up": 1,
  "degraded": 1,
  "down": 1,
  "pending": 1
}
```

Гарантії `GET /api/v1/summary`:
- завжди виконується атомарний інваріант `total == up + degraded + down + pending`;
- поле `pending` показує кількість зареєстрованих ресурсів, для яких ще не завершено жодної перевірки (воно не належить до `AvailabilityStatus`);
- операція суто read-only: не виконує жодного HTTP GET до цільових ресурсів і не пише у `stdout`;
- будь-які query-параметри (наприклад, `GET /api/v1/summary?foo=1`) відхиляються з `400 VALIDATION_ERROR`.

---

## 8. Довідник і діагностика помилок REST API

Усі помилки повертаються у плоскій структурі `ErrorResponse` верхнього рівня (`timestamp`, `code`, `message`, опційно `details`):

| HTTP-код | `code` | Типовий запит-причина | Як виправити |
|---|---|---|---|
| `400 Bad Request` | `VALIDATION_ERROR` | Порожній `id`/`url`, схема `ftp://`, `timeout_ms: 0`, `null`, невідоме поле JSON, невалідний `?status=up` / `?status=PENDING` або зайвий query-параметр. | Перевірити поле `details` у відповіді та передати валідні значення за контрактом. |
| `404 Not Found` | `RESOURCE_NOT_FOUND` | Неіснуючий `{id}` у `GET`/`DELETE`/`POST checks`/`GET results`, або запит `GET /api/v1/resources/{id}/results` до завершення першої перевірки ресурсу. | Перевірити список активних ресурсів через `GET /api/v1/resources` або запустити перевірку через `POST /api/v1/resources/{id}/checks`. |
| `409 Conflict` | `DUPLICATE_RESOURCE_ID` | `POST /api/v1/resources` із `id`, який уже існує в пам'яті. | Використати унікальний `id` або попередньо видалити старий ресурс через `DELETE`. |
| `422 Unprocessable Entity` | `CONFIG_ERROR` | Порушення інваріанта `warning_threshold_ms >= timeout_ms` (включно з випадком `timeout_ms <= 800` без явного `warning_threshold_ms`). | Задати `warning_threshold_ms` строго меншим за `timeout_ms`. |

Приклад відповіді `400 VALIDATION_ERROR` на `GET /api/v1/resources?status=PENDING`:

```json
{
  "timestamp": "2026-12-18T12:05:00.123Z",
  "code": "VALIDATION_ERROR",
  "message": "Invalid request parameters",
  "details": [
    {
      "field": "status",
      "issue": "must be one of UP, DEGRADED, DOWN"
    }
  ]
}
```

---

## 9. Коректне завершення роботи та типові операційні сценарії (Troubleshooting)

### 9.1. Зупинка сервісу (`SIGTERM` / `SIGINT`)

```bash
kill -TERM "$GOUPTIME_PID"
wait "$GOUPTIME_PID"
echo "exit_code=$?"
# Очікується: exit_code=0
```

У системному лозі (`--log-file` / `stderr`) фіксуються події `lifecycle.signal.received`, `scheduler.shutdown.complete` і `lifecycle.shutdown.complete`. Стан ресурсів та результатів на диск **не зберігається** (`REQ-NF-005`): після нового запуску сервіс завантажує лише початковий `config.json`.

### 9.2. Типові проблеми та рішення

| Симптом | Причина | Дія |
|---|---|---|
| Процес одразу виходить із кодом `1`, у `stderr` `config.load.failed` | Невірний шлях `--config`, невалідний JSON, `null`, невідоме поле або `warning_threshold_ms >= timeout_ms`. | Перевірити поле `error` у записі `config.load.failed` і виправити `config.json`. |
| Процес виходить із кодом `1`, у `stderr` `lifecycle.listen.failed` | Порт `--addr` / `GOUPTIME_ADDR` вже зайнятий іншим процесом. | Вказати вільний порт через `--addr 127.0.0.1:<port>`. |
| `GET /api/v1/resources/{id}/results` повертає `404 RESOURCE_NOT_FOUND` одразу після `POST /api/v1/resources` | Ресурс зареєстрований, але перша перевірка ще триває (`pending` у `/api/v1/summary`). | Дочекатися завершення першої перевірки або викликати `POST /api/v1/resources/{id}/checks`. |
| `POST /api/v1/resources` із `{"id":"x","url":"https://...","timeout_ms":500}` повертає `422 CONFIG_ERROR` | Пропущений `warning_threshold_ms` отримує дефолт `800`, що порушує `800 < 500`. | Явно передати `warning_threshold_ms` менший за `500` (наприклад, `200`). |
| Ресурс показує `status: "DOWN"`, `http_code: 0` із помилкою `stopped after 3 redirects` | Цільовий URL виконує більше 3 редиректів (`REQ-F-008`). | Перевірити кінцевий URL ресурсу і вказати прямий endpoint без довгого ланцюга редиректів. |
