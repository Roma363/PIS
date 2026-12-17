package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/store"
)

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

func sampleResource(id, url string) domain.Resource {
	return domain.Resource{
		ID:                 id,
		URL:                url,
		IntervalSeconds:    domain.DefaultIntervalSeconds,
		TimeoutMs:          domain.DefaultTimeoutMs,
		WarningThresholdMs: domain.DefaultWarningThresholdMs,
	}
}

func sampleResult(id, url string, status domain.AvailabilityStatus, code int, latency int64, errMsg string) domain.CheckResult {
	return domain.CheckResult{
		Timestamp: time.Now().UTC(),
		ID:        id,
		URL:       url,
		Status:    status,
		HTTPCode:  code,
		LatencyMs: latency,
		Error:     errMsg,
	}
}

// TC-STR-001 (REQ-API-001, REQ-API-002, REQ-NF-005):
// Create зберігає ресурс у пам'яті, Get повертає його копію, ізольовану від зовнішніх мутацій.
func TestMemoryStore_CreateAndGet_ReturnsCopy(t *testing.T) {
	st := store.NewMemory()
	want := domain.Resource{
		ID:                 "kpi-main",
		URL:                "https://kpi.ua",
		IntervalSeconds:    15,
		TimeoutMs:          3000,
		WarningThresholdMs: 1000,
	}

	if err := st.Create(want); err != nil {
		t.Fatalf("[REQ-API-002] Create valid resource failed: %v", err)
	}

	got, err := st.Get("kpi-main")
	if err != nil {
		t.Fatalf("[REQ-API-001] Get existing resource failed: %v", err)
	}
	if got != want {
		t.Fatalf("[REQ-API-001] Get = %+v, want %+v", got, want)
	}

	// Зовнішня мутація повернутого значення не повинна змінювати стан у сховищі.
	got.URL = "https://mutated.invalid"
	got2, err := st.Get("kpi-main")
	if err != nil {
		t.Fatalf("second Get failed: %v", err)
	}
	if got2.URL != want.URL {
		t.Fatalf("[REQ-NF-005] store state mutated via returned copy: got %q, want %q", got2.URL, want.URL)
	}
}

// TC-STR-002 (REQ-API-001, REQ-NF-005):
// Порожнє сховище повертає не-nil порожній зріз (для коректної JSON-серіалізації як []),
// а після додавання N ресурсів повертає всі N без втрат.
func TestMemoryStore_List_EmptyNonNilAndContainsAll(t *testing.T) {
	st := store.NewMemory()

	empty := st.List()
	if empty == nil {
		t.Fatalf("[REQ-API-001] List() on empty store returned nil slice, want non-nil empty []domain.Resource{}")
	}
	if len(empty) != 0 {
		t.Fatalf("[REQ-API-001] List() on empty store len = %d, want 0", len(empty))
	}

	r1 := sampleResource("svc-a", "https://a.example.com")
	r2 := sampleResource("svc-b", "https://b.example.com")
	if err := st.Create(r1); err != nil {
		t.Fatalf("Create r1: %v", err)
	}
	if err := st.Create(r2); err != nil {
		t.Fatalf("Create r2: %v", err)
	}

	items := st.List()
	if len(items) != 2 {
		t.Fatalf("[REQ-API-001] List() len = %d, want 2", len(items))
	}
	byID := map[string]domain.Resource{}
	for _, it := range items {
		byID[it.ID] = it
	}
	if byID[r1.ID] != r1 || byID[r2.ID] != r2 {
		t.Fatalf("[REQ-API-001] List() returned unexpected resources: %+v", items)
	}

	// Мутація повернутого слайсу не повинна впливати на сховище.
	items[0].URL = "https://mutated.invalid"
	after := st.List()
	for _, it := range after {
		if it.URL == "https://mutated.invalid" {
			t.Fatalf("[REQ-NF-005] mutating slice from List() corrupted store state")
		}
	}
}

// TC-STR-003 (REQ-F-003, REQ-API-002, NEG-002):
// Дублювання id повертає domain.ErrDuplicateID і не перезаписує наявний ресурс.
func TestMemoryStore_CreateDuplicateID_ReturnsErrDuplicateID(t *testing.T) {
	st := store.NewMemory()
	orig := sampleResource("kpi-main", "https://kpi.ua")
	if err := st.Create(orig); err != nil {
		t.Fatalf("first Create failed: %v", err)
	}

	dup := sampleResource("kpi-main", "https://other.example.com")
	err := st.Create(dup)
	if !errors.Is(err, domain.ErrDuplicateID) {
		t.Fatalf("[REQ-F-003/NEG-002] Create duplicate id: got err=%v, want errors.Is(err, domain.ErrDuplicateID)", err)
	}

	got, getErr := st.Get("kpi-main")
	if getErr != nil {
		t.Fatalf("Get after duplicate Create failed: %v", getErr)
	}
	if got.URL != orig.URL {
		t.Fatalf("[REQ-F-003] duplicate Create overwrote existing resource URL: got %q, want %q", got.URL, orig.URL)
	}
}

