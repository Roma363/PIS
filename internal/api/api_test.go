package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/api"
	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/reporter"
	"github.com/Roma363/gouptime-pis/internal/store"
)

// ---------- test doubles (ізолюють тестування internal/api від internal/store) ----------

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

type fakeStore struct {
	mu        sync.RWMutex
	resources map[string]domain.Resource
	results   map[string]domain.CheckResult
	panicOn   string // якщо задано назву операції — викликає panic для тесту recovery
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		resources: make(map[string]domain.Resource),
		results:   make(map[string]domain.CheckResult),
	}
}

func (f *fakeStore) List() []domain.Resource {
	if f.panicOn == "List" {
		panic("simulated internal panic in fakeStore.List with secret=mutex_state")
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]domain.Resource, 0, len(f.resources))
	for _, r := range f.resources {
		out = append(out, r)
	}
	return out
}

func (f *fakeStore) Get(id string) (domain.Resource, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	r, ok := f.resources[id]
	if !ok {
		return domain.Resource{}, domain.ErrNotFound
	}
	return r, nil
}

func (f *fakeStore) Create(r domain.Resource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.resources[r.ID]; exists {
		return domain.ErrDuplicateID
	}
	f.resources[r.ID] = r
	return nil
}

func (f *fakeStore) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.resources[id]; !exists {
		return domain.ErrNotFound
	}
	delete(f.resources, id)
	delete(f.results, id)
	return nil
}

func (f *fakeStore) SaveResult(res domain.CheckResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.resources[res.ID]; !exists {
		return
	}
	f.results[res.ID] = res
}

func (f *fakeStore) LastResult(id string) (domain.CheckResult, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if _, exists := f.resources[id]; !exists {
		return domain.CheckResult{}, domain.ErrNotFound
	}
	res, ok := f.results[id]
	if !ok {
		return domain.CheckResult{}, store.ErrResultNotFound
	}
	return res, nil
}

type spyScheduler struct {
	mu      sync.Mutex
	added   []domain.Resource
	removed []string
}

func (s *spyScheduler) AddResource(r domain.Resource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.added = append(s.added, r)
}

func (s *spyScheduler) RemoveResource(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed = append(s.removed, id)
}

func (s *spyScheduler) addedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.added)
}

func (s *spyScheduler) removedIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]string, len(s.removed))
	copy(cp, s.removed)
	return cp
}

type fakeProber struct {
	mu     sync.Mutex
	calls  int
	result func(ctx context.Context, r domain.Resource) domain.CheckResult
}

func (f *fakeProber) Check(ctx context.Context, r domain.Resource) domain.CheckResult {
	f.mu.Lock()
	f.calls++
	fn := f.result
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, r)
	}
	return domain.CheckResult{
		Timestamp: time.Now().UTC(),
		ID:        r.ID,
		URL:       r.URL,
		Status:    domain.StatusUp,
		HTTPCode:  200,
		LatencyMs: 650,
		Error:     "",
	}
}

type testEnv struct {
	store   *fakeStore
	sched   *spyScheduler
	prober  *fakeProber
	stdout  *syncBuffer
	logBuf  *syncBuffer
	log     *slog.Logger
	handler http.Handler
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	st := newFakeStore()
	sc := &spyScheduler{}
	pr := &fakeProber{}
	stdout := &syncBuffer{}
	logBuf := &syncBuffer{}
	log, closeFn, err := logger.New(logger.Config{Stderr: logBuf, Level: slog.LevelDebug})
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}
	t.Cleanup(func() { _ = closeFn() })

	h := api.NewHandler(st, sc, pr, reporter.NewJSONL(stdout), log)
	return &testEnv{
		store:   st,
		sched:   sc,
		prober:  pr,
		stdout:  stdout,
		logBuf:  logBuf,
		log:     log,
		handler: h,
	}
}

