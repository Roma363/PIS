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

// Reporter — контракт виводу результату перевірки.
type Reporter interface {
	Report(res domain.CheckResult) error
}

// JSONLReporter — потокобезпечний JSONL-writer.
type JSONLReporter struct {
	mu sync.Mutex
	w  io.Writer
}

// NewJSONL створює репортер, що пише у w.
func NewJSONL(w io.Writer) *JSONLReporter {
	return &JSONLReporter{w: w}
}

// NewStdout створює репортер, що пише в os.Stdout (єдиний споживач stdout сервісу).
func NewStdout() *JSONLReporter {
	return NewJSONL(os.Stdout)
}

// Report серіалізує res як один JSON-рядок (7 полів, timestamp у RFC3339 UTC "Z")
// і записує його атомарно щодо інших викликів Report.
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
