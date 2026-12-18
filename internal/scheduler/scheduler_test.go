package scheduler_test

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/scheduler"
)

// unit — тестова одиниця interval_seconds (production: time.Second).
const unit = 20 * time.Millisecond

// ---------- test doubles ----------

// fakeProber — керований Prober: рахує виклики, вимірює паралельність,
// блокується для «повільних» ресурсів до скасування ctx.
type fakeProber struct {
	mu        sync.Mutex
	calls     map[string]int
	starts    map[string][]time.Time
	slow      map[string]time.Duration // затримка перевірки ресурсу
	statusSeq map[string][]domain.AvailabilityStatus
	inFlight  atomic.Int64
	maxFlight atomic.Int64
	cancelled atomic.Int64 // кількість перевірок, що спостерегли ctx.Done()
	total     atomic.Int64
}

func newFakeProber() *fakeProber {
	return &fakeProber{
		calls:     map[string]int{},
		starts:    map[string][]time.Time{},
		slow:      map[string]time.Duration{},
		statusSeq: map[string][]domain.AvailabilityStatus{},
	}
}

func (f *fakeProber) Check(ctx context.Context, r domain.Resource) domain.CheckResult {
	f.total.Add(1)
	cur := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxFlight.Load()
		if cur <= m || f.maxFlight.CompareAndSwap(m, cur) {
			break
		}
	}

	f.mu.Lock()
	n := f.calls[r.ID]
	f.calls[r.ID] = n + 1
	f.starts[r.ID] = append(f.starts[r.ID], time.Now())
	delay := f.slow[r.ID]
	seq := f.statusSeq[r.ID]
	f.mu.Unlock()

	status := domain.StatusUp
	if len(seq) > 0 {
		status = seq[n%len(seq)]
	}
	res := domain.CheckResult{Timestamp: time.Now().UTC(), ID: r.ID, URL: r.URL, Status: status, HTTPCode: 200}

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			f.cancelled.Add(1)
			return domain.CheckResult{Timestamp: time.Now().UTC(), ID: r.ID, URL: r.URL, Status: domain.StatusDown, Error: ctx.Err().Error()}
		}
	}
	return res
}

func (f *fakeProber) count(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[id]
}

// fakeReporter фіксує всі результати.
type fakeReporter struct {
	mu      sync.Mutex
	results []domain.CheckResult
}

func (f *fakeReporter) Report(res domain.CheckResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results = append(f.results, res)
	return nil
}

func (f *fakeReporter) byID(id string) []domain.CheckResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.CheckResult
	for _, r := range f.results {
		if r.ID == id {
			out = append(out, r)
		}
	}
	return out
}

func res(id string, intervalUnits int) domain.Resource {
	return domain.Resource{ID: id, URL: "http://example.invalid/" + id, IntervalSeconds: intervalUnits, TimeoutMs: 2000, WarningThresholdMs: 800}
}

// waitWithTimeout викликає s.Wait() і повертає false, якщо він не завершився вчасно.
func waitWithTimeout(s *scheduler.Scheduler, d time.Duration) (time.Duration, bool) {
	start := time.Now()
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
		return time.Since(start), true
	case <-time.After(d):
		return d, false
	}
}

// ---------- REQ-NF-002: горутина на ресурс, повільний не блокує швидкий ----------

// TC-SCH-001
func TestScheduler_SlowResourceDoesNotBlockFast(t *testing.T) {
	fp := newFakeProber()
	fp.slow["slow"] = 2 * time.Second
	rep := &fakeReporter{}
	s := scheduler.New(fp, rep, scheduler.WithIntervalUnit(unit))

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, []domain.Resource{res("slow", 1), res("fast", 1)})
	time.Sleep(400 * time.Millisecond)

	fast, slow := fp.count("fast"), fp.count("slow")
	maxFlight := fp.maxFlight.Load()
	cancel()
	waitWithTimeout(s, 2*time.Second)

	if fast < 5 {
		t.Errorf("[REQ-NF-002] fast resource checked %d times in 400ms (interval 20ms) while slow is in flight, want >= 5", fast)
	}
	if slow < 1 {
		t.Errorf("[REQ-NF-002] slow resource checked %d times, want >= 1", slow)
	}
	if maxFlight < 2 {
		t.Errorf("[REQ-NF-002] max concurrent checks = %d, want >= 2 (goroutine per resource)", maxFlight)
	}
}

// ---------- REQ-F-009: індивідуальні інтервали, незалежність ----------

