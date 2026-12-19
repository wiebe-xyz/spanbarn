package ingest

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

func newCongestionHandler(t *testing.T, capacity int) (*Handler, *spool.Spool) {
	t.Helper()
	sp, err := spool.NewSpool(t.TempDir(), spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Close() })
	return NewHandler(NewQueue(capacity), sp, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil))), sp
}

// The handler refuses new batches from 80% queue fill, while the trace buffer
// can still release spans into the room left (#769).
func TestHandlerIsCongestedFromEightyPercentQueueFill(t *testing.T) {
	h, _ := newCongestionHandler(t, 10)
	for i := 0; i < 7; i++ {
		h.Enqueue(model.SpanRecord{TraceID: "t"})
	}
	if h.Congested() {
		t.Error("congested at 70% fill, want room")
	}
	h.Enqueue(model.SpanRecord{TraceID: "t"})
	if !h.Congested() {
		t.Error("not congested at 80% fill")
	}
	h.flush()
	if h.Congested() {
		t.Error("still congested after the queue drained into the spool")
	}
}

// A spool that refused its last write keeps the handler congested for 30 s, and
// the next good write clears it.
func TestHandlerIsCongestedAfterASpoolWriteFailure(t *testing.T) {
	h, sp := newCongestionHandler(t, 10)
	h.Enqueue(model.SpanRecord{TraceID: "a"})
	if err := sp.Close(); err != nil {
		t.Fatal(err)
	}
	h.flush()
	if !h.Congested() {
		t.Fatal("not congested right after the spool refused a write")
	}

	h.spoolFailedAt.Store(time.Now().Add(-spoolFailureHold - time.Second).UnixNano())
	if h.Congested() {
		t.Error("still congested 30 s after the failure")
	}

	good, _ := newCongestionHandler(t, 10)
	good.spoolFailedAt.Store(time.Now().UnixNano())
	good.Enqueue(model.SpanRecord{TraceID: "b"})
	good.flush()
	if good.Congested() {
		t.Error("a successful spool write left the handler congested")
	}
}
