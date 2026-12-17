package tests

// Runtime-контрактні та HTTP-інтеграційні тести REST API GoUptime (Етап 2B, TASK-026):
// об'єднують реальні store.NewMemory + probe.New + reporter.NewJSONL + scheduler.New +
// logger.New + api.NewHandler проти локальних httptest-серверів і валідують кожну JSON-відповідь
// за реальними схемами зі spec/openapi.yaml (POS-001..006, NEG-001..006, BDD-001..003).

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/api"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/probe"
	"github.com/Roma363/gouptime-pis/internal/reporter"
	"github.com/Roma363/gouptime-pis/internal/scheduler"
	"github.com/Roma363/gouptime-pis/internal/store"
)

type apiRuntimeEnv struct {
	spec   map[string]any
	server *httptest.Server
	client *http.Client
	stdout *lockedBuffer
	stderr *lockedBuffer
	sched  *scheduler.Scheduler
	cancel context.CancelFunc
}

func newAPIRuntimeEnv(t *testing.T, withScheduler bool) *apiRuntimeEnv {
	t.Helper()
	spec := loadOpenAPISpec(t)
	stdout := &lockedBuffer{}
	stderr := &lockedBuffer{}
	log, closeLog, err := logger.New(logger.Config{Stderr: stderr, Level: slog.LevelDebug})
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}

	st := store.NewMemory(store.WithLogger(log))
	pr := probe.New(probe.WithLogger(log))
	rep := reporter.NewJSONL(stdout)

	var sched *scheduler.Scheduler
	ctx, cancel := context.WithCancel(context.Background())
	if withScheduler {
		sched = scheduler.New(pr, rep, scheduler.WithLogger(log), scheduler.WithIntervalUnit(25*time.Millisecond))
		sched.Start(ctx, nil)
	}

	var apiSched api.ResourceScheduler
	if sched != nil {
		apiSched = sched
	}
	handler := api.NewHandler(st, apiSched, pr, rep, log)
	srv := httptest.NewServer(handler)

	t.Cleanup(func() {
		srv.Close()
		cancel()
		if sched != nil {
			sched.Wait()
		}
		_ = closeLog()
	})

	return &apiRuntimeEnv{
		spec:   spec,
		server: srv,
		client: srv.Client(),
		stdout: stdout,
		stderr: stderr,
		sched:  sched,
		cancel: cancel,
	}
}

