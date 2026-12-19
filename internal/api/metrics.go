package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
)

// Metrics holds Prometheus metrics for SpanBarn.
type Metrics struct {
	SpansIngested prometheus.Counter
	// IngestRefused counts trace exports answered 503 because the ingest queue
	// or spool could not take them.
	IngestRefused  prometheus.Counter
	OrphanedIngest *prometheus.CounterVec
	// GRPCBareAuthorization counts accepted gRPC calls whose authorization
	// metadata carried the key with no "Bearer " prefix.
	GRPCBareAuthorization prometheus.Counter
	HTTPRequests          *prometheus.CounterVec
	HTTPDuration          *prometheus.HistogramVec
	registry              *prometheus.Registry
	metricsHandler        http.Handler
}

// NewMetrics creates and registers Prometheus metrics.
func NewMetrics() *Metrics {
	reg := prometheus.NewRegistry()

	m := &Metrics{
		SpansIngested: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "spans_ingested_total",
			Help: "Spans accepted from clients on the OTLP and JSON trace endpoints of this pod, before tail sampling.",
		}),
		IngestRefused: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "ingest_refused_total",
			Help: "Trace exports answered 503 with Retry-After because the ingest queue was nearly full or the spool refused a write.",
		}),
		// Labelled by signal only (traces|metrics|logs). Deliberately not by
		// service.name: that is client-supplied and unbounded, and this counter
		// fires exactly when a client is misconfigured — the worst moment to
		// hand it control of label cardinality. The service name is in the
		// throttled warn log instead.
		OrphanedIngest: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "orphaned_ingest_total",
			Help: "Telemetry accepted on the global/admin key and stamped project 0, making it invisible in every per-project view. Non-zero means a client is authenticating with the wrong key (or, on a single-tenant install, that project 0 is simply in use).",
		}, []string{"signal"}),
		GRPCBareAuthorization: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "grpc_bare_authorization_total",
			Help: "Accepted gRPC calls that sent the API key as a bare authorization value, without the Bearer prefix. HTTP refuses that form; gRPC still accepts it until no client relies on it.",
		}),
		HTTPRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests by route, method, and status.",
		}, []string{"route", "method", "status"}),
		HTTPDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route", "method"}),
		registry: reg,
	}

	reg.MustRegister(m.SpansIngested)
	reg.MustRegister(m.IngestRefused)
	reg.MustRegister(m.OrphanedIngest)
	reg.MustRegister(m.GRPCBareAuthorization)
	reg.MustRegister(m.HTTPRequests)
	reg.MustRegister(m.HTTPDuration)

	m.metricsHandler = promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
	return m
}

// RegisterTraceBuffer exposes the tail-sampling trace buffer's occupancy and
// loss. Cap pressure was previously a log line only — which is exactly how a
// month of missing CronJob traces went unnoticed — so it gets first-class
// metrics: occupancy to see the cap coming, and loss split by what it costs.
func (m *Metrics) RegisterTraceBuffer(stats func() tracebuffer.BufferStats) {
	if stats == nil {
		return
	}
	gauge := func(name, help string, read func(tracebuffer.BufferStats) float64) prometheus.Collector {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, func() float64 {
			return read(stats())
		})
	}
	counter := func(name, help string, read func(tracebuffer.BufferStats) float64) prometheus.Collector {
		return prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help}, func() float64 {
			return read(stats())
		})
	}
	m.registry.MustRegister(
		gauge("trace_buffer_spans", "Spans currently held in the tail-sampling trace buffer.",
			func(s tracebuffer.BufferStats) float64 { return float64(s.BufferedSpans) }),
		gauge("trace_buffer_traces", "Traces currently held in the tail-sampling trace buffer.",
			func(s tracebuffer.BufferStats) float64 { return float64(s.BufferedTraces) }),
		gauge("trace_buffer_max_spans", "Configured span cap for the trace buffer (SPANBARN_TRACE_BUFFER_MAX_SPANS); 0 means uncapped.",
			func(s tracebuffer.BufferStats) float64 { return float64(s.MaxSpans) }),
		counter("trace_buffer_spans_shed_total", "Spans freed at cap from traces sampling was going to discard anyway. Expected under load; costs no stored telemetry.",
			func(s tracebuffer.BufferStats) float64 { return float64(s.EvictedSacrificialSpans) }),
		gauge("trace_buffer_carrier_spans", "Spans of dropped traces held to be stored as the carrier of their operation's drop count when no sampled trace comes.",
			func(s tracebuffer.BufferStats) float64 { return float64(s.CarrierSpans) }),
		counter("trace_buffer_drops_carried_total", "Dropped traces counted into the sample weight of a kept trace of the same root operation.",
			func(s tracebuffer.BufferStats) float64 { return float64(s.CarriedDrops) }),
		counter("trace_buffer_drops_uncarried_total", "Dropped traces that no stored weight counts: their operation had no sampled trace within an hour and no held carrier fit the budget.",
			func(s tracebuffer.BufferStats) float64 { return float64(s.UncarriedDrops) }),
		counter("trace_buffer_spans_lost_total", "Spans lost at cap that would have been stored: evicted from keepable traces, refused outright, or undeliverable to the drain. Non-zero means the cap is too small for the span rate.",
			func(s tracebuffer.BufferStats) float64 {
				return float64(s.EvictedKeptSpans + s.RefusedSpans + s.UndeliveredSpans)
			}),
	)
}

