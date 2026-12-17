package api

import (
	"io"
	"log/slog"
	"net/http"
	"slices"

	"github.com/Roma363/gouptime-pis/internal/config"
	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
)

const maxRequestBodyBytes = 1 << 20 // 1 MiB

// handleListResources реалізує GET /api/v1/resources (REQ-API-001, POS-002).
func (s *server) handleListResources(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		details := unsupportedQueryDetails(r)
		s.writeValidationError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			"Invalid request parameters",
			[]any{"details_count", len(details)},
			details...,
		)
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
	body, errMsg, ok := readBoundedBody(r, maxRequestBodyBytes)
	if !ok {
		s.writeValidationError(w, r, http.StatusBadRequest, CodeValidationError, errMsg, nil)
		return
	}

	res, err := config.ParseResource(body)
	if err != nil {
		status, code, msg, details := mapConfigError(err)
		s.writeValidationError(w, r, status, code, msg, []any{"message", msg}, details...)
		return
	}

	if err := s.store.Create(res); err != nil {
		s.writeStoreError(w, r, res.ID, err)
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
		s.writeStoreError(w, r, id, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleDeleteResource реалізує DELETE /api/v1/resources/{id} (REQ-API-003, POS-006, NEG-006).
func (s *server) handleDeleteResource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Delete(id); err != nil {
		s.writeStoreError(w, r, id, err)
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
		s.writeStoreError(w, r, id, err)
		return
	}

	checkRes := s.prober.Check(r.Context(), res)
	checkRes.Timestamp = checkRes.Timestamp.UTC()
	s.store.SaveResult(checkRes)

	if s.reporter != nil {
		if err := s.reporter.Report(checkRes); err != nil {
			logger.Event(s.log, slog.LevelError, logger.ComponentReporter, logger.EventReporterWriteFailed,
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
		s.writeStoreError(w, r, id, err)
		return
	}
	last.Timestamp = last.Timestamp.UTC()
	writeJSON(w, http.StatusOK, last)
}

func readBoundedBody(r *http.Request, limit int64) ([]byte, string, bool) {
	if r.Body == nil {
		return nil, "", true
	}
	defer func() { _ = r.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, "Failed to read request body", false
	}
	if int64(len(body)) > limit {
		return nil, "Request body exceeds maximum allowed size", false
	}
	return body, "", true
}

func unsupportedQueryDetails(r *http.Request) []ErrorDetail {
	q := r.URL.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	if len(keys) == 0 {
		return []ErrorDetail{{
			Field: "query",
			Issue: "unsupported query parameters",
		}}
	}

	details := make([]ErrorDetail, 0, len(keys))
	for _, k := range keys {
		details = append(details, ErrorDetail{
			Field: k,
			Issue: "unsupported query parameter",
		})
	}
	return details
}
