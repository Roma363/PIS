package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Roma363/gouptime-pis/internal/logger"
)

type responseRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	errorCode   ErrorCode
}

func (r *responseRecorder) WriteHeader(code int) {
	if r.wroteHeader {
		return
	}
	r.status = code
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(code)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(b)
}

type headerStateReader interface {
	headersWritten() bool
}

func (r *responseRecorder) setErrorCode(code ErrorCode) {
	r.errorCode = code
}

func (r *responseRecorder) headersWritten() bool {
	return r.wroteHeader
}

func (r *responseRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// WithLogging обгортає HTTP-обробник структурованим логуванням кожного запиту
// та відповіді (метод, шлях, status_code, duration_ms, error_code; PLAN.md §3.3).
func WithLogging(log *slog.Logger, next http.Handler) http.Handler {
	if log == nil {
		log = logger.Nop()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		logger.Event(log, slog.LevelInfo, logger.ComponentAPI, logger.EventAPIRequest,
			"method", r.Method,
			"path", r.URL.Path,
		)

		rec := &responseRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
		}
		next.ServeHTTP(rec, r)

		durationMs := time.Since(start).Milliseconds()
		lvl := slog.LevelInfo
		switch {
		case rec.status >= http.StatusInternalServerError:
			lvl = slog.LevelError
		case rec.status >= http.StatusBadRequest:
			lvl = slog.LevelWarn
		}

		args := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status_code", rec.status,
			"duration_ms", durationMs,
		}
		if id := r.PathValue("id"); id != "" {
			args = append(args, "resource_id", id)
		}
		if rec.errorCode != "" {
			args = append(args, "error_code", string(rec.errorCode))
		}
		logger.Event(log, lvl, logger.ComponentAPI, logger.EventAPIResponse, args...)
	})
}

// WithRecovery перехоплює паніки в обробниках, логує їх системним логером і
// повертає безпечну JSON-відповідь без стек-трейсів Go (REQ-API-005).
func WithRecovery(log *slog.Logger, next http.Handler) http.Handler {
	if log == nil {
		log = logger.Nop()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Event(log, slog.LevelError, logger.ComponentAPI, logger.EventAPIPanicRecovered,
					"method", r.Method,
					"path", r.URL.Path,
					"panic", fmt.Sprint(recovered),
				)
				if hs, ok := w.(headerStateReader); !ok || !hs.headersWritten() {
					writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}
