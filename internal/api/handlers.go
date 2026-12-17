package api

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"

	"github.com/Roma363/gouptime-pis/internal/config"
	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/store"
)

const maxRequestBodyBytes = 1 << 20 // 1 MiB

// handleListResources реалізує GET /api/v1/resources (REQ-API-001, POS-002).
func (s *server) handleListResources(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		q := r.URL.Query()
		keys := make([]string, 0, len(q))
		for k := range q {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		details := make([]ErrorDetail, 0, len(keys))
		for _, k := range keys {
			details = append(details, ErrorDetail{
				Field: k,
				Issue: "unsupported query parameter",
			})
		}
		if len(details) == 0 {
			details = append(details, ErrorDetail{
				Field: "query",
				Issue: "unsupported query parameters",
			})
		}

		logger.Event(s.log, slog.LevelWarn, logger.ComponentAPI, logger.EventAPIValidationFailed,
			"method", r.Method,
			"path", r.URL.Path,
			"error_code", string(CodeValidationError),
			"details_count", len(details),
		)
		writeError(w, http.StatusBadRequest, CodeValidationError, "Invalid request parameters", details...)
		return
	}

	resources := s.store.List()
	if resources == nil {
		resources = []domain.Resource{}
	}
	writeJSON(w, http.StatusOK, resources)
}

// handleCreateResource реалізує POST /api/v1/resources (REQ-API-002, POS-001, NEG-001..005).
func (s *server) handleCreateResource(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil {
		logger.Event(s.log, slog.LevelWarn, logger.ComponentAPI, logger.EventAPIValidationFailed,
			"method", r.Method,
			"path", r.URL.Path,
			"error_code", string(CodeValidationError),
		)
		writeError(w, http.StatusBadRequest, CodeValidationError, "Failed to read request body")
		return
	}
	if len(body) > maxRequestBodyBytes {
		logger.Event(s.log, slog.LevelWarn, logger.ComponentAPI, logger.EventAPIValidationFailed,
			"method", r.Method,
			"path", r.URL.Path,
			"error_code", string(CodeValidationError),
		)
		writeError(w, http.StatusBadRequest, CodeValidationError, "Request body exceeds maximum allowed size")
		return
	}

	res, err := config.ParseResource(body)
	if err != nil {
		var ce *config.ConfigError
		status := http.StatusBadRequest
		code := CodeValidationError
		msg := "Invalid resource configuration parameters"
		var details []ErrorDetail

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

		logger.Event(s.log, slog.LevelWarn, logger.ComponentAPI, logger.EventAPIValidationFailed,
			"method", r.Method,
			"path", r.URL.Path,
			"error_code", string(code),
			"message", msg,
		)
		writeError(w, status, code, msg, details...)
		return
	}

	if err := s.store.Create(res); err != nil {
		if errors.Is(err, domain.ErrDuplicateID) {
			logger.Event(s.log, slog.LevelWarn, logger.ComponentAPI, logger.EventAPIValidationFailed,
				"method", r.Method,
				"path", r.URL.Path,
				"resource_id", res.ID,
				"error_code", string(CodeDuplicateResourceID),
			)
			writeError(
				w,
				http.StatusConflict,
				CodeDuplicateResourceID,
				fmt.Sprintf("Resource with id '%s' already exists", res.ID),
				ErrorDetail{Field: "id", Issue: "resource identifier must be unique (REQ-F-003)"},
			)
			return
		}
		writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
		return
	}

	if s.sched != nil {
		s.sched.AddResource(res)
	}
	writeJSON(w, http.StatusCreated, res)
}

// handleGetResourceByID реалізує GET /api/v1/resources/{id} (REQ-API-001, POS-002, NEG-006).
func (s *server) handleGetResourceByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, err := s.store.Get(id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeResourceNotFound(w, id)
			return
		}
		writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleDeleteResource реалізує DELETE /api/v1/resources/{id} (REQ-API-003, POS-006, NEG-006).
func (s *server) handleDeleteResource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Delete(id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeResourceNotFound(w, id)
			return
		}
		writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
		return
	}
	if s.sched != nil {
		s.sched.RemoveResource(id)
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRunResourceCheck реалізує POST /api/v1/resources/{id}/checks
// (REQ-API-004, REQ-F-007..014, POS-003..005, BDD-001..003, docs/api_design.md §3.1).
func (s *server) handleRunResourceCheck(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, err := s.store.Get(id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeResourceNotFound(w, id)
			return
		}
		writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
		return
	}

	checkRes := s.prober.Check(r.Context(), res)
	checkRes.Timestamp = checkRes.Timestamp.UTC()
	s.store.SaveResult(checkRes)

	if s.reporter != nil {
		if err := s.reporter.Report(checkRes); err != nil {
			logger.Event(s.log, slog.LevelError, logger.ComponentReporter, "reporter.write.failed",
				"id", res.ID,
				"error", err.Error(),
			)
		}
	}

	writeJSON(w, http.StatusOK, checkRes)
}

// handleGetResourceLastResult реалізує GET /api/v1/resources/{id}/results
// (REQ-API-004, POS-003, NEG-006, docs/api_design.md §3.1).
func (s *server) handleGetResourceLastResult(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	last, err := s.store.LastResult(id)
	if err != nil {
		if errors.Is(err, store.ErrResultNotFound) {
			writeError(
				w,
				http.StatusNotFound,
				CodeResourceNotFound,
				fmt.Sprintf("No check results recorded yet for resource '%s'", id),
				ErrorDetail{Field: "id", Issue: "no completed check result exists yet for this resource"},
			)
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			writeResourceNotFound(w, id)
			return
		}
		writeError(w, http.StatusInternalServerError, codeInternalError, "Internal server error")
		return
	}
	last.Timestamp = last.Timestamp.UTC()
	writeJSON(w, http.StatusOK, last)
}

func writeResourceNotFound(w http.ResponseWriter, id string) {
	writeError(
		w,
		http.StatusNotFound,
		CodeResourceNotFound,
		fmt.Sprintf("Resource with id '%s' was not found in memory", id),
		ErrorDetail{Field: "id", Issue: "no active resource matches the provided identifier"},
	)
}
