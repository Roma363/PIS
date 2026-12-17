package probe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/probe"
)

// ---------- helpers ----------

// hitCounter рахує запити за шляхом і методом.
type hitCounter struct {
	mu      sync.Mutex
	paths   map[string]int
	methods map[string]int
	total   atomic.Int64
}

func newHitCounter() *hitCounter {
	return &hitCounter{paths: map[string]int{}, methods: map[string]int{}}
}

func (h *hitCounter) record(r *http.Request) {
	h.total.Add(1)
	h.mu.Lock()
	h.paths[r.URL.Path]++
	h.methods[r.Method]++
	h.mu.Unlock()
}

func (h *hitCounter) path(p string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.paths[p]
}

func (h *hitCounter) method(m string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.methods[m]
}

func resource(id, url string, warningMs, timeoutMs int) domain.Resource {
	return domain.Resource{ID: id, URL: url, IntervalSeconds: 10, TimeoutMs: timeoutMs, WarningThresholdMs: warningMs}
}

// sleepOrCancel імітує повільний сервер, не блокуючи srv.Close() після скасування клієнтом.
func sleepOrCancel(r *http.Request, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-r.Context().Done():
		return false
	}
}

func assertResult(t *testing.T, req string, got domain.CheckResult, wantStatus domain.AvailabilityStatus, wantCode int, wantErrEmpty bool) {
	t.Helper()
	if got.Status != wantStatus {
		t.Errorf("[%s] status = %q, want %q (result: %+v)", req, got.Status, wantStatus, got)
	}
	if got.HTTPCode != wantCode {
		t.Errorf("[%s] http_code = %d, want %d", req, got.HTTPCode, wantCode)
	}
	if wantErrEmpty && got.Error != "" {
		t.Errorf("[%s] error = %q, want empty", req, got.Error)
	}
	if !wantErrEmpty && got.Error == "" {
		t.Errorf("[%s] error is empty, want non-empty description", req)
	}
}

// redirectChainServer: /hop/N -> /hop/N-1 -> ... -> /hop/0 (200).
// Коди редиректів чергуються 301 / 302 / 307.
func redirectChainServer(h *hitCounter, delay time.Duration, finalCode int) *httptest.Server {
	codes := []int{http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.record(r)
		n, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hop/"))
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if n == 0 {
			if delay > 0 && !sleepOrCancel(r, delay) {
				return
			}
			w.WriteHeader(finalCode)
			_, _ = w.Write([]byte("final"))
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/hop/%d", n-1), codes[n%len(codes)])
	}))
}

// ---------- REQ-F-007: один GET, тайм-аут, без retries ----------

// TC-PRB-001 / BDD-001: 200 швидко -> UP, повний CheckResult.
func TestCheck_OK_UP_FullResult(t *testing.T) {
	h := newHitCounter()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.record(r)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := resource("svc-ok", srv.URL+"/health", 800, 2000)
	before := time.Now()
	got := probe.New().Check(context.Background(), r)

	assertResult(t, "BDD-001/REQ-F-010", got, domain.StatusUp, 200, true)
	if got.ID != r.ID || got.URL != r.URL {
		t.Errorf("[REQ-F-013] id/url = %q/%q, want %q/%q", got.ID, got.URL, r.ID, r.URL)
	}
	if got.Timestamp.IsZero() || got.Timestamp.Location() != time.UTC {
		t.Errorf("[REQ-F-014] timestamp = %v (loc %v), want non-zero UTC", got.Timestamp, got.Timestamp.Location())
	}
	if got.Timestamp.Before(before.Add(-time.Second)) || got.Timestamp.After(time.Now().Add(time.Second)) {
		t.Errorf("[REQ-F-014] timestamp %v outside test window", got.Timestamp)
	}
	if got.LatencyMs < 0 || got.LatencyMs > 800 {
		t.Errorf("[RISK-002] latency_ms = %d, want in [0, 800] for an instant local server", got.LatencyMs)
	}
	if n := h.total.Load(); n != 1 {
		t.Errorf("[REQ-F-007] expected exactly 1 request, got %d", n)
	}
	if n := h.method(http.MethodGet); n != 1 {
		t.Errorf("[REQ-F-007] expected exactly 1 GET, got %d", n)
	}
}