// RegisterWorkerCounters exposes the writer's span worker counts. Only the
// writer runs the worker, so only the writer registers these; on an ingest pod
// they are absent rather than stuck at zero. spans_processed_total used to be a
// plain counter that nothing incremented, so it read 0 on every pod while
// ingest ran at several requests a second.
func (m *Metrics) RegisterWorkerCounters(read func() (processed, failed int64)) {
	if read == nil {
		return
	}
	m.registry.MustRegister(
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "spans_processed_total",
			Help: "Spans the writer consumed from the write queue and handled: stored, staged, or aggregated and skipped as boring.",
		}, func() float64 { p, _ := read(); return float64(p) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "spans_failed_total",
			Help: "Spans the writer dropped after retries (dead-lettered, or lost when a disk-full requeue failed).",
		}, func() float64 { _, f := read(); return float64(f) }),
	)
}

// RegisterQueueEvents exposes how often each lost-reply path of the writer's
// queue consumer ran, as writer_queue_events_total{event}. Only the writer
// consumes the queue. A gap in the span ledger can then be tied to a path that
// used to leave a warning line in a pod log and nothing after the pod went.
func (m *Metrics) RegisterQueueEvents(events []string, read func(event string) int64) {
	if read == nil {
		return
	}
	for _, event := range events {
		m.registry.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name:        "writer_queue_events_total",
			Help:        "Times the writer's queue consumer hit a path that leaves a batch on the processing list or fails to count it: consume_failed, ack_failed, ledger_refused, reclaim_failed, and the batches and spans a reclaim moved back.",
			ConstLabels: prometheus.Labels{"event": event},
		}, func() float64 { return float64(read(event)) }))
	}
}

// Handler returns an http.Handler for the /metrics endpoint.
// If metricsToken is non-empty, Bearer token authentication is required.
func (m *Metrics) Handler(metricsToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if metricsToken != "" {
			auth := r.Header.Get("Authorization")
			if !strings.HasPrefix(auth, "Bearer ") || !secretEqual(strings.TrimPrefix(auth, "Bearer "), metricsToken) {
				writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or missing bearer token")
				return
			}
		}
		m.metricsHandler.ServeHTTP(w, r)
	})
}

// MetricsMiddleware returns an HTTP middleware that records request metrics.
func MetricsMiddleware(m *Metrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			duration := time.Since(start).Seconds()
			route := normalizeRoute(r.URL.Path)
			m.HTTPRequests.WithLabelValues(route, r.Method, strconv.Itoa(sw.status)).Inc()
			m.HTTPDuration.WithLabelValues(route, r.Method).Observe(duration)
		})
	}
}

// normalizeRoute collapses path segments with IDs into a template form.
func normalizeRoute(path string) string {
	// Collapse /api/v1/traces/<id> and /api/v1/services/<id> patterns.
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if i > 3 && len(p) > 8 {
			// Likely a trace ID or similar — replace with placeholder.
			parts[i] = ":id"
		}
	}
	return strings.Join(parts, "/")
}
