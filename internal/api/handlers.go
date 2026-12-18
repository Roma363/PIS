package api

import (
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"

	"github.com/Roma363/gouptime-pis/internal/config"
	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
)

const maxRequestBodyBytes = 1 << 20 // 1 MiB

// handleListResources реалізує GET /api/v1/resources (REQ-API-001, POS-002)
// з необов'язковим фільтром ?status=UP|DEGRADED|DOWN (REQ-ADD-001, REQ-ADD-002).
func (s *server) handleListResources(w http.ResponseWriter, r *http.Request) {
	status, filtered, details := parseResourcesQuery(r.URL.Query())
	if len(details) > 0 {
		s.rejectQuery(w, r, details)
		return
	}

	var resources []domain.Resource
	if filtered {
		resources = s.store.ListByStatus(status)
	} else {
		resources = s.store.List()
	}
	if resources == nil {
		resources = []domain.Resource{}
	}
	writeJSON(w, http.StatusOK, resources)
}

// handleGetSummary реалізує GET /api/v1/summary (REQ-ADD-003, REQ-ADD-004).
func (s *server) handleGetSummary(w http.ResponseWriter, r *http.Request) {
	if details := unsupportedQueryDetails(r.URL.Query()); len(details) > 0 {
		s.rejectQuery(w, r, details)
		return
	}
	writeJSON(w, http.StatusOK, s.store.Summary())
}

// rejectQuery відповідає 400 VALIDATION_ERROR (REQ-ADD-002, REQ-API-005) і логує api.validation.failed.
func (s *server) rejectQuery(w http.ResponseWriter, r *http.Request, details []ErrorDetail) {
	s.writeValidationError(
		w,
		r,
		http.StatusBadRequest,
		CodeValidationError,
		"Invalid request parameters",
		[]any{"details_count", len(details)},
		details...,
	)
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

// parseResourcesQuery валідує query GET /api/v1/resources: дозволений лише одиничний
// параметр status зі стабільної множини (регістрозалежно). Повертає розібраний статус,
// ознаку наявності фільтра та деталі помилок (порожні, якщо запит коректний).
func parseResourcesQuery(q url.Values) (domain.AvailabilityStatus, bool, []ErrorDetail) {
	details := unsupportedQueryDetails(q, "status")
	values, present := q["status"]
	if !present {
		return "", false, details
	}
	if len(values) != 1 {
		details = append(details, ErrorDetail{Field: "status", Issue: "parameter must be provided at most once"})
		return "", false, details
	}
	status, ok := domain.ParseAvailabilityStatus(values[0])
	if !ok {
		details = append(details, ErrorDetail{Field: "status", Issue: "must be one of UP, DEGRADED, DOWN"})
		return "", false, details
	}
	return status, true, details
}

// unsupportedQueryDetails повертає відсортований перелік query-параметрів, що не входять до allowed.
func unsupportedQueryDetails(q url.Values, allowed ...string) []ErrorDetail {
	var details []ErrorDetail
	for _, k := range slices.Sorted(maps.Keys(q)) {
		if slices.Contains(allowed, k) {
			continue
		}
		details = append(details, ErrorDetail{Field: k, Issue: "unsupported query parameter"})
	}
	return details
}
