// Package api реалізує HTTP REST API /api/v1 (OpenAPI v1.1.0, spec/openapi.yaml)
// для керування ресурсами в пам'яті, запуску синхронних перевірок, фільтрації за
// статусом та отримання агрегованого зрізу /api/v1/summary
// (REQ-API-001..005, REQ-ADD-001..004).
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Roma363/gouptime-pis/internal/config"
	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/store"
)

// ErrorCode — уніфікований машинно-читаний код помилки REST API (spec/openapi.yaml, REQ-API-005).
type ErrorCode string

// Публічні коди помилок REST API, синхронізовані зі схемою ErrorCode у spec/openapi.yaml.
const (
	// CodeConfigError відповідає HTTP 422 при порушенні доменного інваріанта warning_threshold_ms >= timeout_ms.
	CodeConfigError ErrorCode = "CONFIG_ERROR"
	// CodeValidationError відповідає HTTP 400 при помилках синтаксису, обов'язкових полів, URL або query-параметрів.
	CodeValidationError ErrorCode = "VALIDATION_ERROR"
	// CodeDuplicateResourceID відповідає HTTP 409 при спробі створити ресурс із вже наявним id.
	CodeDuplicateResourceID ErrorCode = "DUPLICATE_RESOURCE_ID"
	// CodeResourceNotFound відповідає HTTP 404 при відсутності ресурсу або відсутності результатів перевірки.
	CodeResourceNotFound ErrorCode = "RESOURCE_NOT_FOUND"
	codeInternalError    ErrorCode = "INTERNAL_ERROR"
)

// ErrorDetail описує конкретне поле запиту або query-параметр та порушене правило валідації.
type ErrorDetail struct {
	Field string `json:"field"`
	Issue string `json:"issue"`
}

// ErrorResponse — єдина стандартизована плоска JSON-модель помилки REST API
// (REQ-API-005): обов'язкові поля верхнього рівня timestamp (RFC3339 UTC), code,
// message та опційний масив details, без стек-трейсів Go чи внутрішніх назв пакетів.
type ErrorResponse struct {
	Timestamp time.Time     `json:"timestamp"`
	Code      ErrorCode     `json:"code"`
	Message   string        `json:"message"`
	Details   []ErrorDetail `json:"details,omitempty"`
}

type errorCodeRecorder interface {
	setErrorCode(code ErrorCode)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, code ErrorCode, message string, details ...ErrorDetail) {
	if rec, ok := w.(errorCodeRecorder); ok {
		rec.setErrorCode(code)
	}
	resp := ErrorResponse{
		Timestamp: time.Now().UTC(),
		Code:      code,
		Message:   message,
		Details:   details,
	}
	data, err := json.Marshal(resp)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"timestamp":"` + time.Now().UTC().Format(time.RFC3339) + `","code":"INTERNAL_ERROR","message":"Internal server error"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// mapConfigError відображає помилку парсингу/валідації конфігурації на HTTP-статус,
// машинно-читаний код помилки та масив деталей (400 VALIDATION_ERROR або 422 CONFIG_ERROR).
func mapConfigError(err error) (int, ErrorCode, string, []ErrorDetail) {
	status := http.StatusBadRequest
	code := CodeValidationError
	msg := "Invalid resource configuration parameters"
	var details []ErrorDetail

	var ce *config.ConfigError
	if errors.As(err, &ce) {
		if ce.Invariant {
			status = http.StatusUnprocessableEntity
			code = CodeConfigError
			msg = "Invalid threshold boundaries in resource configuration"
		}
		if ce.Field != "" {
			details = append(details, ErrorDetail{
				Field: ce.Field,
				Issue: ce.Reason,
			})
		} else if ce.Reason != "" {
			msg = ce.Reason
		}
	}
	return status, code, msg, details
}

func (s *server) writeValidationError(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	code ErrorCode,
	msg string,
	logExtra []any,
	details ...ErrorDetail,
) {
	attrs := make([]any, 0, 6+len(logExtra))
	attrs = append(attrs,
		"method", r.Method,
		"path", r.URL.Path,
		"error_code", string(code),
	)
	attrs = append(attrs, logExtra...)
	logger.Event(s.log, slog.LevelWarn, logger.ComponentAPI, logger.EventAPIValidationFailed, attrs...)
	writeError(w, status, code, msg, details...)
}

func (s *server) writeStoreError(w http.ResponseWriter, r *http.Request, id string, err error) {
	switch {
	case errors.Is(err, domain.ErrDuplicateID):
		s.writeValidationError(
			w,
			r,
			http.StatusConflict,
			CodeDuplicateResourceID,
			fmt.Sprintf("Resource with id '%s' already exists", id),
			[]any{"resource_id", id},
			ErrorDetail{Field: "id", Issue: "resource identifier must be unique (REQ-F-003)"},
		)
	case errors.Is(err, store.ErrResultNotFound):
		writeError(
			w,
			http.StatusNotFound,
			CodeResourceNotFound,
			fmt.Sprintf("No check results recorded yet for resource '%s'", id),
			ErrorDetail{Field: "id", Issue: "no completed check result exists yet for this resource"},
		)
	case errors.Is(err, domain.ErrNotFound):
		writeError(
			w,
			http.StatusNotFound,
			CodeResourceNotFound,
			fmt.Sprintf("Resource with id '%s' was not found in memory", id),
			ErrorDetail{Field: "id", Issue: "no active resource matches the provided identifier"},
		)
	default:
		writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
	}
}