func (e *testEnv) do(method, target, body string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

var forbiddenLeakMarkers = []string{
	"goroutine ",
	"runtime.",
	".go:",
	"sync.Mutex",
	"sync.RWMutex",
	"internal/",
	"panic:",
	"stack trace",
}

func assertNoInternalLeak(t *testing.T, body string) {
	t.Helper()
	lower := strings.ToLower(body)
	for _, marker := range forbiddenLeakMarkers {
		if strings.Contains(body, marker) || strings.Contains(lower, strings.ToLower(marker)) {
			t.Errorf("[REQ-API-005] response leaked internal implementation marker %q in body: %s", marker, body)
		}
	}
}

func assertErrorResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode api.ErrorCode, wantDetailField string) api.ErrorResponse {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("[REQ-API-005] status = %d, want %d; body = %q", rec.Code, wantStatus, rec.Body.String())
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Errorf("[REQ-API-005] Content-Type = %q, want application/json", ct)
	}
	raw := rec.Body.String()
	assertNoInternalLeak(t, raw)

	// Перевірка наявності тільки дозволених ключів ErrorResponse (additionalProperties: false).
	var rawMap map[string]any
	if err := json.Unmarshal([]byte(raw), &rawMap); err != nil {
		t.Fatalf("[REQ-API-005] error body is not valid JSON: %v (body=%q)", err, raw)
	}
	allowed := map[string]bool{"timestamp": true, "code": true, "message": true, "details": true}
	for k := range rawMap {
		if !allowed[k] {
			t.Errorf("[REQ-API-005] unexpected extra field %q in ErrorResponse: %s", k, raw)
		}
	}
	tsStr, _ := rawMap["timestamp"].(string)
	if !strings.HasSuffix(tsStr, "Z") {
		t.Errorf("[REQ-API-005] ErrorResponse.timestamp %q must be UTC RFC3339 ending with 'Z'", tsStr)
	}
	if _, err := time.Parse(time.RFC3339Nano, tsStr); err != nil {
		t.Errorf("[REQ-API-005] ErrorResponse.timestamp %q is not RFC3339: %v", tsStr, err)
	}

	var er api.ErrorResponse
	if err := json.Unmarshal([]byte(raw), &er); err != nil {
		t.Fatalf("unmarshal ErrorResponse: %v", err)
	}
	if er.Code != wantCode {
		t.Errorf("[REQ-API-005] ErrorResponse.code = %q, want %q (body=%s)", er.Code, wantCode, raw)
	}
	if strings.TrimSpace(er.Message) == "" {
		t.Errorf("[REQ-API-005] ErrorResponse.message must be non-empty")
	}
	if wantDetailField != "" {
		found := false
		for _, d := range er.Details {
			if d.Field == wantDetailField && strings.TrimSpace(d.Issue) != "" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("[REQ-API-005] ErrorResponse.details expected entry for field %q with non-empty issue, got %+v", wantDetailField, er.Details)
		}
	}
	return er
}

