package api_test

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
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
	slices.SortFunc(out, func(a, b domain.Resource) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

func (f *fakeStore) ListByStatus(status domain.AvailabilityStatus) []domain.Resource {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]domain.Resource, 0)
	for id, r := range f.resources {
		if res, ok := f.results[id]; ok && res.Status == status {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.Resource) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

func (f *fakeStore) Summary() domain.HealthSummary {
	f.mu.RLock()
	defer f.mu.RUnlock()
	sum := domain.HealthSummary{Total: len(f.resources)}
	for id := range f.resources {
		res, ok := f.results[id]
		if !ok {
			sum.Pending++
			continue
		}
		switch res.Status {
		case domain.StatusUp:
			sum.Up++
		case domain.StatusDegraded:
			sum.Degraded++
		case domain.StatusDown:
			sum.Down++
		default:
			sum.Pending++
		}
	}
	return sum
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

func (f *fakeProber) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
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

// ---------- Addendum ADD-001 tests (REQ-ADD-001..004, POS-ADD-001..003, NEG-ADD-001..002, BDD-ADD-001..004) ----------

func seedAddendumResources(env *testEnv) {
	now := time.Date(2026, 12, 17, 22, 0, 0, 0, time.UTC)
	resources := []domain.Resource{
		{ID: "res-up-b", URL: "https://up-b.example.com", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800},
		{ID: "res-down", URL: "https://down.example.com", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800},
		{ID: "res-up-a", URL: "https://up-a.example.com", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800},
		{ID: "res-deg", URL: "https://deg.example.com", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800},
		{ID: "res-new", URL: "https://new.example.com", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800},
	}
	for _, r := range resources {
		_ = env.store.Create(r)
	}
	env.store.SaveResult(domain.CheckResult{Timestamp: now, ID: "res-up-b", URL: "https://up-b.example.com", Status: domain.StatusUp, HTTPCode: 200, LatencyMs: 120})
	env.store.SaveResult(domain.CheckResult{Timestamp: now, ID: "res-up-a", URL: "https://up-a.example.com", Status: domain.StatusUp, HTTPCode: 200, LatencyMs: 90})
	env.store.SaveResult(domain.CheckResult{Timestamp: now, ID: "res-deg", URL: "https://deg.example.com", Status: domain.StatusDegraded, HTTPCode: 200, LatencyMs: 1200})
	env.store.SaveResult(domain.CheckResult{Timestamp: now, ID: "res-down", URL: "https://down.example.com", Status: domain.StatusDown, HTTPCode: 503, LatencyMs: 40})
}

// TC-API-ADD-001 (REQ-ADD-001, AC-ADD-001.1, AC-ADD-001.2, AC-ADD-001.4, AC-ADD-003.3, POS-ADD-001, BDD-ADD-001):
// GET /api/v1/resources?status=UP|DEGRADED|DOWN повертає відсортовані ресурси відповідного статусу
// без pending, зберігає зворотну сумісність без параметра, відображає динамічні зміни та не викликає Prober/Reporter.
func TestListResources_POS_ADD001_FilterByStatusSortsAndExcludesPending(t *testing.T) {
	env := newTestEnv(t)
	seedAddendumResources(env)

	assertIDs := func(target string, wantIDs []string) {
		t.Helper()
		rec := env.do(http.MethodGet, target, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("[REQ-ADD-001] GET %s status = %d, want 200; body = %q", target, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("[REQ-ADD-001] GET %s Content-Type = %q, want application/json", target, ct)
		}
		var items []domain.Resource
		if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
			t.Fatalf("[REQ-ADD-001] GET %s invalid JSON: %v (body=%q)", target, err, rec.Body.String())
		}
		gotIDs := make([]string, len(items))
		for i, it := range items {
			gotIDs[i] = it.ID
		}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("[REQ-ADD-001] GET %s returned IDs %v, want %v", target, gotIDs, wantIDs)
		}
	}

	// UP (sorted ascending), DEGRADED, DOWN (BDD-ADD-001), та без фільтра (включно з res-new).
	assertIDs("/api/v1/resources?status=UP", []string{"res-up-a", "res-up-b"})
	assertIDs("/api/v1/resources?status=DEGRADED", []string{"res-deg"})
	assertIDs("/api/v1/resources?status=DOWN", []string{"res-down"})
	assertIDs("/api/v1/resources", []string{"res-deg", "res-down", "res-new", "res-up-a", "res-up-b"})

	// Динамічне оновлення статусу (UP -> DOWN) та видалення ресурсу (AC-ADD-001.4).
	env.store.SaveResult(domain.CheckResult{
		Timestamp: time.Now().UTC(),
		ID:        "res-up-a",
		URL:       "https://up-a.example.com",
		Status:    domain.StatusDown,
		HTTPCode:  0,
		LatencyMs: 2000,
		Error:     "timeout",
	})
	_ = env.store.Delete("res-down")
	assertIDs("/api/v1/resources?status=UP", []string{"res-up-b"})
	assertIDs("/api/v1/resources?status=DOWN", []string{"res-up-a"})

	// Read-only інваріант (AC-ADD-003.3): 0 викликів Prober.Check, 0 байтів у stdout.
	if env.prober.callCount() != 0 {
		t.Errorf("[AC-ADD-003.3] GET /api/v1/resources?status=... triggered %d probe calls, want 0", env.prober.callCount())
	}
	if env.stdout.String() != "" {
		t.Errorf("[AC-ADD-003.3] GET /api/v1/resources?status=... wrote to stdout: %q", env.stdout.String())
	}
}

// TC-API-ADD-002 (REQ-ADD-001, AC-ADD-001.3, POS-ADD-003, BDD-ADD-004):
// За відсутності збігів (порожній store або немає ресурсів із запитаним статусом)
// GET /api/v1/resources?status=... повертає 200 OK і JSON-масив [] (не null).
func TestListResources_POS_ADD003_EmptyFilteredResultIsArrayNotNull(t *testing.T) {
	env := newTestEnv(t)

	recEmpty := env.do(http.MethodGet, "/api/v1/resources?status=DOWN", "")
	if recEmpty.Code != http.StatusOK {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.3] empty store filtered status = %d, want 200; body = %q", recEmpty.Code, recEmpty.Body.String())
	}
	if trimmed := strings.TrimSpace(recEmpty.Body.String()); trimmed != "[]" {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.3] empty store filtered body = %q, want \"[]\"", trimmed)
	}

	_ = env.store.Create(domain.Resource{ID: "only-up", URL: "https://up.example.com", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800})
	env.store.SaveResult(domain.CheckResult{Timestamp: time.Now().UTC(), ID: "only-up", URL: "https://up.example.com", Status: domain.StatusUp, HTTPCode: 200, LatencyMs: 50})

	recNoMatch := env.do(http.MethodGet, "/api/v1/resources?status=DEGRADED", "")
	if recNoMatch.Code != http.StatusOK {
		t.Fatalf("[REQ-ADD-001/BDD-ADD-004] no-match filtered status = %d, want 200; body = %q", recNoMatch.Code, recNoMatch.Body.String())
	}
	if trimmed := strings.TrimSpace(recNoMatch.Body.String()); trimmed != "[]" {
		t.Fatalf("[REQ-ADD-001/BDD-ADD-004] no-match filtered body = %q, want \"[]\"", trimmed)
	}
}

