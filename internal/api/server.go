package api

import (
	"log/slog"
	"net/http"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/probe"
	"github.com/Roma363/gouptime-pis/internal/reporter"
	"github.com/Roma363/gouptime-pis/internal/store"
)

// ResourceScheduler — мінімальний інтерфейс планувальника, який використовує
// REST API для динамічного додавання й зупинки воркерів ресурсів при POST/DELETE
// (REQ-API-002, REQ-API-003).
type ResourceScheduler interface {
	AddResource(r domain.Resource)
	RemoveResource(id string)
}

type server struct {
	store    store.ResourceStore
	sched    ResourceScheduler
	prober   probe.Prober
	reporter reporter.Reporter
	log      *slog.Logger
}

// NewHandler створює потокобезпечний http.Handler для всіх 7 операцій REST API
// /api/v1 (OpenAPI v1.1.0): listResources (із ?status=...), getHealthSummary,
// createResource, getResourceById, deleteResource, runResourceCheck та
// getResourceLastResult.
//
// Параметри:
//   - st, prober — обов'язкові (не-nil) реалізації сховища та HTTP-пробера;
//   - sched — опційний планувальник (якщо nil, динамічне керування воркерами не викликається);
//   - rep — опційний JSONL-репортер для синхронних перевірок POST .../checks (якщо nil, запис у stdout пропускається);
//   - log — опційний системний логер (якщо nil, підставляється logger.Nop()).
//
// Ланцюжок middleware застосовується у порядку WithLogging(WithRecovery(mux)),
// тому перехоплені паніки гарантовано логуються та отримують запис api.response.
func NewHandler(
	st store.ResourceStore,
	sched ResourceScheduler,
	prober probe.Prober,
	rep reporter.Reporter,
	log *slog.Logger,
) http.Handler {
	if log == nil {
		log = logger.Nop()
	}
	s := &server{
		store:    st,
		sched:    sched,
		prober:   prober,
		reporter: rep,
		log:      log,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/resources", s.handleListResources)
	mux.HandleFunc("GET /api/v1/summary", s.handleGetSummary)
	mux.HandleFunc("POST /api/v1/resources", s.handleCreateResource)
	mux.HandleFunc("GET /api/v1/resources/{id}", s.handleGetResourceByID)
	mux.HandleFunc("DELETE /api/v1/resources/{id}", s.handleDeleteResource)
	mux.HandleFunc("POST /api/v1/resources/{id}/checks", s.handleRunResourceCheck)
	mux.HandleFunc("GET /api/v1/resources/{id}/results", s.handleGetResourceLastResult)

	return WithLogging(log, WithRecovery(log, mux))
}
