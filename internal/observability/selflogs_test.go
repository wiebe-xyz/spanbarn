package observability

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
)

const waitFor = 10 * time.Second

// logSink is a fake /v1/logs endpoint that decodes every payload it gets.
type logSink struct {
	srv      *httptest.Server
	payloads chan otlpSelfLogsPayload
	headers  chan http.Header
	paths    chan string
}

func newLogSink(t *testing.T) *logSink {
	t.Helper()
	s := &logSink{
		payloads: make(chan otlpSelfLogsPayload, 64),
		headers:  make(chan http.Header, 64),
		paths:    make(chan string, 64),
	}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var p otlpSelfLogsPayload
		_ = json.Unmarshal(body, &p)
		s.paths <- r.URL.Path
		s.headers <- r.Header.Clone()
		s.payloads <- p
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *logSink) next(t *testing.T) otlpSelfLogsPayload {
	t.Helper()
	select {
	case p := <-s.payloads:
		return p
	case <-time.After(waitFor):
		t.Fatal("no payload reached the endpoint")
		panic("unreachable")
	}
}

func records(p otlpSelfLogsPayload) []otlpSelfLogRec {
	var out []otlpSelfLogRec
	for _, rl := range p.ResourceLogs {
		for _, sl := range rl.ScopeLogs {
			out = append(out, sl.LogRecords...)
		}
	}
	return out
}

func attrMap(kvs []otlpSelfKV) map[string]string {
	m := make(map[string]string, len(kvs))
	for _, kv := range kvs {
		m[kv.Key] = kv.Value.StringValue
	}
	return m
}

// capture is an inner handler that remembers what it was given.
type capture struct {
	mu   sync.Mutex
	msgs []string
	err  error
	min  slog.Level
}

func (c *capture) Enabled(_ context.Context, l slog.Level) bool { return l >= c.min }
func (c *capture) Handle(_ context.Context, r slog.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.msgs = append(c.msgs, r.Message)
	return c.err
}
func (c *capture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *capture) WithGroup(string) slog.Handler      { return c }

func TestSelfLogsHandlerExportsRecordsWithResourceAndAttributes(t *testing.T) {
	sink := newLogSink(t)
	inner := &capture{}
	h := NewSelfLogsHandler(inner, sink.srv.URL+"/", "key-1", "spanbarn", "v1.2.3", "production")
	log := slog.New(h).With("pod", "reader-0")

	log.Warn("disk filling", "pct", 91, "ratio", 0.5, "ok", false, "took", 2*time.Second)
	h.Shutdown()

	p := sink.next(t)
	if got := <-sink.paths; got != "/v1/logs" {
		t.Fatalf("path %q, want /v1/logs", got)
	}
	hdr := <-sink.headers
	if hdr.Get("X-SpanBarn-Api-Key") != "key-1" || hdr.Get("User-Agent") != selfInstrumentUA ||
		hdr.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", hdr)
	}
	res := attrMap(p.ResourceLogs[0].Resource.Attributes)
	if res["service.name"] != "spanbarn" || res["deployment.environment"] != "production" || res["service.version"] != "v1.2.3" {
		t.Fatalf("resource %v", res)
	}
	recs := records(p)
	if len(recs) != 1 {
		t.Fatalf("%d records", len(recs))
	}
	r := recs[0]
	if r.Body.StringValue != "disk filling" || r.SeverityNumber != 13 || r.SeverityText != "WARN" {
		t.Fatalf("record %+v", r)
	}
	if r.TraceId != "" || r.SpanId != "" {
		t.Fatalf("trace ids %q %q on a record logged outside a span", r.TraceId, r.SpanId)
	}
	attrs := attrMap(r.Attributes)
	want := map[string]string{"pod": "reader-0", "pct": "91", "ratio": "0.5", "ok": "false", "took": "2s"}
	for k, v := range want {
		if attrs[k] != v {
			t.Errorf("attribute %s = %q, want %q (all: %v)", k, attrs[k], v, attrs)
		}
	}
	if len(inner.msgs) != 1 || inner.msgs[0] != "disk filling" {
		t.Fatalf("inner handler saw %v", inner.msgs)
	}
}