func parseLogLines(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for i, line := range strings.Split(strings.TrimSpace(raw), "\n") {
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

// ---------- Positive scenarios (POS-001..006, BDD-001) ----------

// TC-API-001 (POS-001, REQ-API-002, REQ-F-005):
// POST /api/v1/resources з мінімальним тілом -> 201 Created, дефолти 10/2000/800,
// збережено у store, повідомлено scheduler.AddResource.
func TestCreateResource_POS001_MinimalAppliesDefaultsAndNotifiesScheduler(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(http.MethodPost, "/api/v1/resources", `{"id":"kpi-main","url":"https://kpi.ua"}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("[POS-001/REQ-API-002] status = %d, want 201; body = %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var got domain.Resource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal Resource: %v (body=%q)", err, rec.Body.String())
	}
	want := domain.Resource{
		ID:                 "kpi-main",
		URL:                "https://kpi.ua",
		IntervalSeconds:    10,
		TimeoutMs:          2000,
		WarningThresholdMs: 800,
	}
	if got != want {
		t.Fatalf("[POS-001/REQ-F-005] created resource = %+v, want %+v", got, want)
	}
	if _, err := env.store.Get("kpi-main"); err != nil {
		t.Errorf("[REQ-API-002] resource not persisted in in-memory store: %v", err)
	}
	if env.sched.addedCount() != 1 {
		t.Errorf("[REQ-API-002] scheduler.AddResource calls = %d, want 1", env.sched.addedCount())
	}
}

// TC-API-002 (REQ-API-002, REQ-F-005):
// POST /api/v1/resources із повною кастомною конфігурацією зберігає точні значення.
func TestCreateResource_FullCustomConfig(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(http.MethodPost, "/api/v1/resources",
		`{"id":"github-status","url":"https://www.githubstatus.com","interval_seconds":15,"timeout_ms":3000,"warning_threshold_ms":1000}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("[REQ-API-002] status = %d, want 201; body = %q", rec.Code, rec.Body.String())
	}
	var got domain.Resource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal Resource: %v", err)
	}
	want := domain.Resource{
		ID:                 "github-status",
		URL:                "https://www.githubstatus.com",
		IntervalSeconds:    15,
		TimeoutMs:          3000,
		WarningThresholdMs: 1000,
	}
	if got != want {
		t.Fatalf("[REQ-API-002] created resource = %+v, want %+v", got, want)
	}
}

// TC-API-003 (POS-002, REQ-API-001):
// GET /api/v1/resources повертає [] (НЕ null!) для порожнього store і повний масив після реєстрації.
func TestListResources_POS002_EmptyIsArrayNotNull_AndReturnsAll(t *testing.T) {
	env := newTestEnv(t)

	recEmpty := env.do(http.MethodGet, "/api/v1/resources", "")
	if recEmpty.Code != http.StatusOK {
		t.Fatalf("[POS-002/REQ-API-001] empty list status = %d, want 200; body = %q", recEmpty.Code, recEmpty.Body.String())
	}
	if trimmed := strings.TrimSpace(recEmpty.Body.String()); trimmed != "[]" {
		t.Fatalf("[POS-002/REQ-API-001] empty list body = %q, want JSON array \"[]\" (not null)", trimmed)
	}

	_ = env.store.Create(domain.Resource{ID: "kpi-main", URL: "https://kpi.ua", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800})
	_ = env.store.Create(domain.Resource{ID: "github-status", URL: "https://www.githubstatus.com", IntervalSeconds: 15, TimeoutMs: 3000, WarningThresholdMs: 1000})

	recList := env.do(http.MethodGet, "/api/v1/resources", "")
	if recList.Code != http.StatusOK {
		t.Fatalf("[POS-002] list status = %d, want 200; body = %q", recList.Code, recList.Body.String())
	}
	var items []domain.Resource
	if err := json.Unmarshal(recList.Body.Bytes(), &items); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("[POS-002] list len = %d, want 2", len(items))
	}
}

// TC-API-004 (POS-002, REQ-API-001):
// GET /api/v1/resources/{id} повертає 200 OK із 5 полями Resource.
func TestGetResourceByID_POS002_ReturnsResource(t *testing.T) {
	env := newTestEnv(t)
	want := domain.Resource{ID: "kpi-main", URL: "https://kpi.ua", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800}
	_ = env.store.Create(want)

	rec := env.do(http.MethodGet, "/api/v1/resources/kpi-main", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("[POS-002/REQ-API-001] status = %d, want 200; body = %q", rec.Code, rec.Body.String())
	}
	var got domain.Resource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal Resource: %v", err)
	}
	if got != want {
		t.Fatalf("[POS-002] got = %+v, want %+v", got, want)
	}
}

