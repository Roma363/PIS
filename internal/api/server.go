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

// ResourceScheduler — мінімальний інтерфейс планувальника для динамічного
// керування воркерами ресурсів через REST API (REQ-API-002, REQ-API-003).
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

// NewHandler створює HTTP-обробник REST API /api/v1 для 6 операцій OpenAPI
// (list, create, get, delete, runCheck, lastResult) із middleware логування й recovery.
//
// TDD RED stub: маршрути повертають 501 Not Implemented без реальної логіки.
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
	mux.HandleFunc("POST /api/v1/resources", s.handleCreateResource)
	mux.HandleFunc("GET /api/v1/resources/{id}", s.handleGetResourceByID)
	mux.HandleFunc("DELETE /api/v1/resources/{id}", s.handleDeleteResource)
	mux.HandleFunc("POST /api/v1/resources/{id}/checks", s.handleRunResourceCheck)
	mux.HandleFunc("GET /api/v1/resources/{id}/results", s.handleGetResourceLastResult)

	return WithRecovery(log, WithLogging(log, mux))
}
