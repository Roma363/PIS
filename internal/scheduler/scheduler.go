// Package scheduler запускає окрему горутину на кожен ресурс з індивідуальним
// інтервалом і скасовує всі активні перевірки через context.Context
// (REQ-F-009, REQ-F-015, REQ-NF-002, REQ-NF-005; RISK-003, RISK-006, RISK-016).
package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/probe"
	"github.com/Roma363/gouptime-pis/internal/reporter"
)

// Option налаштовує Scheduler.
type Option func(*Scheduler)

// WithLogger задає системний логер (scheduler.worker.started / stopped / shutdown.complete).
func WithLogger(l *slog.Logger) Option {
	return func(s *Scheduler) { s.log = l }
}

// WithIntervalUnit задає одиницю виміру interval_seconds (production: time.Second).
// Тестовий шов для прискорення тестів без зміни доменної моделі.
func WithIntervalUnit(d time.Duration) Option {
	return func(s *Scheduler) { s.unit = d }
}

// Scheduler — планувальник незалежних періодичних перевірок.
type Scheduler struct {
	prober   probe.Prober
	reporter reporter.Reporter
	log      *slog.Logger
	unit     time.Duration
}

// New створює Scheduler.
func New(p probe.Prober, r reporter.Reporter, opts ...Option) *Scheduler {
	s := &Scheduler{prober: p, reporter: r, log: logger.Nop(), unit: time.Second}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Start запускає по одній горутині на кожен ресурс. Скасування ctx негайно
// скасовує активні перевірки й припиняє планування нових.
//
// TDD RED stub: реалізація після HUMAN TEST-GATE (TASK-017/TASK-019).
func (s *Scheduler) Start(ctx context.Context, initial []domain.Resource) {
	_, _ = ctx, initial
}

// AddResource динамічно запускає воркер для нового ресурсу.
//
// TDD RED stub.
func (s *Scheduler) AddResource(r domain.Resource) {
	_ = r
}

// RemoveResource зупиняє воркер лише вказаного ресурсу.
//
// TDD RED stub.
func (s *Scheduler) RemoveResource(id string) {
	_ = id
}

// Wait блокується до завершення всіх воркерів після скасування контексту.
//
// TDD RED stub.
func (s *Scheduler) Wait() {}