// TC-API-ADD-003 (REQ-ADD-002, REQ-API-005, AC-ADD-002.1, NEG-ADD-001, BDD-ADD-002):
// Сувора валідація query-параметрів GET /api/v1/resources: порожній, неправильний регістр,
// PENDING, невідоме значення, кома, дублікат ключа status, зайвий невідомий параметр -> 400 VALIDATION_ERROR.
func TestListResources_NEG_ADD001_InvalidStatusAndExtraQueryParams_Returns400(t *testing.T) {
	cases := []struct {
		name               string
		target             string
		wantDetailField    string
		forbidStatusUnsup  bool
		forbidStatusDetail bool
	}{
		{"empty status", "/api/v1/resources?status=", "status", true, false},
		{"lowercase status", "/api/v1/resources?status=up", "status", true, false},
		{"mixed case status", "/api/v1/resources?status=Up", "status", true, false},
		{"pending status rejected", "/api/v1/resources?status=PENDING", "status", true, false},
		{"unknown status value", "/api/v1/resources?status=UNKNOWN", "status", true, false},
		{"comma separated values", "/api/v1/resources?status=UP,DOWN", "status", true, false},
		{"duplicate status key", "/api/v1/resources?status=UP&status=DOWN", "status", true, false},
		{"valid status with extra unknown param", "/api/v1/resources?status=UP&foo=bar", "foo", false, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.do(http.MethodGet, tc.target, "")
			er := assertErrorResponse(t, rec, http.StatusBadRequest, api.CodeValidationError, tc.wantDetailField)

			for _, d := range er.Details {
				if tc.forbidStatusUnsup && d.Field == "status" && strings.Contains(strings.ToLower(d.Issue), "unsupported") {
					t.Errorf("[REQ-ADD-002/NEG-ADD-001] %s: status is a supported filter param in ADD-001 and must report invalid/duplicate value, not %q", tc.target, d.Issue)
				}
				if tc.forbidStatusDetail && d.Field == "status" {
					t.Errorf("[REQ-ADD-002/NEG-ADD-001] %s: valid status=UP must not be reported as invalid/unsupported alongside unknown param foo; got details=%+v", tc.target, er.Details)
				}
			}
		})
	}
}