func (e *apiRuntimeEnv) req(t *testing.T, method, path, body string) (int, http.Header, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	httpReq, err := http.NewRequest(method, e.server.URL+path, r)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if body != "" {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.client.Do(httpReq)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp.StatusCode, resp.Header, data
}

func (e *apiRuntimeEnv) assertMatchesOpenAPISchema(t *testing.T, schema map[string]any, body []byte, label string) any {
	t.Helper()
	var val any
	if err := json.Unmarshal(body, &val); err != nil {
		t.Fatalf("[%s] response is not valid JSON: %v (body=%q)", label, err, string(body))
	}
	if violations := validateAgainstOpenAPISchema(e.spec, schema, val, "$."+label); len(violations) > 0 {
		t.Errorf("[%s] response violates spec/openapi.yaml schema: %v (body=%s)", label, violations, string(body))
	}
	return val
}

func assertNoGoInternalDetails(t *testing.T, body []byte, label string) {
	t.Helper()
	s := string(body)
	for _, m := range []string{"goroutine ", "runtime.", ".go:", "sync.Mutex", "sync.RWMutex", "internal/", "panic:"} {
		if strings.Contains(s, m) {
			t.Errorf("[%s/REQ-API-005] response leaked internal marker %q: %s", label, m, s)
		}
	}
}

// TC-CTR-001 (POS-001, POS-002, POS-006, REQ-API-001..003, REQ-F-005):
// Повний життєвий цикл ресурсу через реальні store + scheduler + HTTP-сервер:
// GET [] -> POST 201 (дефолти 10/2000/800) -> GET list -> GET {id} -> DELETE 204 (зупинка воркера) -> GET 404.
func TestContract_POS001_POS002_POS006_ResourceLifecycle(t *testing.T) {
	var hits atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	env := newAPIRuntimeEnv(t, true)
	resourceSchema := getMap(t, env.spec, "components", "schemas", "Resource")
	listSchema := getMap(t, env.spec, "paths", "/api/v1/resources", "get", "responses", "200", "content", "application/json", "schema")
	errorSchema := getMap(t, env.spec, "components", "schemas", "ErrorResponse")

	// 1. Порожній список: 200 OK, "[]".
	code, _, body := env.req(t, http.MethodGet, "/api/v1/resources", "")
	if code != http.StatusOK {
		t.Fatalf("[POS-002] empty GET /api/v1/resources status = %d, want 200 (body=%q)", code, string(body))
	}
	if strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("[POS-002] empty GET /api/v1/resources body = %q, want []", string(body))
	}
	env.assertMatchesOpenAPISchema(t, listSchema, body, "POS-002.empty")

	// 2. POS-001: мінімальний POST із дефолтами 10/2000/800.
	code, _, body = env.req(t, http.MethodPost, "/api/v1/resources", `{"id":"kpi-main","url":"`+target.URL+`"}`)
	if code != http.StatusCreated {
		t.Fatalf("[POS-001] POST /api/v1/resources status = %d, want 201 (body=%q)", code, string(body))
	}
	createdVal := env.assertMatchesOpenAPISchema(t, resourceSchema, body, "POS-001.created")
	createdObj := createdVal.(map[string]any)
	if createdObj["interval_seconds"] != float64(10) || createdObj["timeout_ms"] != float64(2000) || createdObj["warning_threshold_ms"] != float64(800) {
		t.Errorf("[POS-001/REQ-F-005] defaults not applied: %s", string(body))
	}

	// 3. POS-002: GET /api/v1/resources та GET /api/v1/resources/{id}.
	code, _, body = env.req(t, http.MethodGet, "/api/v1/resources", "")
	if code != http.StatusOK {
		t.Fatalf("[POS-002] GET list status = %d, want 200", code)
	}
	listVal := env.assertMatchesOpenAPISchema(t, listSchema, body, "POS-002.list").([]any)
	if len(listVal) != 1 {
		t.Fatalf("[POS-002] expected 1 resource in list, got %d", len(listVal))
	}

	code, _, body = env.req(t, http.MethodGet, "/api/v1/resources/kpi-main", "")
	if code != http.StatusOK {
		t.Fatalf("[POS-002] GET by id status = %d, want 200 (body=%q)", code, string(body))
	}
	env.assertMatchesOpenAPISchema(t, resourceSchema, body, "POS-002.item")

	// 4. POS-006: DELETE /api/v1/resources/{id} -> 204 без тіла + зупинка воркера в scheduler.
	code, _, body = env.req(t, http.MethodDelete, "/api/v1/resources/kpi-main", "")
	if code != http.StatusNoContent {
		t.Fatalf("[POS-006] DELETE status = %d, want 204 (body=%q)", code, string(body))
	}
	if len(body) != 0 {
		t.Errorf("[POS-006] DELETE 204 must have empty body, got %q", string(body))
	}

	// Дати воркеру завершитися і переконатися, що нових періодичних запитів немає.
	time.Sleep(60 * time.Millisecond)
	hitsAfterDelete := hits.Load()
	time.Sleep(120 * time.Millisecond)
	if hits.Load() != hitsAfterDelete {
		t.Errorf("[POS-006/REQ-API-003] scheduler continued polling deleted resource: %d -> %d", hitsAfterDelete, hits.Load())
	}

	// Повторний GET -> 404 RESOURCE_NOT_FOUND за схемою ErrorResponse.
	code, _, body = env.req(t, http.MethodGet, "/api/v1/resources/kpi-main", "")
	if code != http.StatusNotFound {
		t.Fatalf("[POS-006/NEG-006] GET deleted resource status = %d, want 404", code)
	}
	errObj := env.assertMatchesOpenAPISchema(t, errorSchema, body, "POS-006.404").(map[string]any)
	if errObj["code"] != "RESOURCE_NOT_FOUND" {
		t.Errorf("[POS-006] expected code=RESOURCE_NOT_FOUND, got %v", errObj["code"])
	}
}

