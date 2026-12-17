// Package scheduler запускає окрему горутину на кожен ресурс з індивідуальним
// інтервалом і скасовує всі активні перевірки через context.Context
// (REQ-F-009, REQ-F-015, REQ-NF-002, REQ-NF-005; RISK-003, RISK-006, RISK-016).
package scheduler

import (
	"context"
	"log/slog"
	"sync"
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
	return func(s *Scheduler) {
		if l != nil {
			s.log = l
		}
	}
}

// WithIntervalUnit задає одиницю виміру interval_seconds (production: time.Second).
// Тестовий шов для прискорення тестів без зміни доменної моделі.
func WithIntervalUnit(d time.Duration) Option {
	return func(s *Scheduler) {
		if d > 0 {
			s.unit = d
		}
	}
}

type workerHandle struct {
	seq    uint64
	cancel context.CancelFunc
}

// Scheduler — планувальник незалежних періодичних перевірок.
type Scheduler struct {
	prober   probe.Prober
	reporter reporter.Reporter
	log      *slog.Logger
	unit     time.Duration

	mu           sync.Mutex
	baseCtx      context.Context
	nextSeq      uint64
	workers      map[string]workerHandle
	wg           sync.WaitGroup
	shutdownOnce sync.Once
}

// New створює Scheduler.
func New(p probe.Prober, r reporter.Reporter, opts ...Option) *Scheduler {
	s := &Scheduler{
		prober:   p,
		reporter: r,
		log:      logger.Nop(),
		unit:     time.Second,
		workers:  make(map[string]workerHandle),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Start запускає по одній горутині на кожен ресурс. Скасування ctx негайно
// скасовує активні перевірки й припиняє планування нових.
func (s *Scheduler) Start(ctx context.Context, initial []domain.Resource) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.baseCtx = ctx
	for _, r := range initial {
		s.startWorkerLocked(r)
	}
}

// AddResource динамічно запускає воркер для нового ресурсу.
func (s *Scheduler) AddResource(r domain.Resource) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.baseCtx == nil || s.baseCtx.Err() != nil {
		return
	}
	s.startWorkerLocked(r)
}

// RemoveResource зупиняє воркер лише вказаного ресурсу.
func (s *Scheduler) RemoveResource(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if h, exists := s.workers[id]; exists {
		h.cancel()
		delete(s.workers, id)
	}
}

// Wait блокується до завершення всіх воркерів після скасування контексту.
func (s *Scheduler) Wait() {
	s.wg.Wait()
	s.shutdownOnce.Do(func() {
		logger.Event(s.log, slog.LevelInfo, logger.ComponentScheduler, logger.EventSchedulerShutdownDone)
	})
}

func (s *Scheduler) startWorkerLocked(r domain.Resource) {
	if prev, exists := s.workers[r.ID]; exists {
		prev.cancel()
		delete(s.workers, r.ID)
	}
	s.nextSeq++
	seq := s.nextSeq

	wCtx, wCancel := context.WithCancel(s.baseCtx)
	s.workers[r.ID] = workerHandle{seq: seq, cancel: wCancel}
	s.wg.Add(1)
	go s.runWorker(wCtx, r, seq, wCancel)
}

func (s *Scheduler) cleanupWorker(id string, seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if cur, exists := s.workers[id]; exists && cur.seq == seq {
		delete(s.workers, id)
	}
}

func (s *Scheduler) runWorker(ctx context.Context, r domain.Resource, seq uint64, cancel context.CancelFunc) {
	defer s.wg.Done()
	defer s.cleanupWorker(r.ID, seq)
	defer cancel()

	logger.Event(s.log, slog.LevelInfo, logger.ComponentScheduler, logger.EventSchedulerWorkerStarted,
		"id", r.ID, "url", r.URL, "interval_seconds", r.IntervalSeconds)
	defer logger.Event(s.log, slog.LevelInfo, logger.ComponentScheduler, logger.EventSchedulerWorkerStopped,
		"id", r.ID)

	interval := time.Duration(r.IntervalSeconds) * s.unit
	if interval <= 0 {
		interval = s.unit
	}

	runCheck := func() bool {
		if ctx.Err() != nil {
			return false
		}
		res := s.prober.Check(ctx, r)
		// Якщо контекст скасовано під час активної перевірки і перевірка
		// завершилася скасуванням без HTTP-відповіді — не емітимо фіктивний DOWN.
		if ctx.Err() != nil && res.HTTPCode == 0 && res.Error != "" {
			return false
		}
		if err := s.reporter.Report(res); err != nil {
			logger.Event(s.log, slog.LevelError, logger.ComponentReporter, logger.EventReporterWriteFailed,
				"id", r.ID, "error", err.Error())
		}
		return true
	}

	// Початкова перевірка одразу при старті воркера.
	if !runCheck() {
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !runCheck() {
				return
			}
		}
	}
}