// TC-STR-004 (REQ-API-001, NEG-006):
// Get для невідомого id повертає domain.ErrNotFound.
func TestMemoryStore_GetUnknownID_ReturnsErrNotFound(t *testing.T) {
	st := store.NewMemory()
	_, err := st.Get("unknown-id")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("[REQ-API-001/NEG-006] Get unknown id: got err=%v, want errors.Is(err, domain.ErrNotFound)", err)
	}
}

// TC-STR-005 (REQ-API-003, POS-006, NEG-006):
// Delete видаляє ресурс і його LastResult; повторний Delete повертає ErrNotFound;
// повторна реєстрація того самого id після Delete не бачить старого результату.
func TestMemoryStore_Delete_RemovesResourceAndStaleResult(t *testing.T) {
	st := store.NewMemory()
	r := sampleResource("kpi-main", "https://kpi.ua")

	if err := st.Delete("unknown-id"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("[REQ-API-003/NEG-006] Delete unknown id: got err=%v, want domain.ErrNotFound", err)
	}

	if err := st.Create(r); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	st.SaveResult(sampleResult(r.ID, r.URL, domain.StatusUp, 200, 120, ""))

	if err := st.Delete(r.ID); err != nil {
		t.Fatalf("[REQ-API-003/POS-006] Delete existing resource failed: %v", err)
	}
	if err := st.Delete(r.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("[REQ-API-003/POS-006] second Delete: got err=%v, want domain.ErrNotFound", err)
	}
	if _, err := st.Get(r.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("[REQ-API-003] Get after Delete: got err=%v, want domain.ErrNotFound", err)
	}
	if _, err := st.LastResult(r.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("[REQ-API-003] LastResult after Delete: got err=%v, want domain.ErrNotFound", err)
	}

	// Повторне створення з тим самим id не повинно повертати старий LastResult.
	if err := st.Create(r); err != nil {
		t.Fatalf("re-Create after Delete failed: %v", err)
	}
	if _, err := st.LastResult(r.ID); !errors.Is(err, store.ErrResultNotFound) {
		t.Fatalf("[REQ-API-004/REQ-NF-005] stale LastResult leaked after Delete+Create: got err=%v, want store.ErrResultNotFound", err)
	}
}

// TC-STR-006 (REQ-API-004, REQ-NF-005, POS-003, docs/api_design.md §3.1):
// LastResult до першої перевірки -> ErrResultNotFound (що обгортає ErrNotFound);
// SaveResult оновлює LastResult; SaveResult для відсутнього ресурсу не створює запис-сироту.
func TestMemoryStore_SaveAndLastResult_Lifecycle(t *testing.T) {
	st := store.NewMemory()

	// Неіснуючий ресурс -> ErrNotFound (і НЕ ErrResultNotFound).
	if _, err := st.LastResult("ghost"); !errors.Is(err, domain.ErrNotFound) || errors.Is(err, store.ErrResultNotFound) {
		t.Fatalf("[REQ-API-004/NEG-006] LastResult for unknown resource: got err=%v, want domain.ErrNotFound (not ErrResultNotFound)", err)
	}

	r := sampleResource("kpi-main", "https://kpi.ua")
	if err := st.Create(r); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Існуючий ресурс до першої перевірки -> ErrResultNotFound (яка також є domain.ErrNotFound).
	_, err := st.LastResult(r.ID)
	if !errors.Is(err, domain.ErrNotFound) || !errors.Is(err, store.ErrResultNotFound) {
		t.Fatalf("[REQ-API-004/docs §3.1] LastResult before first check: got err=%v, want ErrResultNotFound wrapping domain.ErrNotFound", err)
	}

	first := sampleResult(r.ID, r.URL, domain.StatusUp, 200, 150, "")
	st.SaveResult(first)

	got1, err := st.LastResult(r.ID)
	if err != nil {
		t.Fatalf("[REQ-API-004] LastResult after first SaveResult failed: %v", err)
	}
	if got1.Status != domain.StatusUp || got1.HTTPCode != 200 || got1.LatencyMs != 150 {
		t.Fatalf("[REQ-API-004] LastResult = %+v, want %+v", got1, first)
	}

	second := sampleResult(r.ID, r.URL, domain.StatusDegraded, 200, 1200, "")
	st.SaveResult(second)

	got2, err := st.LastResult(r.ID)
	if err != nil {
		t.Fatalf("[REQ-API-004] LastResult after second SaveResult failed: %v", err)
	}
	if got2.Status != domain.StatusDegraded || got2.LatencyMs != 1200 {
		t.Fatalf("[REQ-API-004] LastResult not overwritten: got %+v, want %+v", got2, second)
	}

	// SaveResult для неіснуючого ресурсу не повинен створювати результат у пам'яті.
	st.SaveResult(sampleResult("ghost", "https://ghost.invalid", domain.StatusDown, 0, 50, "timeout"))
	if _, err := st.LastResult("ghost"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("[REQ-NF-005] SaveResult for unknown resource created orphan result: err=%v", err)
	}
}