// TC-API-005 (POS-006, REQ-API-003):
// DELETE /api/v1/resources/{id} -> 204 No Content (порожнє тіло), зупиняє воркер у scheduler,
// повторний DELETE або GET -> 404 RESOURCE_NOT_FOUND.
func TestDeleteResource_POS006_RemovesFromStoreAndScheduler(t *testing.T) {
	env := newTestEnv(t)
	_ = env.store.Create(domain.Resource{ID: "kpi-main", URL: "https://kpi.ua", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800})

	rec := env.do(http.MethodDelete, "/api/v1/resources/kpi-main", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("[POS-006/REQ-API-003] status = %d, want 204; body = %q", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("[POS-006/REQ-API-003] 204 response must have empty body, got %q", rec.Body.String())
	}
	removed := env.sched.removedIDs()
	if len(removed) != 1 || removed[0] != "kpi-main" {
		t.Errorf("[POS-006/REQ-API-003] scheduler.RemoveResource calls = %v, want [kpi-main]", removed)
	}

	// Повторний DELETE -> 404 RESOURCE_NOT_FOUND.
	rec2 := env.do(http.MethodDelete, "/api/v1/resources/kpi-main", "")
	assertErrorResponse(t, rec2, http.StatusNotFound, api.CodeResourceNotFound, "")

	// GET після видалення -> 404 RESOURCE_NOT_FOUND.
	recGet := env.do(http.MethodGet, "/api/v1/resources/kpi-main", "")
	assertErrorResponse(t, recGet, http.StatusNotFound, api.CodeResourceNotFound, "")
}

// TC-API-006 (POS-003, BDD-001, REQ-API-004, REQ-F-013, REQ-F-014, docs/api_design.md §3.1):
// POST /api/v1/resources/{id}/checks виконує синхронну перевірку, повертає 200 CheckResult (7 полів, UTC),
// оновлює LastResult (читається через GET .../results) і записує рівно 1 JSONL-рядок у stdout.
func TestRunCheck_POS003_UpdatesLastResultAndWritesSingleJSONLLine(t *testing.T) {
	env := newTestEnv(t)
	_ = env.store.Create(domain.Resource{ID: "kpi-main", URL: "https://kpi.ua", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800})
	env.prober.result = func(_ context.Context, r domain.Resource) domain.CheckResult {
		return domain.CheckResult{
			Timestamp: time.Date(2026, 10, 31, 19, 5, 0, 0, time.UTC),
			ID:        r.ID,
			URL:       r.URL,
			Status:    domain.StatusUp,
			HTTPCode:  200,
			LatencyMs: 650,
			Error:     "",
		}
	}

	rec := env.do(http.MethodPost, "/api/v1/resources/kpi-main/checks", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("[POS-003/REQ-API-004] status = %d, want 200; body = %q", rec.Code, rec.Body.String())
	}

	var rawMap map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rawMap); err != nil {
		t.Fatalf("unmarshal CheckResult map: %v", err)
	}
	if len(rawMap) != 7 {
		t.Errorf("[REQ-F-013] CheckResult has %d keys, want exactly 7: %s", len(rawMap), rec.Body.String())
	}
	tsStr, _ := rawMap["timestamp"].(string)
	if !strings.HasSuffix(tsStr, "Z") {
		t.Errorf("[REQ-F-014] CheckResult.timestamp %q must end with 'Z'", tsStr)
	}

	var got domain.CheckResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal CheckResult: %v", err)
	}
	if got.ID != "kpi-main" || got.Status != domain.StatusUp || got.HTTPCode != 200 || got.LatencyMs != 650 || got.Error != "" {
		t.Fatalf("[POS-003/BDD-001] unexpected CheckResult: %+v", got)
	}

	// 1. LastResult оновлено й доступно через GET /api/v1/resources/kpi-main/results.
	recRes := env.do(http.MethodGet, "/api/v1/resources/kpi-main/results", "")
	if recRes.Code != http.StatusOK {
		t.Fatalf("[POS-003/REQ-API-004] GET .../results status = %d, want 200; body = %q", recRes.Code, recRes.Body.String())
	}
	var last domain.CheckResult
	if err := json.Unmarshal(recRes.Body.Bytes(), &last); err != nil {
		t.Fatalf("unmarshal LastResult: %v", err)
	}
	if last.Status != got.Status || last.HTTPCode != got.HTTPCode || last.LatencyMs != got.LatencyMs || !last.Timestamp.Equal(got.Timestamp) {
		t.Fatalf("[REQ-API-004] GET .../results = %+v, want match %+v", last, got)
	}

	// 2. У stdout (reporter) записано рівно 1 валідний JSONL-рядок із 7 полями.
	lines := strings.Split(strings.TrimRight(env.stdout.String(), "\n"), "\n")
	if len(lines) != 1 || lines[0] == "" {
		t.Fatalf("[REQ-F-013/docs §3.1] expected exactly 1 JSONL line in stdout, got %d: %q", len(lines), env.stdout.String())
	}
	var jsonlMap map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &jsonlMap); err != nil {
		t.Fatalf("[REQ-F-013] stdout line is not valid JSON: %v (%q)", err, lines[0])
	}
	if len(jsonlMap) != 7 || jsonlMap["id"] != "kpi-main" || jsonlMap["status"] != "UP" {
		t.Errorf("[REQ-F-013] unexpected stdout JSONL record: %s", lines[0])
	}
}

