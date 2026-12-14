package api

import (
	"context"
	"log/slog"
	"testing"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectormetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

func grpcOrphanTraceRequest(spans int) *collectortracepb.ExportTraceServiceRequest {
	list := make([]*tracepb.Span, spans)
	for i := range list {
		list[i] = &tracepb.Span{TraceId: make([]byte, 16), SpanId: make([]byte, 8), Name: "s"}
	}
	return &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: list}}}},
	}
}

func grpcOrphanMetricRequest(points int) *collectormetricspb.ExportMetricsServiceRequest {
	dps := make([]*metricspb.NumberDataPoint, points)
	for i := range dps {
		dps[i] = &metricspb.NumberDataPoint{
			TimeUnixNano: 1700000000000000000,
			Value:        &metricspb.NumberDataPoint_AsDouble{AsDouble: 1},
		}
	}
	return &collectormetricspb.ExportMetricsServiceRequest{
		ResourceMetrics: []*metricspb.ResourceMetrics{{ScopeMetrics: []*metricspb.ScopeMetrics{{
			Metrics: []*metricspb.Metric{{
				Name: "m",
				Data: &metricspb.Metric_Gauge{Gauge: &metricspb.Gauge{DataPoints: dps}},
			}},
		}}}},
	}
}

func grpcOrphanLogRequest(logs int) *collectorlogspb.ExportLogsServiceRequest {
	recs := make([]*logspb.LogRecord, logs)
	for i := range recs {
		recs[i] = &logspb.LogRecord{
			TimeUnixNano: 1700000000000000000,
			Body:         &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "x"}},
		}
	}
	return &collectorlogspb.ExportLogsServiceRequest{
		ResourceLogs: []*logspb.ResourceLogs{{ScopeLogs: []*logspb.ScopeLogs{{LogRecords: recs}}}},
	}
}

// gRPC ingest counts data points that land in project 0 the same way HTTP
// does: a global-key export is accepted and then hidden from every project
// view, so the counter is the only scrapeable evidence of the loss.
func TestGRPCOrphanedIngestIsCountedPerSignal(t *testing.T) {
	s := &Server{metrics: NewMetrics(), logger: slog.New(slog.DiscardHandler)}
	ctx := context.Background() // no project on the context reads as project 0

	if _, err := (&grpcTraceServer{s: s}).Export(ctx, grpcOrphanTraceRequest(3)); err != nil {
		t.Fatalf("trace export: %v", err)
	}
	if _, err := (&grpcMetricsServer{s: s}).Export(ctx, grpcOrphanMetricRequest(2)); err != nil {
		t.Fatalf("metrics export: %v", err)
	}
	if _, err := (&grpcLogsServer{s: s}).Export(ctx, grpcOrphanLogRequest(4)); err != nil {
		t.Fatalf("logs export: %v", err)
	}

	for signal, want := range map[string]float64{"traces": 3, "metrics": 2, "logs": 4} {
		if got := orphanCount(t, s.metrics, signal); got != want {
			t.Errorf("%s orphaned = %v, want %v", signal, got, want)
		}
	}
}

// A project key is the healthy path and must not move the counter.
func TestGRPCProjectIngestIsNotCountedAsOrphaned(t *testing.T) {
	s := &Server{metrics: NewMetrics(), logger: slog.New(slog.DiscardHandler)}
	ctx := SetProjectID(context.Background(), 5)

	if _, err := (&grpcTraceServer{s: s}).Export(ctx, grpcOrphanTraceRequest(3)); err != nil {
		t.Fatalf("trace export: %v", err)
	}
	if _, err := (&grpcMetricsServer{s: s}).Export(ctx, grpcOrphanMetricRequest(2)); err != nil {
		t.Fatalf("metrics export: %v", err)
	}
	if _, err := (&grpcLogsServer{s: s}).Export(ctx, grpcOrphanLogRequest(4)); err != nil {
		t.Fatalf("logs export: %v", err)
	}

	for _, signal := range []string{"traces", "metrics", "logs"} {
		if got := orphanCount(t, s.metrics, signal); got != 0 {
			t.Errorf("%s orphaned = %v, want 0", signal, got)
		}
	}
}

// The trace path also warns, throttled to once a minute like HTTP.
func TestGRPCOrphanedTracesWarnOncePerMinute(t *testing.T) {
	warns := 0
	s := &Server{metrics: NewMetrics(), logger: slog.New(countingHandler{warns: &warns})}
	lastOrphanWarnMinute.Store(0)

	for range 3 {
		if _, err := (&grpcTraceServer{s: s}).Export(context.Background(), grpcOrphanTraceRequest(1)); err != nil {
			t.Fatalf("trace export: %v", err)
		}
	}
	if warns != 1 {
		t.Fatalf("warnings = %d, want 1", warns)
	}
}