// TC-CTR-002 (POS-003, BDD-001, REQ-API-004, REQ-F-010, REQ-F-013, REQ-F-014, docs/api_design.md §3.1):
// GET .../results до першої перевірки -> 404; POST .../checks -> 200 UP (7 полів, RFC3339 UTC),
// оновлює LastResult (GET .../results -> 200) і пише рівно 1 JSONL-рядок у stdout.
func TestContract_POS003_BDD001_SyncCheckUP_UpdatesLastResultAndStdoutJSONL(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	// scheduler вимкнений, щоб у stdout потрапив виключно результат синхронної POST .../checks.
	env := newAPIRuntimeEnv(t, false)
	checkResultSchema := getMap(t, env.spec, "components", "schemas", "CheckResult")
	errorSchema := getMap(t, env.spec, "components", "schemas", "ErrorResponse")

	code, _, body := env.req(t, http.MethodPost, "/api/v1/resources", `{"id":"kpi-up","url":"`+target.URL+`"}`)
	if code != http.StatusCreated {
		t.Fatalf("setup POST resource status = %d, want 201 (body=%q)", code, string(body))
	}

	// До першої перевірки GET .../results -> 404 RESOURCE_NOT_FOUND.
	code, _, body = env.req(t, http.MethodGet, "/api/v1/resources/kpi-up/results", "")
	if code != http.StatusNotFound {
		t.Fatalf("[REQ-API-004/docs §3.1] GET .../results before first check status = %d, want 404 (body=%q)", code, string(body))
	}
	errObj := env.assertMatchesOpenAPISchema(t, errorSchema, body, "POS-003.noResult404").(map[string]any)
	if errObj["code"] != "RESOURCE_NOT_FOUND" {
		t.Errorf("[REQ-API-004] expected code=RESOURCE_NOT_FOUND, got %v", errObj["code"])
	}

	// Синхронна перевірка POST .../checks -> 200 OK, status=UP.
	code, _, body = env.req(t, http.MethodPost, "/api/v1/resources/kpi-up/checks", "")
	if code != http.StatusOK {
		t.Fatalf("[POS-003/BDD-001] POST .../checks status = %d, want 200 (body=%q)", code, string(body))
	}
	resObj := env.assertMatchesOpenAPISchema(t, checkResultSchema, body, "POS-003.checkUP").(map[string]any)
	if len(resObj) != 7 {
		t.Errorf("[REQ-F-013] CheckResult has %d keys, want 7", len(resObj))
	}
	if resObj["status"] != "UP" || resObj["http_code"] != float64(200) || resObj["error"] != "" {
		t.Errorf("[POS-003/BDD-001] unexpected CheckResult values: %s", string(body))
	}

	// GET .../results -> 200 OK із тим самим LastResult.
	code, _, lastBody := env.req(t, http.MethodGet, "/api/v1/resources/kpi-up/results", "")
	if code != http.StatusOK {
		t.Fatalf("[POS-003/REQ-API-004] GET .../results after check status = %d, want 200 (body=%q)", code, string(lastBody))
	}
	lastObj := env.assertMatchesOpenAPISchema(t, checkResultSchema, lastBody, "POS-003.lastResult").(map[string]any)
	if lastObj["timestamp"] != resObj["timestamp"] || lastObj["status"] != "UP" || lastObj["http_code"] != float64(200) {
		t.Errorf("[REQ-API-004] LastResult does not match POST .../checks result: last=%s check=%s", string(lastBody), string(body))
	}

	// stdout містить рівно 1 JSONL-рядок CheckResult без полів системного логера.
	lines := strings.Split(strings.TrimRight(env.stdout.String(), "\n"), "\n")
	if len(lines) != 1 || lines[0] == "" {
		t.Fatalf("[REQ-F-013/docs §3.1] stdout JSONL lines = %d, want exactly 1 (raw=%q)", len(lines), env.stdout.String())
	}
	jsonlObj := env.assertMatchesOpenAPISchema(t, checkResultSchema, []byte(lines[0]), "POS-003.stdoutJSONL").(map[string]any)
	if jsonlObj["id"] != "kpi-up" || jsonlObj["status"] != "UP" {
		t.Errorf("[REQ-F-013] unexpected stdout JSONL: %s", lines[0])
	}
}

// TC-CTR-003 (POS-004, BDD-002, REQ-API-004, REQ-F-008, REQ-F-011):
// Редирект 301 -> 200 із затримкою в інтервалі (warning_threshold_ms, timeout_ms] -> 200 OK, status=DEGRADED, http_code=200.
func TestContract_POS004_BDD002_RedirectAndLatencyDEGRADED(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	})
	target := httptest.NewServer(mux)
	defer target.Close()

	env := newAPIRuntimeEnv(t, false)
	checkResultSchema := getMap(t, env.spec, "components", "schemas", "CheckResult")

	code, _, body := env.req(t, http.MethodPost, "/api/v1/resources",
		`{"id":"kpi-degraded","url":"`+target.URL+`/start","timeout_ms":1500,"warning_threshold_ms":50}`)
	if code != http.StatusCreated {
		t.Fatalf("setup POST resource status = %d, want 201 (body=%q)", code, string(body))
	}

	code, _, body = env.req(t, http.MethodPost, "/api/v1/resources/kpi-degraded/checks", "")
	if code != http.StatusOK {
		t.Fatalf("[POS-004/BDD-002] POST .../checks status = %d, want 200 (body=%q)", code, string(body))
	}
	resObj := env.assertMatchesOpenAPISchema(t, checkResultSchema, body, "POS-004.DEGRADED").(map[string]any)
	if resObj["status"] != "DEGRADED" || resObj["http_code"] != float64(200) || resObj["error"] != "" {
		t.Errorf("[POS-004/BDD-002] expected DEGRADED, http_code=200, error=\"\"; got: %s", string(body))
	}
}

