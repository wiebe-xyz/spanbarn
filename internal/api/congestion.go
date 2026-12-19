package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// congestionRetrySeconds is the Retry-After an exporter gets while the ingest
// queue or spool cannot take a batch.
const congestionRetrySeconds = 5

const congestionMessage = "telemetry temporarily refused: the ingest queue is nearly full"

// ingestCongested reports whether the pod's span queue or spool cannot take a
// batch now. A pod with no ingest handler is never congested.
func (s *Server) ingestCongested() bool {
	return s.ingest != nil && s.ingest.Congested()
}

func (s *Server) countRefused() {
	if s.metrics != nil {
		s.metrics.IngestRefused.Inc()
	}
}

// congestionMiddleware answers trace exports with 503 and Retry-After while the
// ingest queue or spool is congested. Without it the batch got a 200 and its
// spans were dropped (queue_full, spool_write_failed) and counted lost; 503 makes
// the exporter keep the batch and retry (#769). It sits inside auth like the
// disk admission gate, and only on the span routes: /internal/v1/ingest stays
// open because refusing the forwarder would strand records in its spool.
func (s *Server) congestionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.ingestCongested() {
			s.countRefused()
			w.Header().Set("Retry-After", strconv.Itoa(congestionRetrySeconds))
			writeError(w, http.StatusServiceUnavailable, congestionMessage, "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// congestionInterceptor is the gRPC counterpart. It gates the trace service
// only; metrics and logs have queues of their own.
func (s *Server) congestionInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if strings.Contains(info.FullMethod, "TraceService") && s.ingestCongested() {
		s.countRefused()
		return nil, status.Error(codes.Unavailable, congestionMessage)
	}
	return handler(ctx, req)
}
