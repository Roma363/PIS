// Package logger — централізований структурований JSON-логер системних подій
// (log/slog). Пише виключно в stderr та/або лог-файл і ніколи — у stdout,
// який зарезервовано для JSONL CheckResult (REQ-F-013, REQ-NF-003, TASK-022/023).
package logger

import (
	"io"
	"log/slog"
)

// Назви компонентів (ключ "component").
const (
	ComponentConfig    = "config"
	ComponentProbe     = "probe"
	ComponentReporter  = "reporter"
	ComponentScheduler = "scheduler"
	ComponentLifecycle = "lifecycle"
)

// Назви подій (ключ "event"), PLAN.md §3.3.
const (
	EventConfigLoadStart         = "config.load.start"
	EventConfigLoadSuccess       = "config.load.success"
	EventConfigLoadFailed        = "config.load.failed"
	EventProbeStart              = "probe.start"
	EventProbeRedirect           = "probe.redirect"
	EventProbeCompleted          = "probe.completed"
	EventSchedulerWorkerStarted  = "scheduler.worker.started"
	EventSchedulerWorkerStopped  = "scheduler.worker.stopped"
	EventSchedulerShutdownDone   = "scheduler.shutdown.complete"
	EventLifecycleStartup        = "lifecycle.startup"
	EventLifecycleSignalReceived = "lifecycle.signal.received"
	EventLifecycleShutdownDone   = "lifecycle.shutdown.complete"
)

// Config — налаштування системного логера.
//
// Stderr — потік для логів (у production — os.Stderr; у тестах — буфер);
// FilePath — опційний шлях до лог-файлу (--log-file);
// Level — мінімальний рівень логування.
type Config struct {
	Stderr   io.Writer
	FilePath string
	Level    slog.Level
}

// New створює JSON-логер, що пише в cfg.Stderr та (опційно) у cfg.FilePath.
// Кожен запис містить щонайменше: time (RFC3339, UTC), level, msg, component, event.
// Повертає функцію закриття лог-файлу.
//
// TDD RED stub: реалізація після HUMAN TEST-GATE (TASK-023).
func New(cfg Config) (*slog.Logger, func() error, error) {
	_ = cfg
	return Nop(), func() error { return nil }, nil
}

// Event записує структуровану подію з обов'язковими ключами component та event.
//
// TDD RED stub: реалізація після HUMAN TEST-GATE (TASK-023).
func Event(l *slog.Logger, level slog.Level, component, event string, args ...any) {
	_, _, _, _, _ = l, level, component, event, args
}

// Nop повертає логер, що відкидає всі записи (для тестів і дефолтів).
func Nop() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}
