package forward

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

const waitFor = 10 * time.Second

// start runs run in a goroutine and returns a stop that cancels it and waits
// for it to return.
func start(t *testing.T, run func(context.Context)) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(waitFor):
				t.Fatal("forwarder did not stop after its context ended")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(waitFor):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// cursorMoves waits until the spool's saved cursor is past 0. Run saves it
// after the writer has answered, so a test that stops the forwarder right after
// the request would cancel the save.
func cursorMoves(t *testing.T, sp *spool.Spool) int64 {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for time.Now().Before(deadline) {
		if c, err := sp.LoadCursor(); err == nil && c > 0 {
			return c
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the cursor never moved")
	return 0
}

// writer is a fake writer endpoint. It answers each POST with the next status
// in statuses (the last one repeats) and reports what it received.
type writer struct {
	srv      *httptest.Server
	mu       sync.Mutex
	statuses []int
	calls    int
	batches  chan []model.SpanRecord
	headers  chan http.Header
	paths    chan string
}

func newWriter(t *testing.T, statuses ...int) *writer {
	t.Helper()
	w := &writer{
		statuses: statuses,
		batches:  make(chan []model.SpanRecord, 16),
		headers:  make(chan http.Header, 16),
		paths:    make(chan string, 16),
	}
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var recs []model.SpanRecord
		_ = json.Unmarshal(body, &recs)
		w.mu.Lock()
		i := min(w.calls, len(w.statuses)-1)
		w.calls++
		w.mu.Unlock()
		w.paths <- r.URL.Path
		w.headers <- r.Header.Clone()
		w.batches <- recs
		rw.WriteHeader(w.statuses[i])
	}))
	t.Cleanup(w.srv.Close)
	return w
}

// A batch that reaches the writer is not sent again, and the cursor moves past
// it so a restart resumes after it.
func TestForwarderDeliversTheSpoolAndSavesTheCursor(t *testing.T) {
	sp := spoolWith(t, 3)
	w := newWriter(t, http.StatusAccepted)
	f := New(sp, w.srv.URL, "secret", quiet())
	stop := start(t, f.Run)

	got := recv(t, w.batches, "the first batch")
	if len(got) != 3 || got[0].Name != "op" {
		t.Fatalf("batch %+v", got)
	}
	if p := recv(t, w.paths, "the request path"); p != "/internal/v1/ingest" {
		t.Fatalf("path %q", p)
	}
	if auth := recv(t, w.headers, "the request headers").Get("Authorization"); auth != "Bearer secret" {
		t.Fatalf("Authorization %q", auth)
	}
	cursor := cursorMoves(t, sp)
	stop()

	if recs, _, _ := sp.Read(cursor, 10); len(recs) != 0 {
		t.Fatalf("%d records left after the cursor", len(recs))
	}
}

// A writer that refuses the batch keeps it in the spool: the next attempt
// sends the same records and only a success moves the cursor.
func TestForwarderRetriesARefusedBatchWithoutLosingIt(t *testing.T) {
	sp := spoolWith(t, 2)
	w := newWriter(t, http.StatusInternalServerError, http.StatusAccepted)
	f := New(sp, w.srv.URL, "", quiet())
	stop := start(t, f.Run)

	first := recv(t, w.batches, "the refused batch")
	if cursor, _ := sp.LoadCursor(); cursor != 0 {
		t.Fatalf("cursor moved to %d after a refused batch", cursor)
	}
	second := recv(t, w.batches, "the retried batch")
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("batches of %d and %d records, want 2 and 2", len(first), len(second))
	}
	cursorMoves(t, sp)
	stop()
}

func TestForwarderSendsNoAuthorizationWithoutAKey(t *testing.T) {
	sp := spoolWith(t, 1)
	w := newWriter(t, http.StatusAccepted)
	start(t, New(sp, w.srv.URL, "", quiet()).Run)
	recv(t, w.batches, "the batch")
	if auth := recv(t, w.headers, "the headers").Get("Authorization"); auth != "" {
		t.Fatalf("Authorization %q without an API key", auth)
	}
}

func TestForwarderResumesFromTheSavedCursor(t *testing.T) {
	sp := spoolWith(t, 4)
	_, cursor, err := sp.Read(0, 3) // the first three were delivered before a restart
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.SaveCursor(cursor); err != nil {
		t.Fatal(err)
	}
	w := newWriter(t, http.StatusAccepted)
	start(t, New(sp, w.srv.URL, "", quiet()).Run)
	if got := recv(t, w.batches, "the batch"); len(got) != 1 {
		t.Fatalf("sent %d records, want only the one after the cursor", len(got))
	}
}

func TestForwarderSendReportsAWriterThatIsDown(t *testing.T) {
	w := newWriter(t, http.StatusAccepted)
	url := w.srv.URL
	w.srv.Close()
	f := New(spoolWith(t, 1), url, "", quiet())
	if err := f.send(context.Background(), []model.SpanRecord{{Name: "x"}}); err == nil {
		t.Fatal("send to a closed server succeeded")
	}
}