// TC-PRB-002: 5xx -> DOWN з кінцевим кодом, рівно 1 запит (без retries).
func TestCheck_ServerError_DOWN_NoRetry(t *testing.T) {
	for _, code := range []int{400, 404, 500, 503} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			h := newHitCounter()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				h.record(r)
				w.WriteHeader(code)
			}))
			defer srv.Close()

			got := probe.New().Check(context.Background(), resource("svc", srv.URL, 800, 2000))
			assertResult(t, "REQ-F-012", got, domain.StatusDown, code, true)
			if n := h.total.Load(); n != 1 {
				t.Errorf("[REQ-F-007] expected exactly 1 request (no retries), got %d", n)
			}
		})
	}
}

// TC-PRB-003 / BDD-002 (без редиректу): затримка в (warning, timeout] -> DEGRADED.
func TestCheck_SlowWithinTimeout_DEGRADED(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sleepOrCancel(r, 250*time.Millisecond) {
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	got := probe.New().Check(context.Background(), resource("slow", srv.URL, 100, 1500))
	assertResult(t, "REQ-F-011", got, domain.StatusDegraded, 200, true)
	if got.LatencyMs < 250 {
		t.Errorf("[RISK-002] latency_ms = %d, want >= 250 (server delay)", got.LatencyMs)
	}
}

// TC-PRB-004 / BDD-003 / REQ-NF-004: перевищення timeout -> DOWN, http_code=0, помилка тайм-ауту,
// запит скасовано не пізніше timeout + накладні витрати.
func TestCheck_Timeout_DOWN_Code0_Cancelled(t *testing.T) {
	h := newHitCounter()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.record(r)
		if sleepOrCancel(r, 3*time.Second) {
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	const timeoutMs = 300
	start := time.Now()
	got := probe.New().Check(context.Background(), resource("hang", srv.URL, 100, timeoutMs))
	elapsed := time.Since(start)

	assertResult(t, "BDD-003/REQ-NF-004", got, domain.StatusDown, 0, false)
	if !strings.Contains(strings.ToLower(got.Error), "timeout") && !strings.Contains(strings.ToLower(got.Error), "deadline") {
		t.Errorf("[BDD-003] error = %q, want timeout description", got.Error)
	}
	if elapsed > timeoutMs*time.Millisecond+400*time.Millisecond {
		t.Errorf("[REQ-NF-004] check took %v, want <= timeout(%dms)+overhead", elapsed, timeoutMs)
	}
	if n := h.total.Load(); n != 1 {
		t.Errorf("[BDD-003] expected exactly 1 request (no retry after timeout), got %d", n)
	}
}

// TC-PRB-005: мережева помилка (connection refused) -> DOWN, http_code=0, непорожня помилка.
func TestCheck_ConnectionRefused_DOWN_Code0(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // порт гарантовано закритий

	got := probe.New().Check(context.Background(), resource("refused", "http://"+addr, 800, 2000))
	assertResult(t, "REQ-F-012", got, domain.StatusDown, 0, false)
}

// TC-PRB-006: сервер обриває з'єднання без відповіді -> DOWN, http_code=0, рівно 1 запит.
func TestCheck_ConnectionReset_DOWN_Code0_NoRetry(t *testing.T) {
	h := newHitCounter()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.record(r)
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("setup: hijacking not supported")
			return
		}
		conn, _, err := hj.Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	defer srv.Close()

	got := probe.New().Check(context.Background(), resource("reset", srv.URL, 800, 2000))
	assertResult(t, "REQ-F-012", got, domain.StatusDown, 0, false)
	if n := h.total.Load(); n != 1 {
		t.Errorf("[REQ-F-007] expected exactly 1 request (no retries), got %d", n)
	}
}

// TC-PRB-007: HTTPS через httptest.NewTLSServer -> UP.
func TestCheck_HTTPS_UP(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p := probe.New(probe.WithTransport(srv.Client().Transport))
	got := p.Check(context.Background(), resource("tls", srv.URL, 800, 2000))
	assertResult(t, "REQ-F-007", got, domain.StatusUp, 200, true)
}

// ---------- REQ-NF-008: незалежність від body ----------

// TC-PRB-008
func TestCheck_BodyIndependence(t *testing.T) {
	bodies := map[string][]byte{
		"empty": nil,
		"json":  []byte(`{"status":"DOWN","healthy":false}`),
		"html":  []byte(`<html><body><h1>Error 500</h1>DOWN</body></html>`),
		"large": bytes.Repeat([]byte("x"), 2<<20),
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(body)
			}))
			defer srv.Close()
			got := probe.New().Check(context.Background(), resource("body-"+name, srv.URL, 800, 2000))
			assertResult(t, "REQ-NF-008", got, domain.StatusUp, 200, true)
		})
	}
}

