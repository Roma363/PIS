// Package reporter записує рівно один JSON-рядок CheckResult на перевірку
// (REQ-F-013, REQ-F-014, REQ-NF-003; RISK-003, RISK-014).
package reporter

import (
	"encoding/json"
	"io"
	"os"
	"sync"

	"github.com/Roma363/gouptime-pis/internal/domain"
)

// Reporter — контракт виводу результату завершеної перевірки.
// Реалізації мають бути безпечними для конкурентного виклику з багатьох горутин.
type Reporter interface {
	Report(res domain.CheckResult) error
}

// JSONLReporter — потокобезпечний JSONL-writer, що серіалізує кожен запис
// під внутрішнім sync.Mutex (REQ-NF-003).
type JSONLReporter struct {
	mu sync.Mutex
	w  io.Writer
}

// NewJSONL створює JSONLReporter, що записує рядки JSONL у не-nil потік w.
// Повернутий екземпляр безпечний для конкурентного виклику Report із багатьох горутин.
func NewJSONL(w io.Writer) *JSONLReporter {
	return &JSONLReporter{w: w}
}

// NewStdout створює JSONLReporter, що пише в os.Stdout (єдиний споживач stdout сервісу,
// REQ-F-013, REQ-NF-003).
func NewStdout() *JSONLReporter {
	return NewJSONL(os.Stdout)
}

// Report нормалізує res.Timestamp до UTC (RFC3339 із суфіксом "Z", REQ-F-014),
// серіалізує res як один 7-польний JSON-рядок із завершальним '\n' і записує його
// під sync.Mutex, запобігаючи перемішуванню байтів між горутинами.
// Повертає помилку серіалізації або запису базового io.Writer.
func (r *JSONLReporter) Report(res domain.CheckResult) error {
	res.Timestamp = res.Timestamp.UTC()
	payload, err := json.Marshal(res)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.w.Write(payload)
	return err
}

var _ Reporter = (*JSONLReporter)(nil)
