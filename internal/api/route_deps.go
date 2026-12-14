package api

// serverDep names a collaborator a route group needs from the Server. A route
// group mounts only when every dependency it names is present, so a server
// built without one (a reader without ingest, a test without sessions) answers
// 404 for those routes instead of failing on a nil receiver.
type serverDep int

const (
	depSessions serverDep = iota
	depRepo
	depQuerySvc
	depIngest
	depMetricsIngest
	depLogsIngest
	depMetrics
	depAuthorizer
	depLogin
)

// has reports whether the Server holds the dependency. Each case compares the
// field itself, so a nil interface or pointer reads as absent exactly as the
// inline checks did.
func (s *Server) has(d serverDep) bool {
	switch d {
	case depSessions:
		return s.sessions != nil
	case depRepo:
		return s.repo != nil
	case depQuerySvc:
		return s.querySvc != nil
	case depIngest:
		return s.ingest != nil
	case depMetricsIngest:
		return s.metricsIngest != nil
	case depLogsIngest:
		return s.logsIngest != nil
	case depMetrics:
		return s.metrics != nil
	case depAuthorizer:
		return s.authorizer != nil
	case depLogin:
		return s.login != nil
	}
	return false
}

// requires reports whether the Server holds every listed dependency.
func (s *Server) requires(deps ...serverDep) bool {
	for _, d := range deps {
		if !s.has(d) {
			return false
		}
	}
	return true
}
