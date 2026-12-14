package api

import (
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
)

// noteBareGRPCAuth records an accepted gRPC call that sent its API key as a
// bare authorization value, with no "Bearer " prefix. HTTP refuses that form
// and gRPC keeps accepting it, so we can learn whether any client relies on
// it before it is rejected. Every call adds to grpc_bare_authorization_total;
// the log line appears at most once per wall-clock minute per process and
// names the key's row id, never the key.
func (s *Server) noteBareGRPCAuth(ident auth.Identity, method, userAgent, addr string) {
	if s.metrics != nil {
		s.metrics.GRPCBareAuthorization.Inc()
	}
	if s.logger == nil {
		return
	}
	minute := time.Now().Unix() / 60
	prev := s.bareAuthWarn.Load()
	if prev >= minute || !s.bareAuthWarn.CompareAndSwap(prev, minute) {
		return
	}
	req := newKeyUseRequest(userAgent, addr, method, "", "")
	s.logger.Info("gRPC call authenticated with a bare authorization value (no Bearer prefix)",
		"key_id", ident.KeyID,
		"project_id", ident.ProjectID,
		"user_agent", req.userAgent,
		"caller_addr", req.addr,
		"method", req.path,
	)
}