// TC-CTR-004 (POS-005, BDD-003, REQ-API-004, REQ-F-008, REQ-F-012, REQ-NF-004):
// (a) Тайм-аут запиту та (b) > 3 редиректів -> HTTP 200 OK із CheckResult {status: DOWN, http_code: 0, error != ""}, без retries.
func TestContract_POS005_BDD003_TimeoutAndRedirectLimitDOWN(t *testing.T) {
	var timeoutHits atomic.Int64
	slowTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timeoutHits.Add(1)
		select {
		case <-time.After(2 * time.Second):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer slowTarget.Close()

	redirectMux := http.NewServeMux()
	redirectMux.HandleFunc("/hop0", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/hop1", http.StatusFound) })
	redirectMux.HandleFunc("/hop1", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/hop2", http.StatusFound) })
	redirectMux.HandleFunc("/hop2", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/hop3", http.StatusFound) })
	redirectMux.HandleFunc("/hop3", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/hop4", http.StatusFound) })
	redirectMux.HandleFunc("/hop4", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	redirectTarget := httptest.NewServer(redirectMux)
	defer redirectTarget.Close()

	env := newAPIRuntimeEnv(t, false)
	checkResultSchema := getMap(t, env.spec, "components", "schemas", "CheckResult")

	// (a) Timeout -> DOWN, http_code=0, 1 запит (без retry).
	code, _, body := env.req(t, http.MethodPost, "/api/v1/resources",
		`{"id":"kpi-timeout","url":"`+slowTarget.URL+`","timeout_ms":150,"warning_threshold_ms":50}`)
	if code != http.StatusCreated {
		t.Fatalf("setup timeout resource status = %d, want 201 (body=%q)", code, string(body))
	}
	code, _, body = env.req(t, http.MethodPost, "/api/v1/resources/kpi-timeout/checks", "")
	if code != http.StatusOK {
		t.Fatalf("[POS-005/BDD-003] timeout check HTTP status = %d, want 200 (body=%q)", code, string(body))
	}
	resTimeout := env.assertMatchesOpenAPISchema(t, checkResultSchema, body, "POS-005.timeout").(map[string]any)
	if resTimeout["status"] != "DOWN" || resTimeout["http_code"] != float64(0) || strings.TrimSpace(resTimeout["error"].(string)) == "" {
		t.Errorf("[POS-005/BDD-003] expected DOWN, http_code=0, non-empty error; got: %s", string(body))
	}
	if n := timeoutHits.Load(); n != 1 {
		t.Errorf("[BDD-003/REQ-F-007] expected exactly 1 GET request without retries, got %d", n)
	}

	// (b) 4 redirects (> MaxRedirects=3) -> DOWN, http_code=0, non-empty error.
	code, _, body = env.req(t, http.MethodPost, "/api/v1/resources",
		`{"id":"kpi-redir","url":"`+redirectTarget.URL+`/hop0","timeout_ms":1000,"warning_threshold_ms":400}`)
	if code != http.StatusCreated {
		t.Fatalf("setup redirect resource status = %d, want 201 (body=%q)", code, string(body))
	}
	code, _, body = env.req(t, http.MethodPost, "/api/v1/resources/kpi-redir/checks", "")
	if code != http.StatusOK {
		t.Fatalf("[BDD-003] redirect-limit check HTTP status = %d, want 200 (body=%q)", code, string(body))
	}
	resRedir := env.assertMatchesOpenAPISchema(t, checkResultSchema, body, "POS-005.redirectLimit").(map[string]any)
	if resRedir["status"] != "DOWN" || resRedir["http_code"] != float64(0) || strings.TrimSpace(resRedir["error"].(string)) == "" {
		t.Errorf("[BDD-003/REQ-F-008] expected DOWN, http_code=0, non-empty error; got: %s", string(body))
	}
}

// TC-CTR-005 (NEG-001..006, REQ-API-001..005, REQ-F-002..006, REQ-NF-006):
// Усі 6 негативних сценаріїв повертають точні коди 400/409/422/404 та ErrorResponse,
// що відповідає схемі spec/openapi.yaml без внутрішніх деталей Go, і кожен запит логується.
func TestContract_NEG001_to_NEG006_AllErrorResponsesConformToOpenAPI(t *testing.T) {
	var probeHits atomic.Int64
	probeTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probeHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer probeTarget.Close()

	existingTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer existingTarget.Close()

	env := newAPIRuntimeEnv(t, true)
	errorSchema := getMap(t, env.spec, "components", "schemas", "ErrorResponse")

	cases := []struct {
		id         string
		setupPost  string
		method     string
		path       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"NEG-001-empty-id", "", http.MethodPost, "/api/v1/resources", `{"id":"","url":"` + probeTarget.URL + `"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"NEG-002-duplicate-id", `{"id":"kpi-existing","url":"` + existingTarget.URL + `","interval_seconds":3600}`, http.MethodPost, "/api/v1/resources", `{"id":"kpi-existing","url":"` + probeTarget.URL + `"}`, http.StatusConflict, "DUPLICATE_RESOURCE_ID"},
		{"NEG-003-ftp-scheme", "", http.MethodPost, "/api/v1/resources", `{"id":"ftp-srv","url":"ftp://files.example.com/pub"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"NEG-004-timeout-zero", "", http.MethodPost, "/api/v1/resources", `{"id":"bad-timeout","url":"` + probeTarget.URL + `","timeout_ms":0}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"NEG-004-explicit-null", "", http.MethodPost, "/api/v1/resources", `{"id":"null-timeout","url":"` + probeTarget.URL + `","timeout_ms":null}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"NEG-005-threshold-ge-timeout", "", http.MethodPost, "/api/v1/resources", `{"id":"bad-thresh","url":"` + probeTarget.URL + `","timeout_ms":2000,"warning_threshold_ms":2000}`, http.StatusUnprocessableEntity, "CONFIG_ERROR"},
		{"NEG-005-default-threshold-ge-timeout", "", http.MethodPost, "/api/v1/resources", `{"id":"bad-def-thresh","url":"` + probeTarget.URL + `","timeout_ms":500}`, http.StatusUnprocessableEntity, "CONFIG_ERROR"},
		{"NEG-006-get-unknown", "", http.MethodGet, "/api/v1/resources/unknown-id", "", http.StatusNotFound, "RESOURCE_NOT_FOUND"},
		{"NEG-006-delete-unknown", "", http.MethodDelete, "/api/v1/resources/unknown-id", "", http.StatusNotFound, "RESOURCE_NOT_FOUND"},
		{"NEG-006-check-unknown", "", http.MethodPost, "/api/v1/resources/unknown-id/checks", "", http.StatusNotFound, "RESOURCE_NOT_FOUND"},
		{"NEG-006-results-unknown", "", http.MethodGet, "/api/v1/resources/unknown-id/results", "", http.StatusNotFound, "RESOURCE_NOT_FOUND"},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			if tc.setupPost != "" {
				sCode, _, sBody := env.req(t, http.MethodPost, "/api/v1/resources", tc.setupPost)
				if sCode != http.StatusCreated {
					t.Fatalf("[%s] setup POST existing resource status = %d, want 201 (body=%q)", tc.id, sCode, string(sBody))
				}
			}
			gotStatus, hdr, gotBody := env.req(t, tc.method, tc.path, tc.body)
			if gotStatus != tc.wantStatus {
				t.Fatalf("[%s] status = %d, want %d (body=%q)", tc.id, gotStatus, tc.wantStatus, string(gotBody))
			}
			if ct := hdr.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("[%s] Content-Type = %q, want application/json", tc.id, ct)
			}
			assertNoGoInternalDetails(t, gotBody, tc.id)
			errObj := env.assertMatchesOpenAPISchema(t, errorSchema, gotBody, tc.id).(map[string]any)
			if errObj["code"] != tc.wantCode {
				t.Errorf("[%s] code = %v, want %q", tc.id, errObj["code"], tc.wantCode)
			}
		})
	}

	// Fail-Fast (REQ-NF-006): жоден відхилений ресурс із probeTarget.URL не спричинив HTTP-запиту.
	time.Sleep(80 * time.Millisecond)
	if n := probeHits.Load(); n != 0 {
		t.Errorf("[REQ-NF-006] rejected API resources triggered %d HTTP probes, want 0", n)
	}

	// Системний логер зафіксував усі API-запити.
	apiRespEvents := 0
	for _, line := range strings.Split(strings.TrimSpace(env.stderr.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("[PLAN §3.3] stderr log line is not valid JSON: %q", line)
		}
		if m["component"] == logger.ComponentAPI && m["event"] == logger.EventAPIResponse {
			apiRespEvents++
		}
	}
	if apiRespEvents < len(cases)+1 {
		t.Errorf("[PLAN §3.3] api.response logged = %d, want >= %d", apiRespEvents, len(cases)+1)
	}
}