func TestSelfLogsResourceOmitsEmptyEnvironmentAndVersion(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{}, sink.srv.URL, "k", "spanbarn", "", "")
	slog.New(h).Info("x")
	h.Shutdown()
	res := attrMap(sink.next(t).ResourceLogs[0].Resource.Attributes)
	if len(res) != 1 || res["service.name"] != "spanbarn" {
		t.Fatalf("resource %v", res)
	}
}

func TestSelfLogsRecordCarriesTheActiveSpan(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{}, sink.srv.URL, "k", "spanbarn", "", "")
	tid, _ := trace.TraceIDFromHex("0102030405060708090a0b0c0d0e0f10")
	sid, _ := trace.SpanIDFromHex("1112131415161718")
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled,
	}))
	slog.New(h).InfoContext(ctx, "in a span")
	h.Shutdown()
	r := records(sink.next(t))[0]
	if r.TraceId != tid.String() || r.SpanId != sid.String() {
		t.Fatalf("trace %q span %q", r.TraceId, r.SpanId)
	}
}

func TestSelfLogsRecordWithoutATimestampGetsTheCurrentTime(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{}, sink.srv.URL, "k", "spanbarn", "", "")
	before := time.Now().UnixNano()
	_ = h.Handle(context.Background(), slog.NewRecord(time.Time{}, slog.LevelInfo, "no clock", 0))
	h.Shutdown()
	r := records(sink.next(t))[0]
	ts, err := strconv.ParseInt(r.TimeUnixNano, 10, 64)
	if err != nil || ts < before || r.ObservedTimeUnixNano != r.TimeUnixNano {
		t.Fatalf("timestamp %q (observed %q), want >= %d", r.TimeUnixNano, r.ObservedTimeUnixNano, before)
	}
}

func TestSelfLogsHandlerReturnsTheInnerError(t *testing.T) {
	sink := newLogSink(t)
	inner := &capture{err: io.ErrClosedPipe}
	h := NewSelfLogsHandler(inner, sink.srv.URL, "k", "spanbarn", "", "")
	defer h.Shutdown()
	if err := h.Handle(context.Background(), slog.NewRecord(time.Now(), slog.LevelInfo, "x", 0)); err != io.ErrClosedPipe {
		t.Fatalf("err = %v", err)
	}
}

func TestSelfLogsEnabledFollowsTheInnerHandler(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{min: slog.LevelWarn}, sink.srv.URL, "k", "spanbarn", "", "")
	defer h.Shutdown()
	if h.Enabled(context.Background(), slog.LevelInfo) || !h.Enabled(context.Background(), slog.LevelError) {
		t.Fatal("Enabled does not follow the inner handler")
	}
}

func TestSelfLogsDerivedHandlersShareTheExporter(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{}, sink.srv.URL, "k", "spanbarn", "", "")
	derived := h.WithAttrs([]slog.Attr{slog.String("a", "1")}).WithGroup("g").(*SelfLogsHandler)
	if derived.exporter != h.exporter {
		t.Fatal("a derived handler started its own exporter")
	}
	slog.New(derived).Info("via derived", "b", "2")
	h.Shutdown()
	attrs := attrMap(records(sink.next(t))[0].Attributes)
	if attrs["a"] != "1" || attrs["b"] != "2" {
		t.Fatalf("attributes %v", attrs)
	}
}

// 100 queued records go out as one batch without waiting for the 2 s tick.
func TestSelfLogsBatchFlushesAtOneHundred(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{}, sink.srv.URL, "k", "spanbarn", "", "")
	defer h.Shutdown()
	log := slog.New(h)
	for i := 0; i < 100; i++ {
		log.Info("m", "i", i)
	}
	if n := len(records(sink.next(t))); n != 100 {
		t.Fatalf("first batch held %d records, want 100", n)
	}
}