// ---------- REQ-F-008: максимум 3 редиректи ----------

// TC-PRB-009: 0 / 1 / 3 редиректи -> класифікація за FinalResponse.
func TestCheck_RedirectsUpToLimit_FinalResponse(t *testing.T) {
	for _, hops := range []int{0, 1, 2, 3} {
		t.Run(fmt.Sprintf("%d_redirects", hops), func(t *testing.T) {
			h := newHitCounter()
			srv := redirectChainServer(h, 0, http.StatusOK)
			defer srv.Close()

			got := probe.New().Check(context.Background(), resource("redir", fmt.Sprintf("%s/hop/%d", srv.URL, hops), 800, 2000))
			assertResult(t, "REQ-F-008", got, domain.StatusUp, 200, true)
			if n := h.path("/hop/0"); n != 1 {
				t.Errorf("[REQ-F-008] final endpoint hit %d times, want 1", n)
			}
			if n := h.total.Load(); n != int64(hops+1) {
				t.Errorf("[REQ-F-007] total requests = %d, want %d (initial + %d redirects)", n, hops+1, hops)
			}
		})
	}
}

// TC-PRB-010: редирект на кінцевий 500 -> DOWN з http_code кінцевої відповіді (не 301).
func TestCheck_RedirectToServerError_UsesFinalCode(t *testing.T) {
	h := newHitCounter()
	srv := redirectChainServer(h, 0, http.StatusInternalServerError)
	defer srv.Close()

	got := probe.New().Check(context.Background(), resource("redir500", srv.URL+"/hop/1", 800, 2000))
	assertResult(t, "REQ-F-008/REQ-F-012", got, domain.StatusDown, 500, true)
}

// TC-PRB-011 / BDD-002: 301 -> 200 із сумарною затримкою в (warning, timeout] -> DEGRADED, http_code=200.
func TestCheck_BDD002_RedirectThenSlow_DEGRADED(t *testing.T) {
	h := newHitCounter()
	srv := redirectChainServer(h, 250*time.Millisecond, http.StatusOK)
	defer srv.Close()

	got := probe.New().Check(context.Background(), resource("bdd-002", srv.URL+"/hop/1", 100, 1500))
	assertResult(t, "BDD-002", got, domain.StatusDegraded, 200, true)
}

// TC-PRB-012 / BDD-003: 4 редиректи -> DOWN, http_code=0, помилка редиректу, 4-й не виконується.
func TestCheck_FourRedirects_DOWN_Code0(t *testing.T) {
	h := newHitCounter()
	srv := redirectChainServer(h, 0, http.StatusOK)
	defer srv.Close()

	got := probe.New().Check(context.Background(), resource("redir4", srv.URL+"/hop/4", 800, 2000))
	assertResult(t, "REQ-F-008/BDD-003", got, domain.StatusDown, 0, false)
	if !strings.Contains(strings.ToLower(got.Error), "redirect") {
		t.Errorf("[BDD-003] error = %q, want redirect error description", got.Error)
	}
	if n := h.path("/hop/0"); n != 0 {
		t.Errorf("[REQ-F-008] 4th redirect must not be followed: final endpoint hit %d times", n)
	}
	if n := h.total.Load(); n > 4 {
		t.Errorf("[REQ-F-008] total requests = %d, want <= 4 (initial + 3 redirects)", n)
	}
}

