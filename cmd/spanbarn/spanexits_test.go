package main

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/spanexit"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// Every exit point is a series from the first report, so a flat zero shows that
// the point is watched, and a reason added to the package is not left out.
func TestSpanExitMetricsCoverEveryReason(t *testing.T) {
	rec := selfmetrics.NewRecorder()
	exits := spanexit.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	registerSpanExitMetrics(rec, exits)
	exits.AddIDs(spanexit.WriteFailed, []string{"a", "a", "b"})
	exits.AddBytes(spanexit.SpoolOverwritten, 4096)

	got := map[string]float64{}
	for _, r := range rec.Readings() {
		got[r.Name+"{"+r.Attrs["reason"]+"}"] = r.Value
	}
	for _, r := range spanexit.Reasons {
		name := "spanbarn.span.exit.spans"
		if byteReasons[r] {
			name = "spanbarn.span.exit.bytes"
		}
		if _, ok := got[name+"{"+string(r)+"}"]; !ok {
			t.Errorf("no series %s for reason %s", name, r)
		}
	}
	if got["spanbarn.span.exit.spans{write_failed}"] != 3 || got["spanbarn.span.exit.traces{write_failed}"] != 2 {
		t.Errorf("write_failed = %v spans, %v traces, want 3 and 2",
			got["spanbarn.span.exit.spans{write_failed}"], got["spanbarn.span.exit.traces{write_failed}"])
	}
	if got["spanbarn.span.exit.bytes{spool_overwritten}"] != 4096 {
		t.Errorf("spool_overwritten bytes = %v, want 4096", got["spanbarn.span.exit.bytes{spool_overwritten}"])
	}
}

// attachSpanExits is what the reader, ingest and standalone modes call: after
// it, a full queue and a spool rotation over an unread file both count.
func TestAttachSpanExitsCountsTheQueueAndTheSpool(t *testing.T) {
	sp, err := spool.NewSpool(t.TempDir(), 200)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	exits := spanexit.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	h := ingest.NewHandler(ingest.NewQueue(1), sp, time.Hour, slog.Default())
	attachSpanExits(exits, h, sp)

	h.Enqueue(model.SpanRecord{TraceID: "a"})
	h.Enqueue(model.SpanRecord{TraceID: "b"})
	if got := exits.Total(spanexit.IngestQueueFull); got.Spans != 1 {
		t.Errorf("queue exits = %+v, want 1 span", got)
	}

	rec := make([]model.SpanRecord, 4)
	for i := 0; i < 3; i++ {
		if err := sp.Write(rec); err != nil {
			t.Fatal(err)
		}
	}
	if got := exits.Total(spanexit.SpoolOverwritten); got.Bytes == 0 {
		t.Errorf("spool exits = %+v, want the dropped bytes", got)
	}
}
