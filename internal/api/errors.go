// Package api реалізує HTTP REST API /api/v1 для керування ресурсами в пам'яті
// та запуску/спостереження перевірок (REQ-API-001..005, spec/openapi.yaml).
package api

import (
	"encoding/json"
	"net/http"
	"time"
)

// ErrorCode — уніфікований машинно-читаний код помилки API (spec/openapi.yaml, REQ-API-005).
type ErrorCode string

const (
	CodeConfigError         ErrorCode = "CONFIG_ERROR"
	CodeValidationError     ErrorCode = "VALIDATION_ERROR"
	CodeDuplicateResourceID ErrorCode = "DUPLICATE_RESOURCE_ID"
	CodeResourceNotFound    ErrorCode = "RESOURCE_NOT_FOUND"
	codeInternalError       ErrorCode = "INTERNAL_ERROR"
)

// ErrorDetail — опис конкретного поля та порушеного правила валідації.
type ErrorDetail struct {
	Field string `json:"field"`
	Issue string `json:"issue"`
}

// ErrorResponse — єдина стандартизована модель помилки REST API (REQ-API-005).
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