// TC-API-ADD-004 (REQ-ADD-003, AC-ADD-003.1..3, POS-ADD-002, POS-ADD-003, BDD-ADD-003, BDD-ADD-004):
// GET /api/v1/summary повертає 200 OK із рівно 5 цілими полями HealthSummary (total/up/degraded/down/pending),
// коректно працює для порожнього й змішаного стану, оновлюється після перевірок/видалень і не викликає Prober/Reporter.
func TestGetHealthSummary_POS_ADD002_POS_ADD003_EmptyMixedAndDynamic(t *testing.T) {
	env := newTestEnv(t)

	getSummary := func(stage string) domain.HealthSummary {
		t.Helper()
		rec := env.do(http.MethodGet, "/api/v1/summary", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("[REQ-ADD-003/%s] GET /api/v1/summary status = %d, want 200; body = %q", stage, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("[REQ-ADD-003/%s] Content-Type = %q, want application/json", stage, ct)
		}

		// Рівно 5 обов'язкових полів (additionalProperties: false, AC-ADD-003.1).
		var rawMap map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &rawMap); err != nil {
			t.Fatalf("[REQ-ADD-003/%s] invalid JSON: %v (body=%q)", stage, err, rec.Body.String())
		}
		if len(rawMap) != 5 {
			t.Errorf("[REQ-ADD-003/%s] HealthSummary has %d fields, want exactly 5: %s", stage, len(rawMap), rec.Body.String())
		}
		for _, k := range []string{"total", "up", "degraded", "down", "pending"} {
			if _, ok := rawMap[k]; !ok {
				t.Errorf("[REQ-ADD-003/%s] HealthSummary missing required field %q: %s", stage, k, rec.Body.String())
			}
		}

		var got domain.HealthSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("[REQ-ADD-003/%s] unmarshal HealthSummary: %v", stage, err)
		}
		if got.Total != got.Up+got.Degraded+got.Down+got.Pending {
			t.Errorf("[REQ-ADD-003/%s] invariant total == up+degraded+down+pending violated: %+v", stage, got)
		}
		return got
	}

	// 1. Порожнє сховище (POS-ADD-003, BDD-ADD-004).
	if got := getSummary("empty"); got != (domain.HealthSummary{Total: 0, Up: 0, Degraded: 0, Down: 0, Pending: 0}) {
		t.Fatalf("[AC-ADD-003.2/BDD-ADD-004] empty summary = %+v, want all zeros", got)
	}

	// 2. Змішаний стан: 2 UP, 1 DEGRADED, 1 DOWN, 1 pending (POS-ADD-002, BDD-ADD-003).
	seedAddendumResources(env)
	if got := getSummary("mixed"); got != (domain.HealthSummary{Total: 5, Up: 2, Degraded: 1, Down: 1, Pending: 1}) {
		t.Fatalf("[AC-ADD-003.1/BDD-ADD-003] mixed summary = %+v, want {5 2 1 1 1}", got)
	}
	if env.prober.callCount() != 0 {
		t.Errorf("[AC-ADD-003.3] GET /api/v1/summary triggered %d probe calls, want 0", env.prober.callCount())
	}
	if env.stdout.String() != "" {
		t.Errorf("[AC-ADD-003.3] GET /api/v1/summary wrote to stdout: %q", env.stdout.String())
	}

	// 3. Динамічне оновлення BDD-ADD-003: синхронна перевірка pending (UP) + видалення DOWN.
	recChk := env.do(http.MethodPost, "/api/v1/resources/res-new/checks", "")
	if recChk.Code != http.StatusOK {
		t.Fatalf("precondition POST checks status = %d, want 200", recChk.Code)
	}
	recDel := env.do(http.MethodDelete, "/api/v1/resources/res-down", "")
	if recDel.Code != http.StatusNoContent {
		t.Fatalf("precondition DELETE status = %d, want 204", recDel.Code)
	}

	probesBefore := env.prober.callCount()
	stdoutBefore := env.stdout.String()
	if got := getSummary("after-check-and-delete"); got != (domain.HealthSummary{Total: 4, Up: 3, Degraded: 1, Down: 0, Pending: 0}) {
		t.Fatalf("[AC-ADD-003.2/BDD-ADD-003] updated summary = %+v, want {4 3 1 0 0}", got)
	}
	if env.prober.callCount() != probesBefore {
		t.Errorf("[AC-ADD-003.3] GET /api/v1/summary triggered extra probe calls: %d -> %d", probesBefore, env.prober.callCount())
	}
	if env.stdout.String() != stdoutBefore {
		t.Errorf("[AC-ADD-003.3] GET /api/v1/summary appended to stdout")
	}
}

