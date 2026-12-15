package ingest

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/spanexit"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

func quietExits() *spanexit.Counter {
	return spanexit.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// A span that meets a full queue is gone, and every caller of Enqueue takes the
// span and moves on, so the handler is where the drop is counted (#671).
func TestHandlerCountsSpansDroppedByAFullQueue(t *testing.T) {
	sp, err := spool.NewSpool(t.TempDir(), spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	exits := quietExits()
	h := NewHandler(NewQueue(2), sp, time.Hour, slog.Default())
	h.SetExits(exits)

	for _, trace := range []string{"a", "a", "b", "c"} {
		h.Enqueue(model.SpanRecord{TraceID: trace})
	}

	got := exits.Total(spanexit.IngestQueueFull)
	if got.Spans != 2 || got.Traces != 2 {
		t.Errorf("full-queue exits = %+v, want 2 spans in 2 traces", got)
	}
}

// A flush the spool refuses drops the spans it held. The ERROR line names the
// count; the counter makes it a series.
func TestHandlerCountsSpansTheSpoolRefused(t *testing.T) {
	sp, err := spool.NewSpool(t.TempDir(), spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	exits := quietExits()
	h := NewHandler(NewQueue(10), sp, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.SetExits(exits)
	h.Enqueue(model.SpanRecord{TraceID: "a"})
	h.Enqueue(model.SpanRecord{TraceID: "b"})
	if err := sp.Close(); err != nil {
		t.Fatal(err)
	}

	h.flush()

	if got := exits.Total(spanexit.SpoolWriteFailed); got.Spans != 2 || got.Traces != 2 {
		t.Errorf("spool-refused exits = %+v, want 2 spans in 2 traces", got)
	}
}
