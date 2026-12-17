// Package domain містить доменні моделі GoUptime (глосарій spec/srs.md, розділ 3):
// Resource, CheckResult, AvailabilityStatus та типізовані доменні помилки.
//
// Пакет не має зовнішніх залежностей і не містить мутабельного спільного стану.
package domain

import (
	"errors"
	"time"
)

// AvailabilityStatus — машинно-читаний стан доступності (REQ-NF-007).
type AvailabilityStatus string

// Стабільна множина значень статусу { "UP", "DEGRADED", "DOWN" } (REQ-NF-007).
const (
	StatusUp       AvailabilityStatus = "UP"
	StatusDegraded AvailabilityStatus = "DEGRADED"
	StatusDown     AvailabilityStatus = "DOWN"
)

// Дефолти та константи зі spec/srs.md (REQ-F-005, REQ-F-008).
const (
	DefaultIntervalSeconds    = 10
	DefaultTimeoutMs          = 2000
	DefaultWarningThresholdMs = 800
	MaxRedirects              = 3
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

// Типізовані доменні помилки (PLAN.md §3.2).
var (
	// ErrConfig — категорія ConfigError: помилка читання, синтаксису або валідації конфігурації.
	ErrConfig = errors.New("config error")
	// ErrDuplicateID — дубльований ідентифікатор ресурсу (REQ-F-003).
	ErrDuplicateID = errors.New("duplicate resource id")
	// ErrNotFound — ресурс не знайдено.
	ErrNotFound = errors.New("resource not found")
	// ErrNotImplemented — маркер заглушки RED-фази TDD. Має зникнути після Green.
	ErrNotImplemented = errors.New("not implemented (TDD RED stub)")
)
