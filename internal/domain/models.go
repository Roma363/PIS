// Package domain містить незмінні доменні моделі, константи, класифікатор станів
// і sentinel-помилки GoUptime (глосарій spec/srs.md §3, §7.1 та spec/addendum_001.md §2):
// Resource, CheckResult, AvailabilityStatus, HealthSummary, EvaluateStatus та
// ParseAvailabilityStatus.
//
// Пакет не має зовнішніх чи внутрішніх залежностей і не містить мутабельного спільного стану.
package domain

import (
	"errors"
	"time"
)

// AvailabilityStatus — машинно-читаний стан доступності (REQ-NF-007).
type AvailabilityStatus string

// Стабільна множина значень AvailabilityStatus: {"UP", "DEGRADED", "DOWN"} (REQ-NF-007).
// Стан "pending" не входить у цю множину і відображається окремим лічильником у HealthSummary.
const (
	// StatusUp означає успішну відповідь із кодом [200, 400) і latency_ms <= warning_threshold_ms.
	StatusUp AvailabilityStatus = "UP"
	// StatusDegraded означає відповідь із кодом [200, 400) і warning_threshold_ms < latency_ms <= timeout_ms.
	StatusDegraded AvailabilityStatus = "DEGRADED"
	// StatusDown означає код >= 400, latency_ms > timeout_ms, тайм-аут, мережеву або редирект-помилку.
	StatusDown AvailabilityStatus = "DOWN"
)

// ParseAvailabilityStatus виконує регістрозалежний парсинг рядка raw у значення
// AvailabilityStatus зі стабільної множини {"UP", "DEGRADED", "DOWN"}
// (REQ-ADD-001, REQ-ADD-002, REQ-NF-007). Повертає ("", false) для будь-якого
// іншого значення (включно з нижнім регістром або "PENDING").
func ParseAvailabilityStatus(raw string) (AvailabilityStatus, bool) {
	switch st := AvailabilityStatus(raw); st {
	case StatusUp, StatusDegraded, StatusDown:
		return st, true
	}
	return "", false
}

// HealthSummary — агрегований in-memory зріз станів доступності активних ресурсів
// (REQ-ADD-003, REQ-ADD-004). Обов'язковий інваріант: Total == Up + Degraded + Down + Pending.
type HealthSummary struct {
	Total    int `json:"total"`
	Up       int `json:"up"`
	Degraded int `json:"degraded"`
	Down     int `json:"down"`
	Pending  int `json:"pending"`
}

// Дефолтні числові параметри ресурсів і ліміт редиректів зі spec/srs.md (REQ-F-005, REQ-F-008).
const (
	// DefaultIntervalSeconds — інтервал між періодичними перевірками за замовчуванням (сек).
	DefaultIntervalSeconds = 10
	// DefaultTimeoutMs — максимальний час очікування перевірки за замовчуванням (мс).
	DefaultTimeoutMs = 2000
	// DefaultWarningThresholdMs — поріг переходу UP → DEGRADED за замовчуванням (мс).
	DefaultWarningThresholdMs = 800
	// MaxRedirects — максимальна кількість автоматичних 3xx-переходів за одну перевірку.
	MaxRedirects = 3
)

// Resource — HTTP/HTTPS endpoint, що перевіряється сервісом (REQ-F-002..006).
type Resource struct {
	ID                 string `json:"id"`
	URL                string `json:"url"`
	IntervalSeconds    int    `json:"interval_seconds"`
	TimeoutMs          int    `json:"timeout_ms"`
	WarningThresholdMs int    `json:"warning_threshold_ms"`
}

// CheckResult — результат однієї завершеної перевірки для JSONL-виводу
// (рівно 7 полів, REQ-F-013, REQ-F-014).
type CheckResult struct {
	Timestamp time.Time          `json:"timestamp"`
	ID        string             `json:"id"`
	URL       string             `json:"url"`
	Status    AvailabilityStatus `json:"status"`
	HTTPCode  int                `json:"http_code"`
	LatencyMs int64              `json:"latency_ms"`
	Error     string             `json:"error"`
}

// Типізовані sentinel-помилки домену для перевірки через errors.Is
// (spec/srs.md §3, §7.2; spec/openapi.yaml).
var (
	// ErrConfig — категорія ConfigError: помилка читання, синтаксису або валідації конфігурації.
	ErrConfig = errors.New("config error")
	// ErrDuplicateID — дубльований ідентифікатор ресурсу (REQ-F-003, HTTP 409).
	ErrDuplicateID = errors.New("duplicate resource id")
	// ErrNotFound — ресурс або результат перевірки не знайдено в пам'яті (HTTP 404).
	ErrNotFound = errors.New("resource not found")
)