// TC-API-ADD-005 (REQ-ADD-002, REQ-API-005, AC-ADD-002.2, NEG-ADD-002, BDD-ADD-002):
// Будь-які query-параметри для GET /api/v1/summary відхиляються з 400 VALIDATION_ERROR.
func TestGetHealthSummary_NEG_ADD002_QueryParamsRejectedWith400(t *testing.T) {
	cases := []struct {
		name            string
		target          string
		wantDetailField string
	}{
		{"status param", "/api/v1/summary?status=UP", "status"},
		{"arbitrary param", "/api/v1/summary?foo=1", "foo"},
		{"empty key query", "/api/v1/summary?=", ""},
		{"multiple params", "/api/v1/summary?a=1&b=2", "a"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.do(http.MethodGet, tc.target, "")
			er := assertErrorResponse(t, rec, http.StatusBadRequest, api.CodeValidationError, tc.wantDetailField)
			if len(er.Details) == 0 {
				t.Errorf("[REQ-ADD-002/AC-ADD-002.2] %s: expected non-empty details in ErrorResponse", tc.target)
			}
		})
	}
}

// TC-API-ADD-006 (REQ-ADD-004, AC-ADD-004.2, AC-ADD-003.3, BDD-ADD-002):
// Кожен запит GET /api/v1/resources?status=... та GET /api/v1/summary записує
// структуровані JSON-події api.request, api.response (та api.validation.failed рівня WARN при 400)
// у системний логер без жодного запису в stdout.
func TestAddendum_StructuredLoggingAndStdoutIsolation(t *testing.T) {
	env := newTestEnv(t)
	seedAddendumResources(env)

	recResOK := env.do(http.MethodGet, "/api/v1/resources?status=UP", "")
	if recResOK.Code != http.StatusOK {
		t.Fatalf("[AC-ADD-004.2] precondition GET /api/v1/resources?status=UP status = %d, want 200", recResOK.Code)
	}
	recResBad := env.do(http.MethodGet, "/api/v1/resources?status=PENDING", "")
	if recResBad.Code != http.StatusBadRequest {
		t.Fatalf("[AC-ADD-004.2] precondition GET /api/v1/resources?status=PENDING status = %d, want 400", recResBad.Code)
	}
	recSumOK := env.do(http.MethodGet, "/api/v1/summary", "")
	if recSumOK.Code != http.StatusOK {
		t.Fatalf("[AC-ADD-004.2] precondition GET /api/v1/summary status = %d, want 200", recSumOK.Code)
	}
	recSumBad := env.do(http.MethodGet, "/api/v1/summary?foo=1", "")
	if recSumBad.Code != http.StatusBadRequest {
		t.Fatalf("[AC-ADD-004.2] precondition GET /api/v1/summary?foo=1 status = %d, want 400", recSumBad.Code)
	}

	records := parseLogLines(t, env.logBuf.String())
	var (
		reqByPath            = map[string]int{}
		respByPathAndStatus  = map[string]int{}
		warnValidationByPath = map[string]int{}
	)
	for _, rec := range records {
		if rec["component"] != logger.ComponentAPI {
			continue
		}
		path, _ := rec["path"].(string)
		ev, _ := rec["event"].(string)
		switch ev {
		case logger.EventAPIRequest:
			reqByPath[path]++
		case logger.EventAPIResponse:
			if sc, ok := rec["status_code"].(float64); ok {
				key := path + ":" + http.StatusText(int(sc))
				respByPathAndStatus[key]++
			}
			if _, ok := rec["duration_ms"]; !ok {
				t.Errorf("[AC-ADD-004.2] api.response missing duration_ms: %v", rec)
			}
		case logger.EventAPIValidationFailed:
			if rec["level"] == "WARN" && rec["error_code"] == string(api.CodeValidationError) {
				warnValidationByPath[path]++
			}
		}
	}

	if reqByPath["/api/v1/resources"] < 2 || reqByPath["/api/v1/summary"] < 2 {
		t.Errorf("[AC-ADD-004.2] api.request counts = %v, want >=2 for /api/v1/resources and /api/v1/summary", reqByPath)
	}
	for _, key := range []string{
		"/api/v1/resources:OK",
		"/api/v1/resources:Bad Request",
		"/api/v1/summary:OK",
		"/api/v1/summary:Bad Request",
	} {
		if respByPathAndStatus[key] < 1 {
			t.Errorf("[AC-ADD-004.2] missing api.response log for %q; got %v", key, respByPathAndStatus)
		}
	}
	if warnValidationByPath["/api/v1/resources"] < 1 || warnValidationByPath["/api/v1/summary"] < 1 {
		t.Errorf("[AC-ADD-004.2/BDD-ADD-002] expected WARN api.validation.failed for both paths, got %v", warnValidationByPath)
	}
	if env.stdout.String() != "" {
		t.Errorf("[AC-ADD-004.2/AC-ADD-003.3] addendum read-only requests polluted stdout: %q", env.stdout.String())
	}
}