// TC-API-007 (REQ-API-004, REQ-API-005, docs/api_design.md §3.1):
// GET /api/v1/resources/{id}/results до першої перевірки -> 404 RESOURCE_NOT_FOUND
// із інформативним message.
func TestGetLastResult_BeforeFirstCheck_Returns404ResourceNotFound(t *testing.T) {
	env := newTestEnv(t)
	_ = env.store.Create(domain.Resource{ID: "kpi-main", URL: "https://kpi.ua", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800})

	rec := env.do(http.MethodGet, "/api/v1/resources/kpi-main/results", "")
	assertErrorResponse(t, rec, http.StatusNotFound, api.CodeResourceNotFound, "")
}

// ---------- Negative scenarios (NEG-001..006) ----------

// TC-API-008 (NEG-001, REQ-F-002, REQ-API-002, REQ-API-005, REQ-NF-006):
// Порожні або відсутні id/url, битий JSON або невідомі поля -> 400 VALIDATION_ERROR;
// scheduler.AddResource НЕ викликається (Fail-Fast).
func TestCreateResource_NEG001_EmptyOrMissingIDOrURL_Returns400(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantField string
	}{
		{"empty id", `{"id":"","url":"https://kpi.ua"}`, "id"},
		{"whitespace id", `{"id":"   ","url":"https://kpi.ua"}`, "id"},
		{"missing id", `{"url":"https://kpi.ua"}`, "id"},
		{"empty url", `{"id":"kpi-main","url":""}`, "url"},
		{"missing url", `{"id":"kpi-main"}`, "url"},
		{"unknown field", `{"id":"kpi-main","url":"https://kpi.ua","retries":3}`, "retries"},
		{"malformed json", `{"id":"kpi-main",`, ""},
		{"empty body", ``, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.do(http.MethodPost, "/api/v1/resources", tc.body)
			assertErrorResponse(t, rec, http.StatusBadRequest, api.CodeValidationError, tc.wantField)
			if env.sched.addedCount() != 0 {
				t.Errorf("[REQ-NF-006] scheduler.AddResource must not be called on invalid payload")
			}
		})
	}
}

// TC-API-009 (NEG-002, REQ-F-003, REQ-API-002, REQ-API-005):
// Дублікат id -> 409 Conflict, DUPLICATE_RESOURCE_ID.
func TestCreateResource_NEG002_DuplicateID_Returns409(t *testing.T) {
	env := newTestEnv(t)
	_ = env.store.Create(domain.Resource{ID: "kpi-main", URL: "https://kpi.ua", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800})

	rec := env.do(http.MethodPost, "/api/v1/resources", `{"id":"kpi-main","url":"https://kpi.ua"}`)
	assertErrorResponse(t, rec, http.StatusConflict, api.CodeDuplicateResourceID, "id")
	if env.sched.addedCount() != 0 {
		t.Errorf("[REQ-F-003] scheduler.AddResource must not be called on duplicate id")
	}
}

// TC-API-010 (NEG-003, REQ-F-004, REQ-API-002, REQ-API-005):
// Непідтримувана схема URL (ftp://, file://) або порожній хост -> 400 VALIDATION_ERROR.
func TestCreateResource_NEG003_InvalidURLSchemeOrHost_Returns400(t *testing.T) {
	cases := []struct {
		name string
		url  string
	}{
		{"ftp scheme", "ftp://files.example.com/pub"},
		{"file scheme", "file:///etc/hosts"},
		{"missing host", "https:///only-path"},
		{"no scheme", "kpi.ua"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.do(http.MethodPost, "/api/v1/resources", `{"id":"bad-url","url":"`+tc.url+`"}`)
			assertErrorResponse(t, rec, http.StatusBadRequest, api.CodeValidationError, "url")
		})
	}
}

