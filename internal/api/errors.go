// Package api реалізує HTTP REST API /api/v1 для керування ресурсами в пам'яті
// та запуску/спостереження перевірок (REQ-API-001..005, spec/openapi.yaml).
//
// TDD RED stub: реальна логіка реалізується після схвалення TEST-GATE (API).
package api

import "time"

// ErrorCode — уніфікований машинно-читаний код помилки API (spec/openapi.yaml, REQ-API-005).
type ErrorCode string

const (
	CodeConfigError         ErrorCode = "CONFIG_ERROR"
	CodeValidationError     ErrorCode = "VALIDATION_ERROR"
	CodeDuplicateResourceID ErrorCode = "DUPLICATE_RESOURCE_ID"
	CodeResourceNotFound    ErrorCode = "RESOURCE_NOT_FOUND"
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
