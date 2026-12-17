// Package store реалізує потокобезпечне in-memory сховище ресурсів та останніх
// результатів перевірок (REQ-F-003, REQ-NF-005, REQ-API-001..004; TASK-024/025).
//
// TDD RED stub: реальна логіка реалізується після схвалення TEST-GATE (API).
package store

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
)

// ErrResultNotFound сигналізує, що ресурс існує в пам'яті, але ще не має жодного
// завершеного результату перевірки (docs/api_design.md §3.1).
// Обгортає domain.ErrNotFound для узгодженості з 404 RESOURCE_NOT_FOUND.
var ErrResultNotFound = fmt.Errorf("%w: no check results yet", domain.ErrNotFound)

var errNotImplemented = errors.New("store: not implemented (TDD RED stub)")

// ResourceStore — контракт потокобезпечного in-memory сховища ресурсів і LastResult.
type ResourceStore interface {
	List() []domain.Resource
	Get(id string) (domain.Resource, error)
	Create(r domain.Resource) error
	Delete(id string) error
	SaveResult(res domain.CheckResult)
	LastResult(id string) (domain.CheckResult, error)
}

// Option налаштовує MemoryStore.
type Option func(*MemoryStore)

// WithLogger задає системний логер для подій store.resource.* / store.result.*.
func WithLogger(l *slog.Logger) Option {
	return func(s *MemoryStore) {
		if l != nil {
			s.log = l
		}
	}
}

// MemoryStore — in-memory реалізація ResourceStore (TDD RED stub).
type MemoryStore struct {
	log *slog.Logger
}

// NewMemory створює новий екземпляр MemoryStore.
func NewMemory(opts ...Option) *MemoryStore {
	s := &MemoryStore{log: logger.Nop()}
	for _, o := range opts {
		o(s)
	}
	return s
}

// List повертає копії всіх зареєстрованих ресурсів (TDD RED stub).
func (s *MemoryStore) List() []domain.Resource {
	return nil
}

// Get повертає ресурс за ідентифікатором (TDD RED stub).
func (s *MemoryStore) Get(id string) (domain.Resource, error) {
	return domain.Resource{}, errNotImplemented
}

// Create реєструє новий ресурс із перевіркою унікальності id (TDD RED stub).
func (s *MemoryStore) Create(r domain.Resource) error {
	return errNotImplemented
}

// Delete видаляє ресурс та його останній результат із пам'яті (TDD RED stub).
func (s *MemoryStore) Delete(id string) error {
	return errNotImplemented
}

// SaveResult оновлює останній результат перевірки ресурсу в пам'яті (TDD RED stub).
func (s *MemoryStore) SaveResult(res domain.CheckResult) {}

// LastResult повертає останній результат перевірки ресурсу (TDD RED stub).
func (s *MemoryStore) LastResult(id string) (domain.CheckResult, error) {
	return domain.CheckResult{}, errNotImplemented
}

var _ ResourceStore = (*MemoryStore)(nil)