// TC-API-011 (NEG-004, REQ-F-006, REQ-API-002, REQ-API-005, RISK-013):
// Явний null, числа <= 0 або нецілий тип -> 400 VALIDATION_ERROR.
func TestCreateResource_NEG004_NullOrNonPositiveNumbers_Returns400(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantField string
	}{
		{"timeout_ms zero", `{"id":"r1","url":"https://kpi.ua","timeout_ms":0}`, "timeout_ms"},
		{"warning_threshold_ms negative", `{"id":"r1","url":"https://kpi.ua","warning_threshold_ms":-5}`, "warning_threshold_ms"},
		{"interval_seconds zero", `{"id":"r1","url":"https://kpi.ua","interval_seconds":0}`, "interval_seconds"},
		{"timeout_ms explicit null", `{"id":"r1","url":"https://kpi.ua","timeout_ms":null}`, "timeout_ms"},
		{"interval_seconds explicit null", `{"id":"r1","url":"https://kpi.ua","interval_seconds":null}`, "interval_seconds"},
		{"warning_threshold_ms explicit null", `{"id":"r1","url":"https://kpi.ua","warning_threshold_ms":null}`, "warning_threshold_ms"},
		{"timeout_ms wrong type string", `{"id":"r1","url":"https://kpi.ua","timeout_ms":"2000"}`, "timeout_ms"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.do(http.MethodPost, "/api/v1/resources", tc.body)
			assertErrorResponse(t, rec, http.StatusBadRequest, api.CodeValidationError, tc.wantField)
		})
	}
}

