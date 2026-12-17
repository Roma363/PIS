package reporter_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/reporter"
)

var requiredKeys = []string{"error", "http_code", "id", "latency_ms", "status", "timestamp", "url"}

func sample(id string) domain.CheckResult {
	return domain.CheckResult{
		Timestamp: time.Date(2026, 12, 17, 21, 8, 53, 123_000_000, time.UTC),
		ID:        id,
		URL:       "https://example.com/" + id,
		Status:    domain.StatusUp,
		HTTPCode:  200,
		LatencyMs: 650,
		Error:     "",
	}
}

func splitLines(t *testing.T, s string) []string {
	t.Helper()
	if s == "" {
		return nil
	}
	if !strings.HasSuffix(s, "\n") {
		t.Fatalf("[REQ-F-013] output must end with newline, got %q", s)
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func decodeLine(t *testing.T, line string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("[REQ-NF-003] line is not a valid JSON document: %q (%v)", line, err)
	}
	return m
}

func assertExactKeys(t *testing.T, m map[string]any) {
	t.Helper()
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != strings.Join(requiredKeys, ",") {
		t.Fatalf("[REQ-F-013] keys = %v, want exactly %v", keys, requiredKeys)
	}
}

// TC-REP-001 / BDD-001: один виклик Report -> рівно один JSON-рядок із 7 полями та точними значеннями.
func TestReport_SingleLineSevenFields(t *testing.T) {
	var buf bytes.Buffer
	if err := reporter.NewJSONL(&buf).Report(sample("svc-1")); err != nil {
		t.Fatalf("Report: %v", err)
	}
	lines := splitLines(t, buf.String())
	if len(lines) != 1 {
		t.Fatalf("[REQ-F-013] expected exactly 1 line, got %d: %q", len(lines), buf.String())
	}
	m := decodeLine(t, lines[0])
	assertExactKeys(t, m)
	want := map[string]any{
		"id":         "svc-1",
		"url":        "https://example.com/svc-1",
		"status":     "UP",
		"http_code":  float64(200),
		"latency_ms": float64(650),
		"error":      "",
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("[REQ-F-013] %s = %#v, want %#v", k, m[k], v)
		}
	}
	// timestamp: допускається будь-яка точність RFC3339, але той самий момент часу в UTC.
	raw, _ := m["timestamp"].(string)
	ts, _ := time.Parse(time.RFC3339, raw)
	if !strings.HasSuffix(raw, "Z") {
		t.Errorf("[REQ-F-014] timestamp %q must end with 'Z'", raw)
	}
	if !ts.Equal(sample("").Timestamp) {
		t.Errorf("[REQ-F-014] timestamp %v, want %v", m["timestamp"], sample("").Timestamp)
	}
}

// TC-REP-002 / REQ-F-014: timestamp з не-UTC поясом серіалізується як RFC3339 UTC із "Z".
func TestReport_TimestampRFC3339UTC(t *testing.T) {
	kyiv := time.FixedZone("EET", 2*60*60)
	res := sample("tz")
	res.Timestamp = time.Date(2026, 12, 17, 23, 8, 53, 0, kyiv) // = 21:08:53Z

	var buf bytes.Buffer
	if err := reporter.NewJSONL(&buf).Report(res); err != nil {
		t.Fatalf("Report: %v", err)
	}
	lines := splitLines(t, buf.String())
	if len(lines) != 1 {
		t.Fatalf("[REQ-F-013] expected 1 line, got %d", len(lines))
	}
	raw, _ := decodeLine(t, lines[0])["timestamp"].(string)
	if !strings.HasSuffix(raw, "Z") {
		t.Fatalf("[REQ-F-014] timestamp %q must end with 'Z' (UTC)", raw)
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		t.Fatalf("[REQ-F-014] timestamp %q is not RFC3339: %v", raw, err)
	}
	if !parsed.Equal(res.Timestamp) {
		t.Fatalf("[REQ-F-014] timestamp %v does not represent the same instant as %v", parsed, res.Timestamp)
	}
}

// TC-REP-003 / BDD-003: DOWN-результат зберігає http_code=0 і непорожнє error (поля не опускаються).
func TestReport_DownResultKeepsZeroAndError(t *testing.T) {
	res := sample("down")
	res.Status, res.HTTPCode, res.LatencyMs, res.Error = domain.StatusDown, 0, 2000, "request timeout after 2000ms"

	var buf bytes.Buffer
	if err := reporter.NewJSONL(&buf).Report(res); err != nil {
		t.Fatalf("Report: %v", err)
	}
	lines := splitLines(t, buf.String())
	if len(lines) != 1 {
		t.Fatalf("[REQ-F-013] expected 1 line, got %d", len(lines))
	}
	m := decodeLine(t, lines[0])
	assertExactKeys(t, m)
	if m["status"] != "DOWN" || m["http_code"] != float64(0) || m["error"] != res.Error {
		t.Fatalf("[BDD-003] got %v", m)
	}
}