// TC-STR-007 (PLAN §3.3, TASK-024):
// Операції store фіксуються системним логером подіями store.resource.created,
// store.result.updated, store.resource.deleted із component="store".
func TestMemoryStore_LogsStoreEvents(t *testing.T) {
	buf := &syncBuffer{}
	log, closeFn, err := logger.New(logger.Config{Stderr: buf})
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}
	defer func() { _ = closeFn() }()

	st := store.NewMemory(store.WithLogger(log))
	r := sampleResource("svc-log", "https://example.com")
	if err := st.Create(r); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	st.SaveResult(sampleResult(r.ID, r.URL, domain.StatusUp, 200, 40, ""))
	if err := st.Delete(r.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	counts := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("[PLAN §3.3] invalid JSON log line: %q", line)
		}
		if m["component"] == logger.ComponentStore {
			if ev, ok := m["event"].(string); ok {
				counts[ev]++
			}
		}
	}

	for _, ev := range []string{
		logger.EventStoreResourceCreated,
		logger.EventStoreResultUpdated,
		logger.EventStoreResourceDeleted,
	} {
		if counts[ev] != 1 {
			t.Errorf("[PLAN §3.3] expected 1 event %q with component=%q, got %d (raw logs: %q)",
				ev, logger.ComponentStore, counts[ev], buf.String())
		}
	}
}

// TC-STR-008 (REQ-NF-005, RISK-003, TASK-024):
// Конкурентний доступ із 32 горутин (Create/Get/List/SaveResult/LastResult/Delete) під go test -race.
func TestMemoryStore_ConcurrentAccess_RaceFree(t *testing.T) {
	st := store.NewMemory()

	// Попередні «стабільні» ресурси, які не видаляються, щоб читачі й писарі результатів мали сталу ціль.
	const stableCount = 8
	for i := range stableCount {
		r := sampleResource(fmt.Sprintf("stable-%d", i), fmt.Sprintf("https://stable-%d.example.com", i))
		if err := st.Create(r); err != nil {
			t.Fatalf("setup Create stable-%d: %v", i, err)
		}
	}

	const workers = 32
	const iterations = 50
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iterations)

	for w := range workers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := range iterations {
				// 1. Власний цикл Create -> Get -> SaveResult -> LastResult -> Delete
				dynID := fmt.Sprintf("w-%d-%d", w, i)
				r := sampleResource(dynID, "https://dyn.example.com/"+dynID)
				if err := st.Create(r); err != nil {
					errCh <- fmt.Errorf("Create(%s): %w", dynID, err)
					return
				}
				if got, err := st.Get(dynID); err != nil || got.ID != dynID {
					errCh <- fmt.Errorf("Get(%s): got=%+v err=%v", dynID, got, err)
					return
				}
				st.SaveResult(sampleResult(dynID, r.URL, domain.StatusUp, 200, int64(i+1), ""))
				if res, err := st.LastResult(dynID); err != nil || res.ID != dynID {
					errCh <- fmt.Errorf("LastResult(%s): res=%+v err=%v", dynID, res, err)
					return
				}
				if err := st.Delete(dynID); err != nil {
					errCh <- fmt.Errorf("Delete(%s): %w", dynID, err)
					return
				}

				// 2. Спільні читання/оновлення стабільних ресурсів і List()
				stableID := fmt.Sprintf("stable-%d", (w+i)%stableCount)
				st.SaveResult(sampleResult(stableID, "https://stable.example.com", domain.StatusUp, 200, int64(w+i), ""))
				_, _ = st.LastResult(stableID)
				_, _ = st.Get(stableID)
				list := st.List()
				if len(list) < stableCount {
					errCh <- fmt.Errorf("List() len=%d < stableCount=%d", len(list), stableCount)
					return
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("[RISK-003] concurrent store invariant failed: %v", err)
	}

	// Після завершення всіх динамічних циклів у сховищі мають залишитися рівно stableCount ресурсів.
	final := st.List()
	if len(final) != stableCount {
		t.Fatalf("[REQ-NF-005/RISK-003] final List() len = %d, want %d", len(final), stableCount)
	}
}