// TC-SCH-002: ресурс з інтервалом 1 перевіряється частіше, ніж з інтервалом 5.
func TestScheduler_IndividualIntervals(t *testing.T) {
	fp := newFakeProber()
	rep := &fakeReporter{}
	s := scheduler.New(fp, rep, scheduler.WithIntervalUnit(unit))

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, []domain.Resource{res("every-1", 1), res("every-5", 5)})
	time.Sleep(600 * time.Millisecond)
	cancel()
	waitWithTimeout(s, 2*time.Second)

	a, b := fp.count("every-1"), fp.count("every-5")
	// Очікування: ~30 vs ~6. Допуск на джитер планувальника ОС.
	if a < 15 {
		t.Errorf("[REQ-F-009] interval=1 (20ms) resource checked %d times in 600ms, want >= 15", a)
	}
	if b < 2 || b > 10 {
		t.Errorf("[REQ-F-009] interval=5 (100ms) resource checked %d times in 600ms, want in [2, 10]", b)
	}
	if a < 2*b {
		t.Errorf("[REQ-F-009] interval=1 count (%d) must be well above interval=5 count (%d)", a, b)
	}
}

// TC-SCH-003: кожна перевірка репортиться рівно один раз і без зміни статусу;
// попередній результат не впливає на наступний (REQ-F-009, REQ-F-013).
func TestScheduler_EachCheckReportedOnceUnchanged(t *testing.T) {
	fp := newFakeProber()
	fp.statusSeq["flappy"] = []domain.AvailabilityStatus{domain.StatusDown, domain.StatusUp, domain.StatusDegraded}
	rep := &fakeReporter{}
	s := scheduler.New(fp, rep, scheduler.WithIntervalUnit(unit))

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, []domain.Resource{res("flappy", 1)})
	time.Sleep(300 * time.Millisecond)
	cancel()
	if _, ok := waitWithTimeout(s, 2*time.Second); !ok {
		t.Fatalf("[REQ-F-015] Wait did not return")
	}

	got := rep.byID("flappy")
	calls := fp.count("flappy")
	if calls < 3 {
		t.Fatalf("[REQ-F-009] expected >= 3 checks in 300ms, got %d", calls)
	}
	if len(got) != calls {
		t.Fatalf("[REQ-F-013] reported %d results for %d checks, want exactly one per check", len(got), calls)
	}
	want := fp.statusSeq["flappy"]
	for i, r := range got {
		if r.Status != want[i%len(want)] {
			t.Fatalf("[REQ-F-009] result #%d status = %q, want %q (scheduler must not alter classification)", i, r.Status, want[i%len(want)])
		}
	}
}

// ---------- REQ-F-015 / REQ-NF-005 / RISK-006: негайний graceful shutdown ----------

// TC-SCH-004: скасування ctx скасовує активну перевірку, Wait повертається негайно,
// нові перевірки не плануються.
func TestScheduler_ShutdownCancelsActiveChecksImmediately(t *testing.T) {
	fp := newFakeProber()
	fp.slow["hanging"] = 10 * time.Second
	rep := &fakeReporter{}
	s := scheduler.New(fp, rep, scheduler.WithIntervalUnit(unit))

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, []domain.Resource{res("hanging", 1), res("ticker", 1)})

	deadline := time.Now().Add(time.Second)
	for fp.inFlight.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if fp.count("hanging") == 0 {
		t.Fatalf("[REQ-NF-002] precondition: hanging check never started")
	}

	cancel()
	elapsed, ok := waitWithTimeout(s, 2*time.Second)
	if !ok {
		t.Fatalf("[REQ-F-015] Wait did not return within 2s after cancel")
	}
	if elapsed > 300*time.Millisecond {
		t.Errorf("[REQ-F-015] shutdown took %v, want immediate (< 300ms)", elapsed)
	}
	if fp.cancelled.Load() == 0 {
		t.Errorf("[REQ-F-015/RISK-006] active check did not observe ctx cancellation")
	}
	if fp.inFlight.Load() != 0 {
		t.Errorf("[REQ-F-015] %d checks still in flight after Wait()", fp.inFlight.Load())
	}

	after := fp.total.Load()
	time.Sleep(150 * time.Millisecond)
	if n := fp.total.Load(); n != after {
		t.Errorf("[REQ-F-015] %d new checks scheduled after shutdown", n-after)
	}
}