// TC-REP-004: спецсимволи в error / url не ламають JSONL (екранування \n, лапок).
func TestReport_EscapesSpecialCharacters(t *testing.T) {
	res := sample("esc")
	res.Status, res.HTTPCode = domain.StatusDown, 0
	res.Error = "line1\nline2 \"quoted\" \t tab"

	var buf bytes.Buffer
	if err := reporter.NewJSONL(&buf).Report(res); err != nil {
		t.Fatalf("Report: %v", err)
	}
	lines := splitLines(t, buf.String())
	if len(lines) != 1 {
		t.Fatalf("[REQ-NF-003] newline in error must be escaped; got %d lines: %q", len(lines), buf.String())
	}
	if decodeLine(t, lines[0])["error"] != res.Error {
		t.Fatalf("[REQ-NF-003] error not round-tripped")
	}
}

// TC-REP-005: N викликів -> рівно N рядків у порядку викликів.
func TestReport_OneLinePerCall(t *testing.T) {
	var buf bytes.Buffer
	r := reporter.NewJSONL(&buf)
	for i := range 5 {
		if err := r.Report(sample(fmt.Sprintf("svc-%d", i))); err != nil {
			t.Fatalf("Report: %v", err)
		}
	}
	lines := splitLines(t, buf.String())
	if len(lines) != 5 {
		t.Fatalf("[REQ-F-013] expected 5 lines, got %d", len(lines))
	}
	for i, l := range lines {
		if id := decodeLine(t, l)["id"]; id != fmt.Sprintf("svc-%d", i) {
			t.Errorf("line %d id = %v", i, id)
		}
	}
}

// failingWriter завжди повертає помилку.
type failingWriter struct{}

var errBrokenPipe = errors.New("write: broken pipe")

func (failingWriter) Write([]byte) (int, error) { return 0, errBrokenPipe }

// TC-REP-006: помилка запису в stdout повертається викликачу (для логування ERROR).
func TestReport_WriterErrorPropagated(t *testing.T) {
	err := reporter.NewJSONL(failingWriter{}).Report(sample("x"))
	if !errors.Is(err, errBrokenPipe) {
		t.Fatalf("expected writer error to be propagated, got %v", err)
	}
}

// chunkyWriter навмисно НЕ потокобезпечний і пише кожен Write дрібними шматками
// з перемиканням горутин — будь-яка відсутність серіалізації в репортері дасть
// або перемішані байти, або data race під -race (RISK-003, RISK-014).
type chunkyWriter struct {
	buf []byte
}

func (c *chunkyWriter) Write(p []byte) (int, error) {
	for i := 0; i < len(p); i += 3 {
		end := min(i+3, len(p))
		c.buf = append(c.buf, p[i:end]...)
		runtime.Gosched()
	}
	return len(p), nil
}

// TC-REP-007 / REQ-NF-003: 50 горутин × 20 записів — кожен рядок валідний JSON, без перекриття та втрат.
func TestReport_ConcurrentWrites_NoInterleaving(t *testing.T) {
	w := &chunkyWriter{}
	r := reporter.NewJSONL(w)

	const workers, perWorker = 50, 20
	var wg sync.WaitGroup
	errCh := make(chan error, workers*perWorker)
	for g := range workers {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range perWorker {
				res := sample(fmt.Sprintf("w%02d-%02d", g, i))
				res.Error = strings.Repeat("e", 128)
				if err := r.Report(res); err != nil {
					errCh <- err
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("Report: %v", err)
	}

	lines := splitLines(t, string(w.buf))
	if len(lines) != workers*perWorker {
		t.Fatalf("[REQ-NF-003] expected %d lines, got %d", workers*perWorker, len(lines))
	}
	seen := make(map[string]bool, len(lines))
	for _, l := range lines {
		m := decodeLine(t, l)
		assertExactKeys(t, m)
		seen[m["id"].(string)] = true
	}
	if len(seen) != workers*perWorker {
		t.Fatalf("[REQ-NF-003] expected %d unique ids, got %d", workers*perWorker, len(seen))
	}
}

// TC-REP-008: NewStdout пише саме в os.Stdout (єдиний канал JSONL, REQ-F-013).
func TestNewStdout_WritesToStdout(t *testing.T) {
	orig := os.Stdout
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	os.Stdout = wr
	r := reporter.NewStdout() // має захопити поточний os.Stdout
	done := make(chan string)
	go func() { b, _ := io.ReadAll(rd); done <- string(b) }()

	repErr := r.Report(sample("stdout"))
	_ = wr.Close()
	os.Stdout = orig
	out := <-done

	if repErr != nil {
		t.Fatalf("Report: %v", repErr)
	}
	lines := splitLines(t, out)
	if len(lines) != 1 || decodeLine(t, lines[0])["id"] != "stdout" {
		t.Fatalf("[REQ-F-013] expected 1 JSONL line in stdout, got %q", out)
	}
}