// ---------- Addendum ADD-001 tests (REQ-ADD-001, REQ-ADD-003, REQ-ADD-004, TASK-033) ----------

// TC-STR-ADD-001 (REQ-ADD-001, AC-ADD-001.1..4, BDD-ADD-001, BDD-ADD-004):
// ListByStatus повертає не-nil порожній слайс без збігів, фільтрує виключно за останнім статусом,
// сортує за id за зростанням, виключає pending-ресурси та негайно відображає оновлення й видалення.
func TestMemoryStore_ListByStatus_FiltersSortsAndExcludesPending(t *testing.T) {
	st := store.NewMemory()

	// Порожнє сховище -> не-nil порожній слайс (AC-ADD-001.3, BDD-ADD-004).
	empty := st.ListByStatus(domain.StatusDown)
	if empty == nil {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.3] ListByStatus on empty store returned nil slice, want non-nil empty []domain.Resource{}")
	}
	if len(empty) != 0 {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.3] ListByStatus on empty store len = %d, want 0", len(empty))
	}

	// Реєструємо ресурси в невідсортованому порядку + один pending (без CheckResult).
	for _, r := range []domain.Resource{
		sampleResource("res-up-b", "https://up-b.example.com"),
		sampleResource("res-down", "https://down.example.com"),
		sampleResource("res-up-a", "https://up-a.example.com"),
		sampleResource("res-deg", "https://deg.example.com"),
		sampleResource("res-new", "https://new.example.com"),
	} {
		if err := st.Create(r); err != nil {
			t.Fatalf("setup Create(%s): %v", r.ID, err)
		}
	}
	st.SaveResult(sampleResult("res-up-b", "https://up-b.example.com", domain.StatusUp, 200, 100, ""))
	st.SaveResult(sampleResult("res-up-a", "https://up-a.example.com", domain.StatusUp, 200, 80, ""))
	st.SaveResult(sampleResult("res-deg", "https://deg.example.com", domain.StatusDegraded, 200, 1100, ""))
	st.SaveResult(sampleResult("res-down", "https://down.example.com", domain.StatusDown, 503, 50, ""))

	// UP: рівно ["res-up-a", "res-up-b"] у детермінованому порядку за id за зростанням (AC-ADD-001.1).
	ups := st.ListByStatus(domain.StatusUp)
	if len(ups) != 2 || ups[0].ID != "res-up-a" || ups[1].ID != "res-up-b" {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.1] ListByStatus(UP) = %+v, want [res-up-a, res-up-b] sorted by id", ups)
	}
	// Ізоляція копій: мутація повернутого зрізу не змінює стан сховища.
	ups[0].URL = "https://mutated.invalid"
	if got, _ := st.Get("res-up-a"); got.URL == "https://mutated.invalid" {
		t.Fatalf("[REQ-NF-005] mutating slice from ListByStatus corrupted store state")
	}

	// DEGRADED: рівно ["res-deg"].
	degs := st.ListByStatus(domain.StatusDegraded)
	if len(degs) != 1 || degs[0].ID != "res-deg" {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.1] ListByStatus(DEGRADED) = %+v, want [res-deg]", degs)
	}

	// DOWN: рівно ["res-down"] (BDD-ADD-001).
	downs := st.ListByStatus(domain.StatusDown)
	if len(downs) != 1 || downs[0].ID != "res-down" {
		t.Fatalf("[REQ-ADD-001/BDD-ADD-001] ListByStatus(DOWN) = %+v, want [res-down]", downs)
	}

	// Pending-ресурс присутній у List(), але відсутній у всіх 3 фільтрах (AC-ADD-001.2).
	if len(st.List()) != 5 {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.2] List() len = %d, want 5 (including pending)", len(st.List()))
	}

	// Динамічна зміна статусу res-up-a (UP -> DOWN) та видалення res-down (AC-ADD-001.4).
	st.SaveResult(sampleResult("res-up-a", "https://up-a.example.com", domain.StatusDown, 0, 2000, "timeout"))
	if err := st.Delete("res-down"); err != nil {
		t.Fatalf("Delete(res-down): %v", err)
	}

	upsAfter := st.ListByStatus(domain.StatusUp)
	if len(upsAfter) != 1 || upsAfter[0].ID != "res-up-b" {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.4] ListByStatus(UP) after transition = %+v, want [res-up-b]", upsAfter)
	}
	downsAfter := st.ListByStatus(domain.StatusDown)
	if len(downsAfter) != 1 || downsAfter[0].ID != "res-up-a" {
		t.Fatalf("[REQ-ADD-001/AC-ADD-001.4] ListByStatus(DOWN) after transition+delete = %+v, want [res-up-a]", downsAfter)
	}
}

