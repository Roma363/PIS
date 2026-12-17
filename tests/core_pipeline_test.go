package tests

// Black-box інтеграційні тести ядра GoUptime (Етап 2A, без REST API):
// config -> scheduler -> probe -> reporter (stdout JSONL) + logger (stderr/файл).
// Тести використовують лише публічні API пакетів internal/* і локальні httptest-сервери.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/config"
	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/probe"
	"github.com/Roma363/gouptime-pis/internal/reporter"
	"github.com/Roma363/gouptime-pis/internal/scheduler"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func writeCoreConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("setup: %v", err)
	}
	return p
}

// TC-INT-001 (BDD-001..003, REQ-F-013, REQ-NF-002, REQ-NF-003):
// повний конвеєр ядра; stdout містить лише 7-польові CheckResult, системні логи — окремо.
func TestCorePipeline_StdoutJSONLIsolatedFromSystemLogs(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer down.Close()
	degraded := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(150 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer degraded.Close()

	cfgPath := writeCoreConfig(t, `{"resources":[
		{"id":"svc-up","url":"`+up.URL+`","interval_seconds":1},
		{"id":"svc-down","url":"`+down.URL+`","interval_seconds":1},
		{"id":"svc-degraded","url":"`+degraded.URL+`","interval_seconds":1,"timeout_ms":1000,"warning_threshold_ms":50}
	]}`)

	resources, err := config.LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("[REQ-F-001] LoadFile valid config: %v", err)
	}

	stdout := &lockedBuffer{}
	stderr := &lockedBuffer{}
	log, closeLog, err := logger.New(logger.Config{Stderr: stderr})
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}
	defer func() { _ = closeLog() }()

	s := scheduler.New(
		probe.New(probe.WithLogger(log)),
		reporter.NewJSONL(stdout),
		scheduler.WithLogger(log),
		scheduler.WithIntervalUnit(100*time.Millisecond),
	)
	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, resources)
	time.Sleep(700 * time.Millisecond)
	cancel()
	s.Wait()

	// stdout: кожен рядок — валідний CheckResult рівно з 7 полями, без полів системного логера.
	statuses := map[string]map[string]bool{}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}
	for i, line := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("[REQ-NF-003] stdout line %d is not valid JSON: %q", i+1, line)
		}
		if len(m) != 7 {
			t.Errorf("[REQ-F-013] stdout line %d has %d keys, want 7: %q", i+1, len(m), line)
		}
		if _, bad := m["component"]; bad {
			t.Errorf("[REQ-F-013] system log record leaked into stdout: %q", line)
		}
		if _, bad := m["level"]; bad {
			t.Errorf("[REQ-F-013] system log record leaked into stdout: %q", line)
		}
		id, _ := m["id"].(string)
		st, _ := m["status"].(string)
		if statuses[id] == nil {
			statuses[id] = map[string]bool{}
		}
		statuses[id][st] = true
	}
	expect := map[string]string{"svc-up": "UP", "svc-down": "DOWN", "svc-degraded": "DEGRADED"}
	for id, want := range expect {
		if !statuses[id][want] {
			t.Errorf("[BDD/REQ-F-010..012] resource %q: expected at least one %s result in stdout, got %v", id, want, statuses[id])
		}
		if len(statuses[id]) > 1 {
			t.Errorf("[REQ-F-009] resource %q has unstable statuses %v for a deterministic server", id, statuses[id])
		}
	}

	// stderr: системні JSON-логи з component/event; жодного CheckResult-рядка.
	logLines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	if len(logLines) == 0 || logLines[0] == "" {
		t.Fatalf("[PLAN §3.3] system logger produced no records")
	}
	for i, line := range logLines {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("[PLAN §3.3] stderr line %d is not JSON: %q", i+1, line)
		}
		if _, ok := m["component"]; !ok {
			t.Errorf("[PLAN §3.3] stderr line %d missing component: %q", i+1, line)
		}
		if _, ok := m["event"]; !ok {
			t.Errorf("[PLAN §3.3] stderr line %d missing event: %q", i+1, line)
		}
	}
}

// TC-INT-002 (REQ-NF-006, RISK-004): невалідна конфігурація -> ConfigError,
// scheduler не створюється, локальний HTTP-лічильник отримує 0 запитів.
func TestCorePipeline_FailFast_InvalidConfig_NoHTTPRequests(t *testing.T) {
	var hits atomic.Int64
	counter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer counter.Close()

	cfgPath := writeCoreConfig(t, `{"resources":[
		{"id":"counter","url":"`+counter.URL+`","interval_seconds":1},
		{"id":"counter","url":"`+counter.URL+`/dup"}
	]}`)

	resources, err := config.LoadFile(cfgPath)
	if err == nil || !errors.Is(err, domain.ErrConfig) {
		// Порушення Fail-Fast: продемонструвати наслідок — запуск перевірок.
		s := scheduler.New(probe.New(), reporter.NewJSONL(&lockedBuffer{}), scheduler.WithIntervalUnit(50*time.Millisecond))
		ctx, cancel := context.WithCancel(context.Background())
		s.Start(ctx, resources)
		time.Sleep(100 * time.Millisecond)
		cancel()
		s.Wait()
		t.Fatalf("[REQ-F-003/REQ-NF-006] expected ConfigError for duplicate id, got err=%v resources=%d", err, len(resources))
	}
	time.Sleep(100 * time.Millisecond)
	if n := hits.Load(); n != 0 {
		t.Fatalf("[REQ-NF-006/RISK-004] %d HTTP requests sent despite invalid config", n)
	}
}

// TC-INT-003 (REQ-F-015, REQ-NF-004, RISK-006): shutdown під час активної реальної HTTP-перевірки
// повертається негайно, а повільний сервер бачить скасування запиту.
func TestCorePipeline_GracefulShutdownCancelsInFlightHTTP(t *testing.T) {
	started := make(chan struct{}, 16)
	var cancelledOnServer atomic.Int64
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-time.After(5 * time.Second):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
			cancelledOnServer.Add(1)
		}
	}))
	defer slow.Close()

	stdout := &lockedBuffer{}
	s := scheduler.New(probe.New(), reporter.NewJSONL(stdout), scheduler.WithIntervalUnit(100*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx, []domain.Resource{{ID: "slow", URL: slow.URL, IntervalSeconds: 1, TimeoutMs: 10000, WarningThresholdMs: 800}})

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		cancel()
		s.Wait()
		t.Fatalf("[REQ-NF-002] precondition: no HTTP check reached the server within 2s")
	}

	cancel()
	done := make(chan struct{})
	start := time.Now()
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("[REQ-F-015] scheduler.Wait() did not return within 2s after shutdown")
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("[REQ-F-015] shutdown took %v, want < 500ms", d)
	}
	deadline := time.Now().Add(time.Second)
	for cancelledOnServer.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if cancelledOnServer.Load() == 0 {
		t.Errorf("[RISK-006] server never observed request cancellation")
	}
}
