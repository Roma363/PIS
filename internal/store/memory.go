// Package store реалізує потокобезпечне in-memory сховище ресурсів, останніх
// результатів перевірок, фільтрації за статусом та агрегованої статистики
// HealthSummary (REQ-F-003, REQ-NF-005, REQ-API-001..004, REQ-ADD-001,
// REQ-ADD-003, REQ-ADD-004). Стан не зберігається на диск.
package store

import (
	"cmp"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
)

// ErrResultNotFound сигналізує, що ресурс існує в пам'яті, але ще не має жодного
// завершеного результату перевірки (docs/api_design.md §3.1).
// Обгортає domain.ErrNotFound для узгодженості з 404 RESOURCE_NOT_FOUND.
var ErrResultNotFound = fmt.Errorf("%w: no check results yet", domain.ErrNotFound)

// ResourceStore — контракт потокобезпечного in-memory сховища ресурсів,
// останніх результатів перевірок (LastResult), фільтрації ListByStatus
// та агрегованого зрізу Summary.
type ResourceStore interface {
	List() []domain.Resource
	ListByStatus(status domain.AvailabilityStatus) []domain.Resource
	Summary() domain.HealthSummary
	Get(id string) (domain.Resource, error)
	Create(r domain.Resource) error
	Delete(id string) error
	SaveResult(res domain.CheckResult)
	LastResult(id string) (domain.CheckResult, error)
}

// Option налаштовує параметри MemoryStore при створенні через NewMemory.
type Option func(*MemoryStore)

// WithLogger задає системний логер для подій store.resource.created,
// store.resource.deleted і store.result.updated. Якщо l == nil, опція
// ігнорується та використовується logger.Nop().
func WithLogger(l *slog.Logger) Option {
	return func(s *MemoryStore) {
		if l != nil {
			s.log = l
		}
	}
}

// MemoryStore — потокобезпечна in-memory реалізація ResourceStore поверх
// sync.RWMutex без збереження стану на диск (REQ-NF-005). Усі методи повертають
// копії значень, ізолюючи внутрішній стан від зовнішніх змін.
type MemoryStore struct {
	mu        sync.RWMutex
	resources map[string]domain.Resource
	results   map[string]domain.CheckResult
	log       *slog.Logger
}

// NewMemory створює порожній потокобезпечний MemoryStore із logger.Nop() за
// замовчуванням та застосовує передані опції opts.
func NewMemory(opts ...Option) *MemoryStore {
	s := &MemoryStore{
		resources: make(map[string]domain.Resource),
		results:   make(map[string]domain.CheckResult),
		log:       logger.Nop(),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// List повертає відсортовані копії всіх зареєстрованих ресурсів (не-nil слайс).
func (s *MemoryStore) List() []domain.Resource {
	return s.collect(func(string) bool { return true })
}

// collect повертає відсортовані за id копії ресурсів, для яких keep(id) == true,
// виконуючи вибірку під єдиним RLock (не-nil слайс).
func (s *MemoryStore) collect(keep func(id string) bool) []domain.Resource {
	s.mu.RLock()
	out := make([]domain.Resource, 0, len(s.resources))
	for id, r := range s.resources {
		if keep(id) {
			out = append(out, r)
		}
	}
	s.mu.RUnlock()

	slices.SortFunc(out, func(a, b domain.Resource) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// Get повертає копію ресурсу за ідентифікатором або domain.ErrNotFound.
func (s *MemoryStore) Get(id string) (domain.Resource, error) {
	s.mu.RLock()
	r, ok := s.resources[id]
	s.mu.RUnlock()
	if !ok {
		return domain.Resource{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return r, nil
}

// Create реєструє новий ресурс із перевіркою унікальності id (REQ-F-003).
func (s *MemoryStore) Create(r domain.Resource) error {
	s.mu.Lock()
	if _, exists := s.resources[r.ID]; exists {
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", domain.ErrDuplicateID, r.ID)
	}
	s.resources[r.ID] = r
	s.mu.Unlock()

	logger.Event(s.log, slog.LevelInfo, logger.ComponentStore, logger.EventStoreResourceCreated,
		"id", r.ID,
		"url", r.URL,
		"interval_seconds", r.IntervalSeconds,
		"timeout_ms", r.TimeoutMs,
		"warning_threshold_ms", r.WarningThresholdMs,
	)
	return nil
}

// Delete видаляє ресурс та його останній результат із пам'яті (REQ-API-003, REQ-NF-005).
func (s *MemoryStore) Delete(id string) error {
	s.mu.Lock()
	if _, exists := s.resources[id]; !exists {
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	delete(s.resources, id)
	delete(s.results, id)
	s.mu.Unlock()

	logger.Event(s.log, slog.LevelInfo, logger.ComponentStore, logger.EventStoreResourceDeleted,
		"id", id,
	)
	return nil
}

// SaveResult оновлює останній результат перевірки для наявного в пам'яті ресурсу.
// Якщо ресурс уже видалено або не зареєстровано, запис-сирота не створюється.
func (s *MemoryStore) SaveResult(res domain.CheckResult) {
	res.Timestamp = res.Timestamp.UTC()

	s.mu.Lock()
	if _, exists := s.resources[res.ID]; !exists {
		s.mu.Unlock()
		return
	}
	s.results[res.ID] = res
	s.mu.Unlock()

	logger.Event(s.log, slog.LevelInfo, logger.ComponentStore, logger.EventStoreResultUpdated,
		"id", res.ID,
		"status", string(res.Status),
		"http_code", res.HTTPCode,
		"latency_ms", res.LatencyMs,
	)
}

// LastResult повертає останній результат перевірки ресурсу.
// Повертає domain.ErrNotFound, якщо ресурсу немає, або ErrResultNotFound, якщо
// ресурс існує, але ще не має жодного завершеного результату.
func (s *MemoryStore) LastResult(id string) (domain.CheckResult, error) {
	s.mu.RLock()
	if _, exists := s.resources[id]; !exists {
		s.mu.RUnlock()
		return domain.CheckResult{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	res, ok := s.results[id]
	s.mu.RUnlock()
	if !ok {
		return domain.CheckResult{}, fmt.Errorf("%w: %s", ErrResultNotFound, id)
	}
	return res, nil
}

// ListByStatus повертає відсортовані за id копії ресурсів із вказаним останнім статусом
// (REQ-ADD-001, REQ-ADD-004). Ресурси без результату (pending) не повертаються.
// Ітерація виконується під єдиним RLock; результат — завжди не-nil слайс.
func (s *MemoryStore) ListByStatus(status domain.AvailabilityStatus) []domain.Resource {
	// keep викликається під RLock усередині collect, тому читання s.results безпечне.
	return s.collect(func(id string) bool {
		last, ok := s.results[id]
		return ok && last.Status == status
	})
}

// Summary повертає атомарний in-memory зріз станів активних ресурсів (REQ-ADD-003, REQ-ADD-004)
// під єдиним RLock; інваріант Total == Up + Degraded + Down + Pending.
func (s *MemoryStore) Summary() domain.HealthSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sum := domain.HealthSummary{Total: len(s.resources)}
	for id := range s.resources {
		last, ok := s.results[id]
		if !ok {
			sum.Pending++
			continue
		}
		switch last.Status {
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

var _ ResourceStore = (*MemoryStore)(nil)