// TC-STR-ADD-002 (REQ-ADD-003, AC-ADD-003.1, AC-ADD-003.2, BDD-ADD-003, BDD-ADD-004):
// Summary повертає коректні нулі для порожнього сховища та точно оновлює лічильники
// total/up/degraded/down/pending під час Create, першої перевірки, зміни статусу й Delete.
func TestMemoryStore_Summary_EmptyMixedAndLifecycleTransitions(t *testing.T) {
	st := store.NewMemory()

	assertSummary := func(stage string, want domain.HealthSummary) {
		t.Helper()
		got := st.Summary()
		if got.Total < 0 || got.Up < 0 || got.Degraded < 0 || got.Down < 0 || got.Pending < 0 {
			t.Fatalf("[REQ-ADD-003/%s] Summary has negative counter: %+v", stage, got)
		}
		if got.Total != got.Up+got.Degraded+got.Down+got.Pending {
			t.Fatalf("[REQ-ADD-003/%s] Summary invariant broken: %+v", stage, got)
		}
		if got != want {
			t.Fatalf("[REQ-ADD-003/%s] Summary() = %+v, want %+v", stage, got, want)
		}
	}

	// 1. Порожнє сховище (AC-ADD-003.2, BDD-ADD-004).
	assertSummary("empty", domain.HealthSummary{Total: 0, Up: 0, Degraded: 0, Down: 0, Pending: 0})

	// 2. Створення 5 ресурсів -> усі 5 у pending (+1 total, +1 pending на кожен Create).
	for _, id := range []string{"r-up-1", "r-up-2", "r-deg-1", "r-down-1", "r-pend-1"} {
		if err := st.Create(sampleResource(id, "https://"+id+".example.com")); err != nil {
			t.Fatalf("Create(%s): %v", id, err)
		}
	}
	assertSummary("all-pending", domain.HealthSummary{Total: 5, Up: 0, Degraded: 0, Down: 0, Pending: 5})

	// 3. Змішаний стан BDD-ADD-003: 2 UP, 1 DEGRADED, 1 DOWN, 1 pending.
	st.SaveResult(sampleResult("r-up-1", "https://r-up-1.example.com", domain.StatusUp, 200, 100, ""))
	st.SaveResult(sampleResult("r-up-2", "https://r-up-2.example.com", domain.StatusUp, 200, 200, ""))
	st.SaveResult(sampleResult("r-deg-1", "https://r-deg-1.example.com", domain.StatusDegraded, 200, 1100, ""))
	st.SaveResult(sampleResult("r-down-1", "https://r-down-1.example.com", domain.StatusDown, 500, 50, ""))
	assertSummary("mixed-BDD-ADD-003", domain.HealthSummary{Total: 5, Up: 2, Degraded: 1, Down: 1, Pending: 1})

	// 4. Перша перевірка pending -> UP (-1 pending, +1 up) і видалення DOWN (-1 total, -1 down).
	st.SaveResult(sampleResult("r-pend-1", "https://r-pend-1.example.com", domain.StatusUp, 200, 90, ""))
	if err := st.Delete("r-down-1"); err != nil {
		t.Fatalf("Delete(r-down-1): %v", err)
	}
	assertSummary("after-pending-up-and-delete-down", domain.HealthSummary{Total: 4, Up: 3, Degraded: 1, Down: 0, Pending: 0})

	// 5. Зміна статусу UP -> DEGRADED (-1 up, +1 degraded) і видалення pending-ресурсу.
	st.SaveResult(sampleResult("r-up-2", "https://r-up-2.example.com", domain.StatusDegraded, 200, 1500, ""))
	assertSummary("after-status-change", domain.HealthSummary{Total: 4, Up: 2, Degraded: 2, Down: 0, Pending: 0})

	if err := st.Create(sampleResource("r-temp-pend", "https://temp.example.com")); err != nil {
		t.Fatalf("Create(r-temp-pend): %v", err)
	}
	assertSummary("after-temp-pending-create", domain.HealthSummary{Total: 5, Up: 2, Degraded: 2, Down: 0, Pending: 1})
	if err := st.Delete("r-temp-pend"); err != nil {
		t.Fatalf("Delete(r-temp-pend): %v", err)
	}
	assertSummary("after-temp-pending-delete", domain.HealthSummary{Total: 4, Up: 2, Degraded: 2, Down: 0, Pending: 0})
}

