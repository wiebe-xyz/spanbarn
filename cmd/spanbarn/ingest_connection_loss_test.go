package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	collectorpb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
	"modernc.org/sqlite"

	"github.com/wiebe-xyz/spanbarn/internal/api"
	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// dbFault is the state of the connections under a database handle: the
// generation counts "kill every connection opened before now" events, and down
// refuses every statement, as a disk stall does (#671).
type dbFault struct {
	generation atomic.Int64
	down       atomic.Bool
	statements atomic.Int64
	onStmt     func(n int64)
}

type faultDriver struct{ fault *dbFault }

func (d faultDriver) Open(dsn string) (driver.Conn, error) {
	inner, err := (&sqlite.Driver{}).Open(dsn)
	if err != nil {
		return nil, err
	}
	return &faultConn{Conn: inner, fault: d.fault, born: d.fault.generation.Load()}, nil
}

// faultConn hides the inner connection's optional interfaces, so database/sql
// reaches it through Prepare, where the fault applies.
type faultConn struct {
	driver.Conn
	fault *dbFault
	born  int64
}

func (c *faultConn) Prepare(query string) (driver.Stmt, error) {
	n := c.fault.statements.Add(1)
	if c.fault.onStmt != nil {
		c.fault.onStmt(n)
	}
	if c.fault.down.Load() || c.born < c.fault.generation.Load() {
		return nil, driver.ErrBadConn
	}
	return c.Conn.Prepare(query)
}

var faultDrivers sync.Map

func init() {
	sql.Register("sqlite-fault", driverFor{})
}

// driverFor routes a DSN of the form "<fault key>|<path>" to its dbFault.
type driverFor struct{}

func (driverFor) Open(dsn string) (driver.Conn, error) {
	key, path := splitFaultDSN(dsn)
	f, _ := faultDrivers.Load(key)
	return faultDriver{fault: f.(*dbFault)}.Open(path)
}

func splitFaultDSN(dsn string) (key, path string) {
	for i := 0; i < len(dsn); i++ {
		if dsn[i] == '|' {
			return dsn[:i], dsn[i+1:]
		}
	}
	return "", dsn
}

type stallHarness struct {
	url   string
	queue *ingest.Queue
	fault *dbFault
	keys  []string
}

// newStallHarness builds an ingest pod's key path over a real SQLite file: the
// repository reads through a handle whose connections the test can kill, behind
// the same cache the pod wires, behind the real OTLP handler.
func newStallHarness(t *testing.T, keyCount int) *stallHarness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spanbarn.db")
	setup, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.MigrateSingleFile(context.Background(), setup); err != nil {
		t.Fatal(err)
	}
	writer := repository.NewRepository(setup)
	project, err := writer.CreateProject("shop", "Shop")
	if err != nil {
		t.Fatal(err)
	}
	h := &stallHarness{fault: &dbFault{}}
	for i := 0; i < keyCount; i++ {
		key, hash, err := auth.NewAPIKey()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.CreateAPIKey(project.ID, "k", hash, "ingest"); err != nil {
			t.Fatal(err)
		}
		h.keys = append(h.keys, key)
	}
	setup.Close()

	faultDrivers.Store(t.Name(), h.fault)
	t.Cleanup(func() { faultDrivers.Delete(t.Name()) })
	db, err := sql.Open("sqlite-fault", t.Name()+"|"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	lookup := newReadOnlyKeyLookup(repository.NewReadOnlyRepository(db), nil, logger)

	h.queue = ingest.NewQueue(1 << 16)
	sp, err := spool.NewSpool(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Close() })
	handler := ingest.NewHandler(h.queue, sp, 0, logger)
	srv := api.NewServerWithQuery(api.ServerConfig{MaxBodyBytes: 4 << 20, Version: "test"}, handler, nil, nil, logger,
		api.WithAuthorizer(auth.NewAuthorizer("", lookup, logger)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	h.url = ts.URL
	return h
}

// export posts a batch of spans under key and returns the status. Span ids are
// derived from seq, so every span in a test is distinct.
func (h *stallHarness) export(t *testing.T, key string, seq, spans int) int {
	t.Helper()
	var list []*tracepb.Span
	for i := 0; i < spans; i++ {
		id := make([]byte, 8)
		binary.BigEndian.PutUint64(id, uint64(seq*1000+i+1))
		trace := make([]byte, 16)
		copy(trace[8:], id)
		list = append(list, &tracepb.Span{
			TraceId: trace, SpanId: id, Name: "GET /x", Kind: tracepb.Span_SPAN_KIND_SERVER,
			StartTimeUnixNano: 1700000000000000, EndTimeUnixNano: 1700000005000000,
		})
	}
	body, err := proto.Marshal(&collectorpb.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{{
			Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "svc"}},
		}}},
		ScopeSpans: []*tracepb.ScopeSpans{{Spans: list}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, h.url+"/v1/traces", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("X-SpanBarn-Api-Key", key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// TestIngestLandsEverySpanWhenDBConnectionsDieMidBatch kills every connection
// under the database while a burst of exports looks up keys it has never seen.
// Each lookup hits the database, finds a dead connection and asks again on a
// fresh one: every export answers 200 and every span reaches the ingest queue.
func TestIngestLandsEverySpanWhenDBConnectionsDieMidBatch(t *testing.T) {
	const exports, perExport = 24, 5
	h := newStallHarness(t, exports)
	h.fault.onStmt = func(n int64) {
		if n == 8 { // part of the way into the burst
			h.fault.generation.Add(1)
		}
	}

	var wg sync.WaitGroup
	statuses := make([]int, exports)
	for i := 0; i < exports; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			statuses[i] = h.export(t, h.keys[i], i, perExport)
		}(i)
	}
	wg.Wait()

	if h.fault.generation.Load() == 0 {
		t.Fatal("the connections were never killed, so the test proved nothing")
	}
	for i, s := range statuses {
		if s != http.StatusOK {
			t.Errorf("export %d answered %d, want 200", i, s)
		}
	}
	if got := len(h.queue.Drain()); got != exports*perExport {
		t.Errorf("queued %d spans, want %d", got, exports*perExport)
	}
}

// TestIngestLandsEverySpanWhileDBIsDown takes the database away after a key was
// looked up once. The cache answers for it, so a burst loses nothing; a key the
// cache has never seen gets a retryable 503 instead of a 200 that would hide
// the loss.
func TestIngestLandsEverySpanWhileDBIsDown(t *testing.T) {
	const exports, perExport = 30, 4
	h := newStallHarness(t, 2)
	if s := h.export(t, h.keys[0], 0, perExport); s != http.StatusOK {
		t.Fatalf("warm-up answered %d", s)
	}
	h.queue.Drain()

	h.fault.down.Store(true)
	before := h.fault.statements.Load()
	for i := 1; i <= exports; i++ {
		if s := h.export(t, h.keys[0], i, perExport); s != http.StatusOK {
			t.Errorf("export %d answered %d with the database down, want 200", i, s)
		}
	}
	if got := len(h.queue.Drain()); got != exports*perExport {
		t.Errorf("queued %d spans, want %d", got, exports*perExport)
	}
	if n := h.fault.statements.Load() - before; n != 0 {
		t.Errorf("%d statements ran inside the fresh window, want 0", n)
	}

	if s := h.export(t, h.keys[1], 99, perExport); s != http.StatusServiceUnavailable {
		t.Errorf("an unseen key with the database down answered %d, want 503 so the exporter retries", s)
	}
	if got := len(h.queue.Drain()); got != 0 {
		t.Errorf("queued %d spans from a refused export, want 0", got)
	}
}
