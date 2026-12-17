// Package logger — централізований структурований JSON-логер системних подій
// (log/slog). Пише виключно в stderr та/або лог-файл і ніколи — у stdout,
// який зарезервовано для JSONL CheckResult (REQ-F-013, REQ-NF-003, TASK-022/023).
package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"
)

// Назви компонентів (ключ "component").
const (
	ComponentConfig    = "config"
	ComponentProbe     = "probe"
	ComponentReporter  = "reporter"
	ComponentScheduler = "scheduler"
	ComponentStore     = "store"
	ComponentAPI       = "api"
	ComponentLifecycle = "lifecycle"
)

// Назви подій (ключ "event"), PLAN.md §3.3.
const (
	EventConfigLoadStart             = "config.load.start"
	EventConfigLoadSuccess           = "config.load.success"
	EventConfigLoadFailed            = "config.load.failed"
	EventProbeStart                  = "probe.start"
	EventProbeRedirect               = "probe.redirect"
	EventProbeCompleted              = "probe.completed"
	EventSchedulerWorkerStarted      = "scheduler.worker.started"
	EventSchedulerWorkerStopped      = "scheduler.worker.stopped"
	EventSchedulerShutdownDone       = "scheduler.shutdown.complete"
	EventStoreResourceCreated        = "store.resource.created"
	EventStoreResourceDeleted        = "store.resource.deleted"
	EventStoreResultUpdated          = "store.result.updated"
	EventAPIRequest                  = "api.request"
	EventAPIResponse                 = "api.response"
	EventAPIValidationFailed         = "api.validation.failed"
	EventAPIPanicRecovered           = "api.panic.recovered"
	EventLifecycleStartup            = "lifecycle.startup"
	EventLifecycleSignalReceived     = "lifecycle.signal.received"
	EventLifecycleShutdownDone       = "lifecycle.shutdown.complete"
	EventLifecycleListenFailed       = "lifecycle.listen.failed"
	EventLifecycleServerFailed       = "lifecycle.server.failed"
	EventLifecycleHTTPShutdownFailed = "lifecycle.http_shutdown.failed"
	EventReporterWriteFailed         = "reporter.write.failed"
)

var nopLogger = slog.New(slog.NewJSONHandler(io.Discard, nil))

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

// syncWriter серіалізує конкурентні записи в базовий io.Writer (stderr/файл).
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// New створює JSON-логер, що пише в cfg.Stderr та (опційно) у cfg.FilePath.
// Кожен запис містить щонайменше: time (RFC3339, UTC), level, msg, component, event.
// Повертає функцію закриття лог-файлу.
func New(cfg Config) (*slog.Logger, func() error, error) {
	stderr := cfg.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	var (
		file   *os.File
		writer io.Writer = stderr
	)

	if cfg.FilePath != "" {
		f, err := os.OpenFile(cfg.FilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, nil, err
		}
		file = f
		writer = io.MultiWriter(stderr, file)
	}

	sw := &syncWriter{w: writer}
	handler := slog.NewJSONHandler(sw, &slog.HandlerOptions{
		Level: cfg.Level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.TimeKey {
				if t, ok := a.Value.Any().(time.Time); ok {
					return slog.Time(slog.TimeKey, t.UTC())
				}
			}
			return a
		},
	})

	var closeOnce sync.Once
	var closeErr error
	closeFn := func() error {
		closeOnce.Do(func() {
			if file != nil {
				closeErr = file.Close()
			}
		})
		return closeErr
	}

	return slog.New(handler), closeFn, nil
}

// Event записує структуровану подію з обов'язковими ключами component та event.
func Event(l *slog.Logger, level slog.Level, component, event string, args ...any) {
	if l == nil {
		return
	}
	attrs := make([]any, 0, len(args)+4)
	attrs = append(attrs, "component", component, "event", event)
	attrs = append(attrs, args...)
	l.Log(context.Background(), level, event, attrs...)
}

// Nop повертає логер, що відкидає всі записи (для тестів і дефолтів).
func Nop() *slog.Logger {
	return nopLogger
}