// TC-STR-ADD-003 (REQ-ADD-004, AC-ADD-004.1, RISK-003):
// Конкурентний стрес-тест (>= 20 горутин: Create, Delete, SaveResult, ListByStatus, Summary)
// під go test -race без data race та з атомарним інваріантом total == up + degraded + down + pending.
func TestMemoryStore_Addendum_ConcurrentSummaryAndListByStatus_RaceFree(t *testing.T) {
	st := store.NewMemory()

	const stableCount = 6
	statuses := []domain.AvailabilityStatus{domain.StatusUp, domain.StatusDegraded, domain.StatusDown}
	for i := range stableCount {
		id := fmt.Sprintf("stable-%d", i)
		if err := st.Create(sampleResource(id, "https://"+id+".example.com")); err != nil {
			t.Fatalf("setup Create(%s): %v", id, err)
		}
		st.SaveResult(sampleResult(id, "https://"+id+".example.com", statuses[i%len(statuses)], 200, 100, ""))
	}

	const writers = 12
	const readers = 12
	const iterations = 60
	var wg sync.WaitGroup
	errCh := make(chan error, (writers+readers)*4)

	for w := range writers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := range iterations {
				dynID := fmt.Sprintf("add-w-%d-%d", w, i)
				r := sampleResource(dynID, "https://dyn.example.com/"+dynID)
				if err := st.Create(r); err != nil {
					errCh <- fmt.Errorf("Create(%s): %w", dynID, err)
					return
				}
				st.SaveResult(sampleResult(dynID, r.URL, statuses[(w+i)%len(statuses)], 200, int64(i+1), ""))
				if err := st.Delete(dynID); err != nil {
					errCh <- fmt.Errorf("Delete(%s): %w", dynID, err)
					return
				}
				stableID := fmt.Sprintf("stable-%d", (w+i)%stableCount)
				st.SaveResult(sampleResult(stableID, "https://"+stableID+".example.com", statuses[(w+i+1)%len(statuses)], 200, 150, ""))
			}
		}(w)
	}

	for r := range readers {
		wg.Add(1)
		go func(r int) {
			defer wg.Done()
			for i := range iterations {
				sum := st.Summary()
				if sum.Total < stableCount || sum.Up < 0 || sum.Degraded < 0 || sum.Down < 0 || sum.Pending < 0 {
					errCh <- fmt.Errorf("[AC-ADD-004.1] invalid Summary counters: %+v", sum)
					return
				}
				if sum.Total != sum.Up+sum.Degraded+sum.Down+sum.Pending {
					errCh <- fmt.Errorf("[AC-ADD-004.1/RISK-003] non-atomic Summary invariant broken: %+v", sum)
					return
				}
				filtered := st.ListByStatus(statuses[(r+i)%len(statuses)])
				if filtered == nil {
					errCh <- fmt.Errorf("[REQ-ADD-001/AC-ADD-004.1] ListByStatus returned nil slice under concurrency")
					return
				}
				for j := 1; j < len(filtered); j++ {
					if filtered[j-1].ID >= filtered[j].ID {
						errCh <- fmt.Errorf("[REQ-ADD-001] ListByStatus not strictly sorted ascending: %q >= %q", filtered[j-1].ID, filtered[j].ID)
						return
					}
				}
			}
		}(r)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("[REQ-ADD-004/AC-ADD-004.1] %v", err)
	}

	finalSum := st.Summary()
	if finalSum.Total != stableCount || finalSum.Pending != 0 || finalSum.Total != finalSum.Up+finalSum.Degraded+finalSum.Down+finalSum.Pending {
		t.Fatalf("[REQ-ADD-004] unexpected final Summary after concurrent run: %+v", finalSum)
	}
}
