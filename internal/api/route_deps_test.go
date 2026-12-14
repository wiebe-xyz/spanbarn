package api

import (
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
)

type stubStore struct{ service.Store }

// depFill sets the one Server field behind each dependency.
var depFill = map[serverDep]func(*Server){
	depSessions:      func(s *Server) { s.sessions = &session.Service{} },
	depRepo:          func(s *Server) { s.repo = stubStore{} },
	depQuerySvc:      func(s *Server) { s.querySvc = &service.QueryService{} },
	depIngest:        func(s *Server) { s.ingest = &ingest.Handler{} },
	depMetricsIngest: func(s *Server) { s.metricsIngest = &ingest.MetricsHandler{} },
	depLogsIngest:    func(s *Server) { s.logsIngest = &ingest.LogsHandler{} },
	depMetrics:       func(s *Server) { s.metrics = &Metrics{} },
	depAuthorizer:    func(s *Server) { s.authorizer = &auth.Authorizer{} },
	depLogin:         func(s *Server) { s.login = &loginConfig{} },
}

// Each dependency reads present only when its own field is set, so a field
// mapped to the wrong dependency fails here.
func TestHasReadsOnlyItsOwnField(t *testing.T) {
	for dep, fill := range depFill {
		s := &Server{}
		if s.has(dep) {
			t.Errorf("dependency %d reads present on an empty Server", dep)
		}
		fill(s)
		for other := range depFill {
			if got, want := s.has(other), other == dep; got != want {
				t.Errorf("with only dependency %d set, has(%d) = %v, want %v", dep, other, got, want)
			}
		}
	}
	if (&Server{}).has(serverDep(-1)) {
		t.Error("an unknown dependency reads present")
	}
}

// requires holds only when every listed dependency is present, and holds for
// an empty list.
func TestRequiresNeedsEveryDependency(t *testing.T) {
	s := &Server{}
	if !s.requires() {
		t.Error("requires() with no dependencies must hold")
	}
	depFill[depRepo](s)
	if !s.requires(depRepo) {
		t.Error("requires(repo) fails with a repository")
	}
	if s.requires(depRepo, depSessions) {
		t.Error("requires(repo, sessions) holds without sessions")
	}
	depFill[depSessions](s)
	if !s.requires(depRepo, depSessions) {
		t.Error("requires(repo, sessions) fails with both")
	}
}
