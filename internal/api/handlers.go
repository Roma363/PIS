package api

import "net/http"

// TDD RED stubs для 6 операцій OpenAPI (TASK-026/027).

func (s *server) handleNotImplemented(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "api: not implemented (TDD RED stub)", http.StatusNotImplemented)
}

func (s *server) handleListResources(w http.ResponseWriter, r *http.Request) {
	s.handleNotImplemented(w, r)
}

func (s *server) handleCreateResource(w http.ResponseWriter, r *http.Request) {
	s.handleNotImplemented(w, r)
}

func (s *server) handleGetResourceByID(w http.ResponseWriter, r *http.Request) {
	s.handleNotImplemented(w, r)
}

func (s *server) handleDeleteResource(w http.ResponseWriter, r *http.Request) {
	s.handleNotImplemented(w, r)
}

func (s *server) handleRunResourceCheck(w http.ResponseWriter, r *http.Request) {
	s.handleNotImplemented(w, r)
}

func (s *server) handleGetResourceLastResult(w http.ResponseWriter, r *http.Request) {
	s.handleNotImplemented(w, r)
}
