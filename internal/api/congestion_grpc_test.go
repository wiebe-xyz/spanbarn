package api

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// The gRPC trace service answers UNAVAILABLE while the ingest queue is nearly
// full, and the metrics service goes on (#769).
func TestCongestionInterceptorRefusesTracesOnly(t *testing.T) {
	sp, err := spool.NewSpool(t.TempDir(), spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	q := ingest.NewQueue(10)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{metrics: NewMetrics(), logger: logger, ingest: ingest.NewHandler(q, sp, time.Hour, logger)}
	for i := 0; i < 8; i++ {
		q.Enqueue(model.SpanRecord{TraceID: "fill"})
	}
	ok := func(context.Context, any) (any, error) { return "served", nil }

	_, err = s.congestionInterceptor(context.Background(), nil,
		&grpc.UnaryServerInfo{FullMethod: "/opentelemetry.proto.collector.trace.v1.TraceService/Export"}, ok)
	if status.Code(err) != codes.Unavailable {
		t.Errorf("trace export with a nearly full queue = %v, want Unavailable", err)
	}
	got, err := s.congestionInterceptor(context.Background(), nil,
		&grpc.UnaryServerInfo{FullMethod: "/opentelemetry.proto.collector.metrics.v1.MetricsService/Export"}, ok)
	if err != nil || got != "served" {
		t.Errorf("metrics export = %v, %v, want it served", got, err)
	}
	q.Drain()
	got, err = s.congestionInterceptor(context.Background(), nil,
		&grpc.UnaryServerInfo{FullMethod: "/opentelemetry.proto.collector.trace.v1.TraceService/Export"}, ok)
	if err != nil || got != "served" {
		t.Errorf("trace export with room = %v, %v, want it served", got, err)
	}
}
