# Протокол `[STOP — HUMAN SPEC-ADDENDUM-GATE]` — Етап 4 (Адендум `ADD-001`, Варіант B)

> **Статус документа:** **ЗАТВЕРДЖЕНО (`GO`, 2026-12-17)**. Закриває `[STOP — HUMAN SPEC-ADDENDUM-GATE]` (`TASK-031`, `TASK-032`, GitHub Issue `#14`).
> Go-код і тести на цьому етапі **не змінювалися**. `PLAN.md` залишається локальним (`.git/info/exclude`).

## 1. Метадані

| Поле | Значення |
|---|---|
| Проєкт | GoUptime (`github.com/Roma363/gouptime-pis`) |
| Гілка | `feature/lab5-gouptime-implementation` (база `3d8bf37`) |
| Середовище | WSL2, Linux bash, `/usr/bin/node v18.19.1`, `/usr/bin/npx`, `go1.26.2 linux/amd64` |
| Адендум | `ADD-001` — **Варіант B**: Фільтрація ресурсів за статусом (`GET /api/v1/resources?status=UP\|DEGRADED\|DOWN`) та агрегований зріз (`GET /api/v1/summary`, схема `HealthSummary`) |
| Задачі плану | `TASK-031` (оформлення адендуму та контракту), `TASK-032` (`SPEC-ADDENDUM-GATE`) |
| Поза охопленням | Зміни Go-коду і тестів (`TASK-033..035` — лише після `GO` на `SPEC-ADDENDUM-GATE` та `TEST-GATE`) |
| Дата затвердження | 2026-12-17 |
| GitHub Issue | [`#14`](https://github.com/Roma363/PIS/issues/14) (`type:addendum`) |
| Рішення | **GO** (затверджено, 2026-12-17) |

---

## 2. Змінені та створені артефакти Етапу 4

| Файл | Дія | Зміст змін |
|---|---|---|
| [`spec/addendum_001.md`](../spec/addendum_001.md) | Створено | Обґрунтування та межі (`ADD-001`, підтвердження Out-of-Scope), глосарій (`status`, `pending`, `HealthSummary`), стабільні вимоги `REQ-ADD-001..004`, бінарні критерії `AC-ADD-001.1..AC-ADD-004.2`, BDD-сценарії `BDD-ADD-001..004`, повний Impact Analysis (SRS, OpenAPI, код, тести, ризики `RISK-*`), сценарії `POS-ADD-001..003` / `NEG-ADD-001..002`. |
| [`spec/openapi.yaml`](../spec/openapi.yaml) | Оновлено (`1.0.0` → `1.1.0`) | Додано тег `Summary`, параметр `ResourceStatusQueryParam` (`status`: `UP\|DEGRADED\|DOWN`) на `GET /api/v1/resources`, нову операцію `GET /api/v1/summary` (`getHealthSummary`), схему `HealthSummary` (`total`, `up`, `degraded`, `down`, `pending`), приклади `200`/`400` і трасування `x-srs-requirements` (`REQ-ADD-001..004`). |
| [`logs/openapi-validation.log`](openapi-validation.log) | Оновлено | Протокол валідації нативного Linux Redocly CLI (`spec/openapi.yaml: validated in 104ms`, exit code `0`). |
| [`docs/implementation_plan.md`](../docs/implementation_plan.md) | Оновлено | Додано задачі `TASK-031..TASK-035` (без перенумерації `TASK-001..030`), розділ 2.2, milestone `M6b`, оновлено `Blocked By` для `TASK-020` і підсумкові оцінки (`109.5` год). |
| [`spec/traceability_matrix.md`](../spec/traceability_matrix.md) | Оновлено | Додано рядки `REQ-ADD-001..004` із прив'язкою до `TASK-031/033/035`, модулів, OpenAPI-операцій і сценаріїв `POS-ADD-*`/`NEG-ADD-*`/`BDD-ADD-*`; оновлено трасування `REQ-API-005`. |
| [`logs/spec-addendum-gate.md`](spec-addendum-gate.md) | Створено | Протокол контрольної точки із зафіксованим рішенням `GO` та посиланням на Issue `#14`. |

---

## 3. Чеклист критеріїв `SPEC-ADDENDUM-GATE`

| № | Критерій | Доказ | Статус |
|---:|---|---|:---:|
| 1 | Зміна не порушує базові Out-of-Scope обмеження `spec/srs.md` (§2.2, `REQ-NF-001`, `REQ-NF-005`, `RISK-015`) | Суто read-only операції поверх наявного `in-memory` сховища; без БД, без збереження на диск, без UI, без зовнішніх алертів, без ICMP/TCP, без retries, без зовнішніх залежностей (`spec/addendum_001.md` §1.3) | **PASS** |
| 2 | Нові вимоги мають стабільні ID (`REQ-ADD-*`), бінарні критерії (`AC-ADD-*`) та BDD-сценарії (`BDD-ADD-*`) | `REQ-ADD-001..004`, `AC-ADD-001.1..AC-ADD-004.2`, `BDD-ADD-001..004` у `spec/addendum_001.md` (§3–§5) | **PASS** |
| 3 | Повний Impact Analysis (SRS, OpenAPI, компоненти, тести, ризики) | `spec/addendum_001.md` §6 (таблиці впливу на `spec/srs.md`, `spec/openapi.yaml`, пакети `internal/*`, тести, ризики `RISK-003/008/009/011/014/015/017`) | **PASS** |
| 4 | Контракт `spec/openapi.yaml` оновлено з `x-srs-requirements` і провалідовано Redocly CLI | `PATH="/usr/bin:/bin:/usr/local/bin" /usr/bin/npx --yes @redocly/cli lint spec/openapi.yaml` → `validated in 104ms`, `exit 0` (`logs/openapi-validation.log`) | **PASS** |
| 5 | Наявні контрактні Go-тести сумісні з оновленим `spec/openapi.yaml` (без правок Go-коду) | `go test -v -race -count=1 ./tests -run TestOpenAPIContract` → `5/5 PASS` (`ok`, 0 змін у `*.go`) | **PASS** |
| 6 | Оновлено `docs/implementation_plan.md` та `spec/traceability_matrix.md` | Додано `TASK-031..035` (`M6b`) та рядки `REQ-ADD-001..004` із 100% відповідністю `x-srs-requirements` | **PASS** |
| 7 | Go-код і тести не змінювалися; `PLAN.md` відсутній у Git | Перевірено `git status --short` — змінено лише документи специфікації, плану та логів | **PASS** |
| 8 | Тікет `type:addendum` створено на GitHub | Створено Issue [`#14`](https://github.com/Roma363/PIS/issues/14) із міткою `type:addendum` | **PASS** |

---

## 4. Команди відтворюваної верифікації (WSL2 Linux / bash)

```bash
# 1. Валідація OpenAPI через нативний Linux Redocly CLI
PATH="/usr/bin:/bin:/usr/local/bin" /usr/bin/npx --yes @redocly/cli lint spec/openapi.yaml 2>&1 | tee logs/openapi-validation.log

# 2. Перевірка зворотної сумісності наявних контрактних Go-тестів OpenAPI
go test -v -race -count=1 ./tests -run TestOpenAPIContract

# 3. Перевірка чистоти робочого дерева (жодних *.go змін, PLAN.md відсутній)
git status --short
```

---

## 5. Ключові проєктні рішення для підтвердження людиною

1. **Семантика `status` vs `pending` (`REQ-ADD-001`, `REQ-ADD-002`):** `GET /api/v1/resources?status=...` приймає виключно регістрозалежні значення `UP`, `DEGRADED`, `DOWN` (множина `AvailabilityStatus`, `REQ-NF-007`); ресурси без перевірки (`pending`) не включаються у фільтрований список, а `?status=PENDING`, `?status=up`, `?status=` та `?status=UP&status=DOWN` відхиляються з `400 VALIDATION_ERROR`.
2. **Контракт `GET /api/v1/summary` (`REQ-ADD-003`):** повертає рівно 5 цілих невід'ємних полів (`total`, `up`, `degraded`, `down`, `pending`) з атомарним інваріантом `total == up + degraded + down + pending`; будь-які query-параметри відхиляються з `400 VALIDATION_ERROR`; ендпоінт суто read-only (0 HTTP-перевірок, 0 байтів у `stdout`).
3. **Задачі плану (`TASK-031..TASK-035`):** окремі задачі без перенумерації `TASK-001..030`, вбудовані перед фінальним `TASK-020`.

---

## 6. Рішення (`[STOP — HUMAN SPEC-ADDENDUM-GATE]`)

| Поле | Значення |
|---|---|
| Рішення | ☑ **`GO`** ☐ `REVISE` |
| Статус `SPEC-ADDENDUM-GATE` | **ЗАТВЕРДЖЕНО (`GO`)** — дозвіл на перехід до Етапу 5 (RED-фаза тестів адендуму, `TASK-033`, `TASK-034`) |
| GitHub Issue (`type:addendum`) | [`#14`](https://github.com/Roma363/PIS/issues/14) |
| Коментарі / зауваження | Усі 8 критеріїв `PASS`; повна узгодженість `spec/addendum_001.md`, `spec/openapi.yaml` (`v1.1.0`, Redocly `exit 0`), `spec/traceability_matrix.md` і `docs/implementation_plan.md`; `go vet ./...` та `go test -race -count=1 ./...` — 100% `PASS`. |
| Підпис / дата | `Roma363` (`romanbenza36@gmail.com`), 2026-12-17 |
