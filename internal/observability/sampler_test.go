package observability

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// traceWith builds a trace ID whose first 8 bytes read as upper.
func traceWith(upper uint64) trace.TraceID {
	var id trace.TraceID
	for i := 0; i < 8; i++ {
		id[7-i] = byte(upper >> (8 * i))
	}
	id[15] = 1
	return id
}

func TestShouldSampleTraceIsDeterministicByTraceID(t *testing.T) {
	cases := []struct {
		upper   uint64
		percent int
		want    bool
	}{
		{0, 1, true},   // bucket 0 is inside any percentage above 0
		{0, 0, false},  // 0 % keeps nothing
		{49, 50, true}, // bucket 49 < 50
		{50, 50, false},
		{99, 100, true}, // 100 % keeps every bucket
		{199, 100, true},
		{150, 50, false}, // 150 % 100 = 50
		{149, 50, true},
	}
	for _, c := range cases {
		id := traceWith(c.upper)
		if got := ShouldSampleTrace(id, c.percent); got != c.want {
			t.Errorf("upper %d, %d%%: got %v, want %v", c.upper, c.percent, got, c.want)
		}
		if ShouldSampleTrace(id, c.percent) != ShouldSampleTrace(id, c.percent) {
			t.Errorf("upper %d: the decision changed between calls", c.upper)
		}
	}
}

// countingProcessor records which spans reach the delegate.
type countingProcessor struct {
	mu       sync.Mutex
	started  int
	ended    []sdktrace.ReadOnlySpan
	shutdown int
	flushed  int
}

func (p *countingProcessor) OnStart(context.Context, sdktrace.ReadWriteSpan) {
	p.mu.Lock()
	p.started++
	p.mu.Unlock()
}
func (p *countingProcessor) OnEnd(s sdktrace.ReadOnlySpan) {
	p.mu.Lock()
	p.ended = append(p.ended, s)
	p.mu.Unlock()
}
func (p *countingProcessor) Shutdown(context.Context) error   { p.shutdown++; return nil }
func (p *countingProcessor) ForceFlush(context.Context) error { p.flushed++; return nil }

func stub(upper uint64, code codes.Code) sdktrace.ReadOnlySpan {
	return tracetest.SpanStub{
		SpanContext: trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceWith(upper), SpanID: trace.SpanID{1}}),
		Status:      sdktrace.Status{Code: code},
	}.Snapshot()
}

func TestSamplingProcessorKeepsErrorSpansAndSamplesTheRest(t *testing.T) {
	delegate := &countingProcessor{}
	p := newSamplingProcessor(delegate, 10)

	p.OnEnd(stub(5, codes.Ok))     // bucket 5 < 10: kept
	p.OnEnd(stub(50, codes.Ok))    // bucket 50: dropped
	p.OnEnd(stub(50, codes.Error)) // an error is kept whatever its bucket
	p.OnEnd(stub(50, codes.Unset)) // dropped

	if len(delegate.ended) != 2 {
		t.Fatalf("%d spans reached the delegate, want 2", len(delegate.ended))
	}
	if delegate.ended[1].Status().Code != codes.Error {
		t.Fatal("the error span was not forwarded")
	}
}

func TestSamplingProcessorPassesStartShutdownAndFlushThrough(t *testing.T) {
	delegate := &countingProcessor{}
	p := newSamplingProcessor(delegate, 100)
	p.OnStart(context.Background(), nil)
	if err := p.ForceFlush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if delegate.started != 1 || delegate.flushed != 1 || delegate.shutdown != 1 {
		t.Fatalf("delegate saw start=%d flush=%d shutdown=%d", delegate.started, delegate.flushed, delegate.shutdown)
	}
}

// The middleware marks SpanBarn's own exporter traffic so handlers skip it, and
// leaves health checks out of tracing.
func TestTracingMiddlewareMarksSelfInstrumentRequests(t *testing.T) {
	var self bool
	h := TracingMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		self = IsSelfInstrument(r.Context())
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/logs", nil)
	req.Header.Set("User-Agent", selfInstrumentUA)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !self {
		t.Fatal("a self-instrument request was not marked")
	}

	self = true
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if self {
		t.Fatal("a health check carried the self-instrument mark")
	}

	if IsSelfInstrument(context.Background()) {
		t.Fatal("a bare context reads as self-instrument")
	}
}

func TestInitTracingWithoutEndpointOrKeyIsANoOp(t *testing.T) {
	for _, cfg := range []TracingConfig{{}, {Endpoint: "http://x"}, {APIKey: "k"}} {
		shutdown := InitTracing(cfg)
		if shutdown == nil {
			t.Fatalf("%+v returned no shutdown", cfg)
		}
		shutdown()
	}
}
