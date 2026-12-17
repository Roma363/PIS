package api

import (
	"log/slog"
	"net/http"
)

// WithLogging обгортає HTTP-обробник структурованим логуванням кожного запиту
// та відповіді (PLAN.md §3.3).
//
// TDD RED stub: не виконує реального логування.
func WithLogging(log *slog.Logger, next http.Handler) http.Handler {
	return next
}

// WithRecovery перехоплює паніки в обробниках, логує їх системним логером і
// повертає безпечну JSON-відповідь без стек-трейсів Go (REQ-API-005).
//
// TDD RED stub: не перехоплює паніки.
func WithRecovery(log *slog.Logger, next http.Handler) http.Handler {
	return next
}
