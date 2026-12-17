// Package config завантажує та валідує локальний config.json
// (REQ-F-001..006, REQ-NF-006). Валідація завершується до створення будь-яких
// робочих перевірок (Fail-Fast, RISK-004, RISK-013).
package config

import (
	"github.com/Roma363/gouptime-pis/internal/domain"
)

// DefaultPath — шлях до конфігурації за замовчуванням (REQ-F-001).
const DefaultPath = "config.json"

// LoadFile читає config.json з локального диску, застосовує дефолти та
// виконує Fail-Fast валідацію. Будь-яка помилка має задовольняти
// errors.Is(err, domain.ErrConfig).
//
// TDD RED stub: реалізація після HUMAN TEST-GATE (TASK-004/TASK-006).
func LoadFile(path string) ([]domain.Resource, error) {
	_ = path
	return nil, domain.ErrNotImplemented
}

// Parse розбирає вміст config.json (строгий парсинг: missing vs null vs unknown),
// застосовує дефолти (REQ-F-005) та валідує (REQ-F-002..006).
//
// TDD RED stub: реалізація після HUMAN TEST-GATE (TASK-004/TASK-006).
func Parse(data []byte) ([]domain.Resource, error) {
	_ = data
	return nil, domain.ErrNotImplemented
}
