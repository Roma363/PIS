package config

import (
	"fmt"

	"github.com/Roma363/gouptime-pis/internal/domain"
)

// ConfigError — структурована помилка конфігурації (глосарій SRS: ConfigError).
//
// Index — індекс ресурсу в масиві resources (-1 для помилок рівня файлу/документа);
// Field — JSON-назва поля, що порушує інваріант ("" для помилок рівня файлу/документа);
// Reason — людиночитаний опис порушення.
type ConfigError struct {
	Index  int
	Field  string
	Reason string
}

// Error реалізує інтерфейс error.
func (e *ConfigError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("config error: %s", e.Reason)
	}
	return fmt.Sprintf("config error: resources[%d].%s: %s", e.Index, e.Field, e.Reason)
}

// Unwrap дозволяє errors.Is(err, domain.ErrConfig).
func (e *ConfigError) Unwrap() error { return domain.ErrConfig }
