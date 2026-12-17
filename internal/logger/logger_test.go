package logger_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/logger"
)

// ---------- helpers ----------

func parseLines(t *testing.T, data string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for i, line := range strings.Split(strings.TrimRight(data, "\n"), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("[PLAN §3.3] log line %d is not valid JSON: %q (%v)", i+1, line, err)
		}
		out = append(out, m)
	}
	return out
}

// captureStdout підміняє os.Stdout на pipe та повертає все, що туди було записано під час fn.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("setup pipe: %v", err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() { os.Stdout = orig }()
	fn()
	_ = w.Close()
	os.Stdout = orig
	return <-done
}

// TC-LOG-001: формат JSON-запису: time (RFC3339, UTC "Z"), level, msg, component, event + довільні атрибути.
func TestEvent_JSONFormat_UTC(t *testing.T) {
	// Навмисно ненульовий локальний пояс, щоб перевірити саме конвертацію в UTC.
	origLocal := time.Local
	time.Local = time.FixedZone("EET", 2*60*60)
	defer func() { time.Local = origLocal }()

	var buf bytes.Buffer
	log, closeFn, err := logger.New(logger.Config{Stderr: &buf, Level: slog.LevelDebug})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = closeFn() }()

	logger.Event(log, slog.LevelInfo, logger.ComponentProbe, logger.EventProbeCompleted,
		"id", "svc-1", "status", "UP", "http_code", 200, "latency_ms", 42)

	lines := parseLines(t, buf.String())
	if len(lines) != 1 {
		t.Fatalf("[PLAN §3.3] expected exactly 1 log record, got %d: %q", len(lines), buf.String())
	}
	rec := lines[0]
	for _, k := range []string{"time", "level", "msg", "component", "event"} {
		if _, ok := rec[k]; !ok {
			t.Errorf("[PLAN §3.3] log record missing key %q: %v", k, rec)
		}
	}
	if rec["component"] != logger.ComponentProbe || rec["event"] != logger.EventProbeCompleted {
		t.Errorf("component/event = %v/%v, want %q/%q", rec["component"], rec["event"], logger.ComponentProbe, logger.EventProbeCompleted)
	}
	if rec["level"] != "INFO" {
		t.Errorf("level = %v, want INFO", rec["level"])
	}
	if rec["id"] != "svc-1" || rec["status"] != "UP" || rec["http_code"] != float64(200) {
		t.Errorf("custom attrs not preserved: %v", rec)
	}
	ts, _ := rec["time"].(string)
	parsed, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		t.Fatalf("[PLAN §3.3] time %q is not RFC3339: %v", ts, err)
	}
	if !strings.HasSuffix(ts, "Z") {
		t.Errorf("[PLAN §3.3] time %q must be UTC with 'Z' suffix", ts)
	}
	if d := time.Since(parsed); d < -time.Second || d > 5*time.Second {
		t.Errorf("time %v is not current (delta %v)", parsed, d)
	}
}

// TC-LOG-002: рівні логування фільтруються за Config.Level.
func TestEvent_LevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	log, closeFn, err := logger.New(logger.Config{Stderr: &buf, Level: slog.LevelWarn})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = closeFn() }()

	logger.Event(log, slog.LevelDebug, logger.ComponentScheduler, "debug.event")
	logger.Event(log, slog.LevelInfo, logger.ComponentScheduler, "info.event")
	logger.Event(log, slog.LevelWarn, logger.ComponentProbe, "warn.event")
	logger.Event(log, slog.LevelError, logger.ComponentProbe, "error.event")

	lines := parseLines(t, buf.String())
	if len(lines) != 2 {
		t.Fatalf("expected 2 records (WARN, ERROR), got %d: %q", len(lines), buf.String())
	}
	if lines[0]["event"] != "warn.event" || lines[1]["event"] != "error.event" {
		t.Errorf("unexpected events: %v / %v", lines[0]["event"], lines[1]["event"])
	}
}

// TC-LOG-003: запис одночасно у stderr-writer і лог-файл (--log-file); close закриває файл.
func TestNew_WritesToStderrAndFile(t *testing.T) {
	var buf bytes.Buffer
	path := filepath.Join(t.TempDir(), "gouptime.log")
	log, closeFn, err := logger.New(logger.Config{Stderr: &buf, FilePath: path, Level: slog.LevelInfo})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	logger.Event(log, slog.LevelInfo, logger.ComponentLifecycle, logger.EventLifecycleStartup, "resources", 2)
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}

	fileData, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	for name, data := range map[string]string{"stderr": buf.String(), "file": string(fileData)} {
		lines := parseLines(t, data)
		if len(lines) != 1 || lines[0]["event"] != logger.EventLifecycleStartup {
			t.Errorf("[PLAN §3.3] %s: expected 1 lifecycle.startup record, got %q", name, data)
		}
	}
}