// TC-API-012 (NEG-005, REQ-F-006, REQ-API-002, REQ-API-005, RISK-001):
// Порушення доменного інваріанта warning_threshold_ms >= timeout_ms (у т.ч. через дефолт 800)
// -> 422 Unprocessable Entity, CONFIG_ERROR.
func TestCreateResource_NEG005_ThresholdInvariant_Returns422(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"equal explicit", `{"id":"eq","url":"https://kpi.ua","timeout_ms":2000,"warning_threshold_ms":2000}`},
		{"greater explicit", `{"id":"gt","url":"https://kpi.ua","timeout_ms":2000,"warning_threshold_ms":2500}`},
		{"default warning 800 > timeout 500", `{"id":"def-gt","url":"https://kpi.ua","timeout_ms":500}`},
		{"default warning 800 == timeout 800", `{"id":"def-eq","url":"https://kpi.ua","timeout_ms":800}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.do(http.MethodPost, "/api/v1/resources", tc.body)
			assertErrorResponse(t, rec, http.StatusUnprocessableEntity, api.CodeConfigError, "warning_threshold_ms")
			if env.sched.addedCount() != 0 {
				t.Errorf("[REQ-NF-006] scheduler.AddResource must not be called on 422 CONFIG_ERROR")
			}
		})
	}
}

// TC-API-013 (NEG-006, REQ-API-001, REQ-API-003, REQ-API-004, REQ-API-005):
// Невідомий {id} на всіх 4 операціях (/resources/{id} GET/DELETE, /checks POST, /results GET)
// -> 404 Not Found, RESOURCE_NOT_FOUND.
func TestUnknownResourceID_NEG006_AllFourOperationsReturn404(t *testing.T) {
	ops := []struct {
		name   string
		method string
		path   string
	}{
		{"getResourceById", http.MethodGet, "/api/v1/resources/unknown-id"},
		{"deleteResource", http.MethodDelete, "/api/v1/resources/unknown-id"},
		{"runResourceCheck", http.MethodPost, "/api/v1/resources/unknown-id/checks"},
		{"getResourceLastResult", http.MethodGet, "/api/v1/resources/unknown-id/results"},
	}

	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.do(op.method, op.path, "")
			assertErrorResponse(t, rec, http.StatusNotFound, api.CodeResourceNotFound, "")
		})
	}
}

// TC-API-014 (REQ-API-001, REQ-API-005, spec/openapi.yaml listResources 400):
// GET /api/v1/resources з непідтримуваними query-параметрами -> 400 VALIDATION_ERROR.
func TestListResources_InvalidQueryParams_Returns400(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(http.MethodGet, "/api/v1/resources?unknown_param=1", "")
	assertErrorResponse(t, rec, http.StatusBadRequest, api.CodeValidationError, "")
}

// ---------- Middleware: Logging & Panic Recovery ----------

// TC-API-015 (PLAN §3.3, REQ-API-005, TASK-026):
// Кожен HTTP-запит і кожна помилка (2xx та 4xx) фіксуються системним логером у JSON-форматі
// (component="api", event="api.request"/"api.response", status_code, duration_ms, error_code для 4xx)
// і жоден системний лог не потрапляє в stdout JSONL-репортера.
func TestMiddleware_LogsEveryRequestAndError(t *testing.T) {
	env := newTestEnv(t)

	// 1. 201 Created
	rec201 := env.do(http.MethodPost, "/api/v1/resources", `{"id":"svc-1","url":"https://kpi.ua"}`)
	if rec201.Code != http.StatusCreated {
		t.Fatalf("precondition POST 201 failed: status=%d body=%q", rec201.Code, rec201.Body.String())
	}
	// 2. 400 VALIDATION_ERROR
	rec400 := env.do(http.MethodPost, "/api/v1/resources", `{"id":"","url":"https://kpi.ua"}`)
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("precondition POST 400 failed: status=%d", rec400.Code)
	}
	// 3. 409 DUPLICATE_RESOURCE_ID
	rec409 := env.do(http.MethodPost, "/api/v1/resources", `{"id":"svc-1","url":"https://kpi.ua"}`)
	if rec409.Code != http.StatusConflict {
		t.Fatalf("precondition POST 409 failed: status=%d", rec409.Code)
	}
	// 4. 422 CONFIG_ERROR
	rec422 := env.do(http.MethodPost, "/api/v1/resources", `{"id":"svc-2","url":"https://kpi.ua","timeout_ms":500}`)
	if rec422.Code != http.StatusUnprocessableEntity {
		t.Fatalf("precondition POST 422 failed: status=%d", rec422.Code)
	}
	// 5. 404 RESOURCE_NOT_FOUND
	rec404 := env.do(http.MethodGet, "/api/v1/resources/missing", "")
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("precondition GET 404 failed: status=%d", rec404.Code)
	}

	records := parseLogLines(t, env.logBuf.String())
	if len(records) == 0 {
		t.Fatalf("[PLAN §3.3] system logger recorded 0 events for 5 HTTP requests")
	}

	var reqCount, respCount, validationCount int
	seenStatus := map[int]bool{}
	seenErrorCodes := map[string]bool{}
	for _, rec := range records {
		if rec["component"] != logger.ComponentAPI {
			continue
		}
		ev, _ := rec["event"].(string)
		switch ev {
		case logger.EventAPIRequest:
			reqCount++
		case logger.EventAPIResponse:
			respCount++
			if sc, ok := rec["status_code"].(float64); ok {
				seenStatus[int(sc)] = true
			}
			if _, ok := rec["duration_ms"]; !ok {
				t.Errorf("[PLAN §3.3] api.response log missing duration_ms: %v", rec)
			}
			if ec, ok := rec["error_code"].(string); ok && ec != "" {
				seenErrorCodes[ec] = true
			}
		case logger.EventAPIValidationFailed:
			validationCount++
			if ec, ok := rec["error_code"].(string); ok && ec != "" {
				seenErrorCodes[ec] = true
			}
		}
	}

	if reqCount < 5 {
		t.Errorf("[PLAN §3.3] api.request events = %d, want >= 5", reqCount)
	}
	if respCount < 5 {
		t.Errorf("[PLAN §3.3] api.response events = %d, want >= 5", respCount)
	}
	for _, st := range []int{201, 400, 404, 409, 422} {
		if !seenStatus[st] {
			t.Errorf("[PLAN §3.3] expected api.response log with status_code=%d, got statuses=%v", st, seenStatus)
		}
	}
	if validationCount == 0 {
		t.Errorf("[PLAN §3.3] expected at least 1 api.validation.failed log event for 4xx validation errors")
	}
	for _, code := range []string{"VALIDATION_ERROR", "DUPLICATE_RESOURCE_ID", "CONFIG_ERROR", "RESOURCE_NOT_FOUND"} {
		if !seenErrorCodes[code] {
			t.Errorf("[PLAN §3.3] expected error_code=%q in API logs, got %v", code, seenErrorCodes)
		}
	}

	// stdout (JSONL-репортер) має бути порожнім (жодного витоку API-логів у stdout).
	if env.stdout.String() != "" {
		t.Errorf("[REQ-F-013/REQ-NF-003] API logs leaked into stdout reporter: %q", env.stdout.String())
	}
}

// TC-API-016 (REQ-API-005, PLAN §3.2/§3.3, TASK-027):
// WithRecovery перехоплює паніку в обробнику, повертає 500 JSON без стек-трейсів Go
// та записує подію рівня ERROR у системний логер.
func TestMiddleware_RecoveryPreventsPanicCrashAndStackLeak(t *testing.T) {
	logBuf := &syncBuffer{}
	log, closeFn, err := logger.New(logger.Config{Stderr: logBuf, Level: slog.LevelDebug})
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}
	defer func() { _ = closeFn() }()

	panicking := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("secret internal sync.Mutex failure")
	})
	wrapped := api.WithRecovery(log, panicking)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/resources", nil)

	// Захист на час RED-фази: неперехоплена паніка має давати чистий FAIL, а не краш усього процесу go test.
	recoveredInTest := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				recoveredInTest = true
			}
		}()
		wrapped.ServeHTTP(rec, req)
	}()

	if recoveredInTest {
		t.Fatalf("[REQ-API-005] WithRecovery did not catch panic from handler")
	}
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("[REQ-API-005] panic response status = %d, want 500; body = %q", rec.Code, rec.Body.String())
	}
	raw := rec.Body.String()
	assertNoInternalLeak(t, raw)
	if strings.Contains(raw, "secret internal") {
		t.Errorf("[REQ-API-005] panic message leaked into HTTP response body: %q", raw)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("[REQ-API-005] panic recovery body must be valid JSON: %v (body=%q)", err, raw)
	}
	if _, ok := parsed["timestamp"]; !ok {
		t.Errorf("[REQ-API-005] panic recovery JSON missing timestamp: %s", raw)
	}
	if _, ok := parsed["message"]; !ok {
		t.Errorf("[REQ-API-005] panic recovery JSON missing message: %s", raw)
	}

	records := parseLogLines(t, logBuf.String())
	foundErrorLog := false
	for _, r := range records {
		if r["component"] == logger.ComponentAPI && r["level"] == "ERROR" {
			foundErrorLog = true
			break
		}
	}
	if !foundErrorLog {
		t.Errorf("[PLAN §3.3] expected ERROR log entry with component=%q on panic recovery, got: %q", logger.ComponentAPI, logBuf.String())
	}
}

// TC-API-017 (PLAN §3.3, TASK-026):
// Прямий юніт-тест middleware WithLogging: фіксує api.request і api.response (method, path, status_code, duration_ms)
// як для успішних (200), так і для помилкових (404) відповідей.
func TestWithLogging_LogsMethodPathStatusAndDuration(t *testing.T) {
	logBuf := &syncBuffer{}
	log, closeFn, err := logger.New(logger.Config{Stderr: logBuf, Level: slog.LevelDebug})
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}
	defer func() { _ = closeFn() }()

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	wrapped := api.WithLogging(log, inner)

	for _, p := range []string{"/api/v1/resources", "/missing"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		wrapped.ServeHTTP(rec, req)
	}

	records := parseLogLines(t, logBuf.String())
	var reqCount, respCount int
	statuses := map[int]bool{}
	for _, r := range records {
		if r["component"] != logger.ComponentAPI {
			continue
		}
		switch r["event"] {
		case logger.EventAPIRequest:
			reqCount++
		case logger.EventAPIResponse:
			respCount++
			if sc, ok := r["status_code"].(float64); ok {
				statuses[int(sc)] = true
			}
			if _, ok := r["duration_ms"]; !ok {
				t.Errorf("[PLAN §3.3] api.response missing duration_ms: %v", r)
			}
		}
	}
	if reqCount != 2 || respCount != 2 {
		t.Fatalf("[PLAN §3.3] WithLogging recorded api.request=%d api.response=%d, want 2 and 2 (raw=%q)", reqCount, respCount, logBuf.String())
	}
	if !statuses[http.StatusOK] || !statuses[http.StatusNotFound] {
		t.Errorf("[PLAN §3.3] WithLogging statuses=%v, want both 200 and 404", statuses)
	}
}