// TC-PRB-013 / BDD-003: цикл A -> B -> A -> ... -> DOWN, http_code=0, обмежена кількість запитів.
func TestCheck_RedirectLoop_DOWN_Code0(t *testing.T) {
	h := newHitCounter()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.record(r)
		switch r.URL.Path {
		case "/a":
			http.Redirect(w, r, "/b", http.StatusFound)
		default:
			http.Redirect(w, r, "/a", http.StatusFound)
		}
	}))
	defer srv.Close()

	start := time.Now()
	got := probe.New().Check(context.Background(), resource("loop", srv.URL+"/a", 800, 2000))
	assertResult(t, "REQ-F-008/BDD-003", got, domain.StatusDown, 0, false)
	if n := h.total.Load(); n == 0 || n > 4 {
		t.Errorf("[REQ-F-008] redirect loop requests = %d, want in [1, 4]", n)
	}
	if time.Since(start) > time.Second {
		t.Errorf("[REQ-F-008] redirect loop must terminate quickly, took %v", time.Since(start))
	}
}

// TC-PRB-014 / RISK-006: зовнішнє скасування ctx (shutdown) негайно перериває запит.
func TestCheck_ContextCancelled_AbortsImmediately(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(started) })
		if sleepOrCancel(r, 5*time.Second) {
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
		}
		cancel()
	}()

	done := make(chan domain.CheckResult, 1)
	go func() { done <- probe.New().Check(ctx, resource("cancel", srv.URL, 1000, 5000)) }()

	select {
	case got := <-done:
		if got.Status != domain.StatusDown || got.HTTPCode != 0 || got.Error == "" {
			t.Fatalf("[REQ-F-015/RISK-006] cancelled check = %+v, want DOWN, http_code=0, non-empty error", got)
		}
		select {
		case <-started:
		default:
			t.Fatalf("[RISK-006] request never reached the server: cancellation not exercised")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("[RISK-006] Check did not return after ctx cancellation")
	}
}

// ---------- Логування probe-подій (stderr / файл, не stdout) ----------

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) events() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(s.b.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) != nil {
			out["<invalid-json>"]++
			continue
		}
		if m["component"] == logger.ComponentProbe {
			if ev, ok := m["event"].(string); ok {
				out[ev]++
			}
		}
	}
	return out
}

// TC-PRB-015: probe.start, probe.redirect, probe.completed пишуться у системний логер.
func TestCheck_LogsProbeEvents(t *testing.T) {
	h := newHitCounter()
	srv := redirectChainServer(h, 0, http.StatusOK)
	defer srv.Close()

	buf := &syncBuffer{}
	log, closeFn, err := logger.New(logger.Config{Stderr: buf})
	if err != nil {
		t.Fatalf("setup logger: %v", err)
	}
	defer func() { _ = closeFn() }()

	got := probe.New(probe.WithLogger(log)).Check(context.Background(), resource("logged", srv.URL+"/hop/2", 800, 2000))
	if got.Status != domain.StatusUp {
		t.Errorf("[REQ-F-008] status = %q, want UP", got.Status)
	}
	ev := buf.events()
	for _, want := range []string{logger.EventProbeStart, logger.EventProbeRedirect, logger.EventProbeCompleted} {
		if ev[want] == 0 {
			t.Errorf("[PLAN §3.3] expected log event %q, got events %v", want, ev)
		}
	}
	if ev["<invalid-json>"] > 0 {
		t.Errorf("[PLAN §3.3] system log contains non-JSON lines")
	}
}

// TC-PRB-016 / RISK-003: конкурентні перевірки одним HTTPProber під -race.
func TestCheck_ConcurrentUse_RaceFree(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p := probe.New()
	var wg sync.WaitGroup
	var up atomic.Int64
	for i := range 20 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if p.Check(context.Background(), resource(fmt.Sprintf("c-%d", i), srv.URL, 800, 2000)).Status == domain.StatusUp {
				up.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if up.Load() != 20 {
		t.Fatalf("[REQ-NF-002] concurrent checks UP = %d, want 20", up.Load())
	}
}