func TestForwarderSendOnlyAcceptsA202(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadRequest, http.StatusServiceUnavailable} {
		w := newWriter(t, status)
		f := New(spoolWith(t, 1), w.srv.URL, "", quiet())
		if err := f.send(context.Background(), []model.SpanRecord{{Name: "x"}}); err == nil {
			t.Fatalf("status %d was treated as delivered", status)
		}
	}
}

// publisher is a thread-safe publisher that reports each attempt.
type publisher struct {
	mu       sync.Mutex
	failures int // attempts to fail before one succeeds
	attempts chan int
	got      []model.SpanRecord
}

func (p *publisher) Publish(_ context.Context, records []model.SpanRecord) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failures > 0 {
		p.failures--
		p.attempts <- len(records)
		return errors.New("redis unavailable")
	}
	p.got = append(p.got, records...)
	p.attempts <- len(records)
	return nil
}

func TestRedisForwarderRunPublishesAndSavesTheCursor(t *testing.T) {
	sp := spoolWith(t, 5)
	pub := &publisher{attempts: make(chan int, 16)}
	f := &RedisForwarder{spool: sp, queue: pub, logger: quiet()}
	stop := start(t, f.Run)

	if n := recv(t, pub.attempts, "a publish"); n != 5 {
		t.Fatalf("published %d records, want 5", n)
	}
	cursor := cursorMoves(t, sp)
	stop()
	if recs, _, _ := sp.Read(cursor, 10); len(recs) != 0 {
		t.Fatalf("cursor %d leaves %d records", cursor, len(recs))
	}
}

// A failed publish keeps the batch: the next tick sends the same records, and
// the cursor moves only once one goes through.
func TestRedisForwarderRunRetriesAFailedPublish(t *testing.T) {
	sp := spoolWith(t, 3)
	pub := &publisher{failures: 1, attempts: make(chan int, 16)}
	f := &RedisForwarder{spool: sp, queue: pub, logger: quiet()}
	stop := start(t, f.Run)

	if n := recv(t, pub.attempts, "the failed publish"); n != 3 {
		t.Fatalf("first attempt had %d records", n)
	}
	if cursor, _ := sp.LoadCursor(); cursor != 0 {
		t.Fatalf("cursor moved to %d after a failed publish", cursor)
	}
	if n := recv(t, pub.attempts, "the retry"); n != 3 {
		t.Fatalf("retry had %d records, want the same 3", n)
	}
	cursorMoves(t, sp)
	stop()
	pub.mu.Lock()
	defer pub.mu.Unlock()
	if len(pub.got) != 3 {
		t.Fatalf("%d records published, want 3 and no duplicates", len(pub.got))
	}
}

// A shutdown during the retry wait ends Run at once instead of after the delay.
func TestRedisForwarderRunStopsDuringTheRetryWait(t *testing.T) {
	sp := spoolWith(t, 1)
	pub := &publisher{failures: 1 << 20, attempts: make(chan int, 1<<10)}
	f := &RedisForwarder{spool: sp, queue: pub, logger: quiet()}
	stop := start(t, f.Run)
	recv(t, pub.attempts, "the failed publish")
	stop() // fails the test if Run does not return within waitFor
}

func TestRedisForwarderRunResumesFromTheSavedCursor(t *testing.T) {
	sp := spoolWith(t, 4)
	_, cursor, _ := sp.Read(0, 3)
	if err := sp.SaveCursor(cursor); err != nil {
		t.Fatal(err)
	}
	pub := &publisher{attempts: make(chan int, 16)}
	start(t, (&RedisForwarder{spool: sp, queue: pub, logger: quiet()}).Run)
	if n := recv(t, pub.attempts, "a publish"); n != 1 {
		t.Fatalf("published %d records, want the one after the cursor", n)
	}
}

func TestNewRedisForwarderDefaultsTheLogger(t *testing.T) {
	sp, err := spool.NewSpool(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Close() })
	f := NewRedisForwarder(sp, nil, nil)
	if f.logger == nil || f.spool != sp {
		t.Fatalf("forwarder %+v", f)
	}
}

func TestSetLedgerCountsDroppedSpans(t *testing.T) {
	f, tally, _ := droppingForwarder(t, 4)
	f.ledger = nil
	f.SetLedger(tally)
	if _, _, err := f.forwardBatch(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if got := failedSpans(t, tally); got != 4 {
		t.Fatalf("ledger counted %d failed spans, want 4", got)
	}
}

// A shutdown during the retry wait ends Run at once. The wait used to be a
// plain sleep, so a stop could lag by up to the 30 s retry cap.
func TestForwarderRunStopsDuringTheRetryWait(t *testing.T) {
	sp := spoolWith(t, 1)
	w := newWriter(t, http.StatusInternalServerError)
	stop := start(t, New(sp, w.srv.URL, "", quiet()).Run)
	recv(t, w.batches, "the refused batch")
	began := time.Now()
	stop()
	if d := time.Since(began); d > 3*time.Second {
		t.Fatalf("Run took %v to stop", d)
	}
}