// TC-LOG-004: лог-файл дописується (append), а не перезаписується.
func TestNew_FileAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gouptime.log")
	if err := os.WriteFile(path, []byte(`{"pre":"existing"}`+"\n"), 0o600); err != nil {
		t.Fatalf("setup: %v", err)
	}
	log, closeFn, err := logger.New(logger.Config{Stderr: io.Discard, FilePath: path})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	logger.Event(log, slog.LevelInfo, logger.ComponentLifecycle, logger.EventLifecycleStartup)
	_ = closeFn()

	data, _ := os.ReadFile(path)
	lines := parseLines(t, string(data))
	if len(lines) != 2 || lines[0]["pre"] != "existing" {
		t.Fatalf("expected existing line preserved + 1 new record, got %q", string(data))
	}
}

// TC-LOG-005: неможливо відкрити лог-файл -> помилка конструктора (Fail-Fast).
func TestNew_InvalidFilePath_Error(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "gouptime.log")
	_, _, err := logger.New(logger.Config{Stderr: io.Discard, FilePath: path})
	if err == nil {
		t.Fatalf("expected error for unopenable log file %q", path)
	}
}

// TC-LOG-006: повна ізоляція від stdout (REQ-F-013, REQ-NF-003) — жодного байта в os.Stdout.
func TestLogger_NeverWritesToStdout(t *testing.T) {
	var buf bytes.Buffer
	path := filepath.Join(t.TempDir(), "gouptime.log")

	out := captureStdout(t, func() {
		log, closeFn, err := logger.New(logger.Config{Stderr: &buf, FilePath: path, Level: slog.LevelDebug})
		if err != nil {
			t.Errorf("New: %v", err)
			return
		}
		for _, lvl := range []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError} {
			logger.Event(log, lvl, logger.ComponentProbe, "isolation.check")
		}
		_ = closeFn()
	})

	if out != "" {
		t.Fatalf("[REQ-F-013/REQ-NF-003] logger wrote %d bytes to stdout: %q", len(out), out)
	}
	if n := len(parseLines(t, buf.String())); n != 4 {
		t.Fatalf("[PLAN §3.3] expected 4 records in stderr writer, got %d", n)
	}
}

// TC-LOG-007: Config.Stderr == nil -> дефолт os.Stderr (не stdout).
func TestNew_NilStderr_DefaultsToStderrNotStdout(t *testing.T) {
	origErr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	os.Stderr = w
	errDone := make(chan string)
	go func() { b, _ := io.ReadAll(r); errDone <- string(b) }()

	out := captureStdout(t, func() {
		log, closeFn, err := logger.New(logger.Config{})
		if err != nil {
			t.Errorf("New: %v", err)
			return
		}
		logger.Event(log, slog.LevelInfo, logger.ComponentLifecycle, logger.EventLifecycleStartup)
		_ = closeFn()
	})
	_ = w.Close()
	os.Stderr = origErr
	stderrOut := <-errDone

	if out != "" {
		t.Errorf("[REQ-F-013] default logger wrote to stdout: %q", out)
	}
	if !strings.Contains(stderrOut, logger.EventLifecycleStartup) {
		t.Errorf("[PLAN §3.3] default logger must write to os.Stderr, got %q", stderrOut)
	}
}

// TC-LOG-008 / RISK-003: конкурентний запис із 50 горутин — кожен рядок валідний JSON, нічого не втрачено.
func TestEvent_ConcurrentWrites_NoInterleaving(t *testing.T) {
	var buf bytes.Buffer // захист writer-а — відповідальність логера
	log, closeFn, err := logger.New(logger.Config{Stderr: &buf, Level: slog.LevelInfo})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = closeFn() }()

	const workers, perWorker = 50, 20
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := range perWorker {
				logger.Event(log, slog.LevelInfo, logger.ComponentScheduler, "concurrency.check",
					"worker", w, "seq", i, "payload", strings.Repeat("p", 200))
			}
		}(w)
	}
	wg.Wait()

	lines := parseLines(t, buf.String())
	if len(lines) != workers*perWorker {
		t.Fatalf("[RISK-003] expected %d records, got %d", workers*perWorker, len(lines))
	}
	seen := map[string]bool{}
	for _, l := range lines {
		seen[fmt.Sprintf("%v-%v", l["worker"], l["seq"])] = true
	}
	if len(seen) != workers*perWorker {
		t.Fatalf("[RISK-003] expected %d unique records, got %d", workers*perWorker, len(seen))
	}
}