// TC-SCH-005: після Wait() горутини воркерів не витікають.
func TestScheduler_NoGoroutineLeak(t *testing.T) {
	baseline := runtime.NumGoroutine()
	fp := newFakeProber()
	rep := &fakeReporter{}
	s := scheduler.New(fp, rep, scheduler.WithIntervalUnit(unit))

	ctx, cancel := context.WithCancel(context.Background())
	var rs []domain.Resource
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		rs = append(rs, res(id, 1))
	}
	s.Start(ctx, rs)
	time.Sleep(100 * time.Millisecond)
	during := runtime.NumGoroutine()
	cancel()
	if _, ok := waitWithTimeout(s, 2*time.Second); !ok {
		t.Fatalf("[REQ-F-015] Wait did not return")
	}

	if during < baseline+len(rs) {
		t.Errorf("[REQ-NF-002] expected >= %d goroutines while running (one per resource), got %d", baseline+len(rs), during)
	}
	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > baseline+1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > baseline+1 {
		t.Errorf("[RISK-006] goroutine leak: baseline %d, after Wait %d", baseline, n)
	}
}

// TC-SCH-006: порожній список ресурсів — Start/Wait коректно завершуються.
func TestScheduler_EmptyResources_ShutdownOK(t *testing.T) {
	s := scheduler.New(newFakeProber(), &fakeReporter{}, scheduler.WithIntervalUnit(unit))
	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, nil)
	cancel()
	if _, ok := waitWithTimeout(s, time.Second); !ok {
		t.Fatalf("[REQ-F-015] Wait did not return for empty scheduler")
	}
}

// ---------- динамічні Add/Remove ----------

// TC-SCH-007: AddResource після Start запускає перевірки нового ресурсу.
func TestScheduler_AddResourceAfterStart(t *testing.T) {
	fp := newFakeProber()
	rep := &fakeReporter{}
	s := scheduler.New(fp, rep, scheduler.WithIntervalUnit(unit))
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); waitWithTimeout(s, 2*time.Second) }()

	s.Start(ctx, nil)
	s.AddResource(res("late", 1))
	time.Sleep(200 * time.Millisecond)

	if n := fp.count("late"); n < 3 {
		t.Fatalf("[REQ-NF-002] dynamically added resource checked %d times in 200ms, want >= 3", n)
	}
}

// TC-SCH-008: RemoveResource зупиняє лише вказаний воркер.
func TestScheduler_RemoveResourceStopsOnlyThatWorker(t *testing.T) {
	fp := newFakeProber()
	rep := &fakeReporter{}
	s := scheduler.New(fp, rep, scheduler.WithIntervalUnit(unit))
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); waitWithTimeout(s, 2*time.Second) }()

	s.Start(ctx, []domain.Resource{res("keep", 1), res("drop", 1)})
	time.Sleep(150 * time.Millisecond)
	s.RemoveResource("drop")
	time.Sleep(50 * time.Millisecond) // дати воркеру завершитися

	dropBefore, keepBefore := fp.count("drop"), fp.count("keep")
	time.Sleep(200 * time.Millisecond)
	dropAfter, keepAfter := fp.count("drop"), fp.count("keep")

	if dropBefore == 0 {
		t.Fatalf("precondition: 'drop' was never checked")
	}
	if dropAfter != dropBefore {
		t.Errorf("removed resource still checked: %d -> %d", dropBefore, dropAfter)
	}
	if keepAfter-keepBefore < 3 {
		t.Errorf("remaining resource checks stalled after removing another: %d -> %d", keepBefore, keepAfter)
	}
}

// ---------- логування scheduler (stderr/файл) ----------

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TC-SCH-009: scheduler.worker.started / stopped (на кожен ресурс) і scheduler.shutdown.complete.
func TestScheduler_LogsLifecycleEvents(t *testing.T) {
	buf := &syncBuffer{}
	log, closeFn, err := logger.New(logger.Config{Stderr: buf})
	if err != nil {
		t.Fatalf("setup logger: %v", err)
	}
	defer func() { _ = closeFn() }()

	s := scheduler.New(newFakeProber(), &fakeReporter{}, scheduler.WithIntervalUnit(unit), scheduler.WithLogger(log))
	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, []domain.Resource{res("a", 1), res("b", 1)})
	time.Sleep(60 * time.Millisecond)
	cancel()
	waitWithTimeout(s, 2*time.Second)

	counts := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		if line == "" || json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		if m["component"] == logger.ComponentScheduler {
			counts[m["event"].(string)]++
		}
	}
	if counts[logger.EventSchedulerWorkerStarted] != 2 {
		t.Errorf("[PLAN §3.3] worker.started events = %d, want 2", counts[logger.EventSchedulerWorkerStarted])
	}
	if counts[logger.EventSchedulerWorkerStopped] != 2 {
		t.Errorf("[PLAN §3.3] worker.stopped events = %d, want 2", counts[logger.EventSchedulerWorkerStopped])
	}
	if counts[logger.EventSchedulerShutdownDone] != 1 {
		t.Errorf("[PLAN §3.3] shutdown.complete events = %d, want 1", counts[logger.EventSchedulerShutdownDone])
	}
}