// A partial batch is sent by the ticker, without a shutdown.
func TestSelfLogsTickerFlushesAPartialBatch(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{}, sink.srv.URL, "k", "spanbarn", "", "")
	defer h.Shutdown()
	slog.New(h).Info("one")
	if n := len(records(sink.next(t))); n != 1 {
		t.Fatalf("batch held %d records, want 1", n)
	}
}

// Shutdown sends everything still queued before it returns.
func TestSelfLogsShutdownDrainsTheQueue(t *testing.T) {
	sink := newLogSink(t)
	h := NewSelfLogsHandler(&capture{}, sink.srv.URL, "k", "spanbarn", "", "")
	log := slog.New(h)
	const n = 30
	for i := 0; i < n; i++ {
		log.Info("m")
	}
	h.Shutdown()
	got := 0
	for len(sink.payloads) > 0 {
		got += len(records(<-sink.payloads))
	}
	if got != n {
		t.Fatalf("%d of %d records delivered by shutdown", got, n)
	}
}

// A full queue drops the record and never blocks the caller.
func TestSelfLogsEnqueueDropsWhenTheQueueIsFull(t *testing.T) {
	e := &selfLogsExporter{queue: make(chan selfLogRec, 2)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 5; i++ {
			e.enqueue(selfLogRec{body: "m"})
		}
	}()
	select {
	case <-done:
	case <-time.After(waitFor):
		t.Fatal("enqueue blocked on a full queue")
	}
	if len(e.queue) != 2 {
		t.Fatalf("queue holds %d, want 2", len(e.queue))
	}
}

func TestSelfLogsSurviveAnEndpointThatFails(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	url := down.URL
	h := NewSelfLogsHandler(&capture{}, url, "k", "spanbarn", "", "")
	slog.New(h).Info("to a server that errors")
	h.Shutdown()
	down.Close()

	gone := NewSelfLogsHandler(&capture{}, url, "k", "spanbarn", "", "")
	slog.New(gone).Info("to a server that is gone")
	gone.Shutdown() // must return
}

func TestSlogToOTLPSeverity(t *testing.T) {
	cases := []struct {
		level slog.Level
		want  int32
	}{
		{slog.LevelDebug - 4, 5}, {slog.LevelDebug, 5},
		{slog.LevelInfo, 9}, {slog.LevelInfo + 1, 9},
		{slog.LevelWarn, 13}, {slog.LevelError - 1, 13},
		{slog.LevelError, 17}, {slog.LevelError + 4, 17},
	}
	for _, c := range cases {
		if got := slogToOTLPSeverity(c.level); got != c.want {
			t.Errorf("level %v -> %d, want %d", c.level, got, c.want)
		}
	}
}

func TestSlogValueToString(t *testing.T) {
	ts := time.Date(2026, 12, 12, 8, 30, 0, 5, time.UTC)
	cases := []struct {
		name string
		v    slog.Value
		want string
	}{
		{"string", slog.StringValue("a"), "a"},
		{"int", slog.Int64Value(-7), "-7"},
		{"float", slog.Float64Value(1.25), "1.25"},
		{"true", slog.BoolValue(true), "true"},
		{"false", slog.BoolValue(false), "false"},
		{"duration", slog.DurationValue(1500 * time.Millisecond), "1.5s"},
		{"time", slog.TimeValue(ts), "2026-12-12T08:30:00.000000005Z"},
		{"group", slog.GroupValue(slog.String("k", "v"), slog.Int("n", 2)), `{"k":"v","n":"2"}`},
		{"nil", slog.AnyValue(nil), ""},
		{"error", slog.AnyValue(io.EOF), "EOF"},
		{"struct", slog.AnyValue(struct{ A int }{3}), "{3}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := slogValueToString(c.v); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
