package spanexit

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

func testCounter(t *testing.T) (*Counter, *bytes.Buffer, *time.Time) {
	t.Helper()
	var out bytes.Buffer
	c := New(slog.New(slog.NewTextHandler(&out, nil)))
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	c.clock = func() time.Time { return now }
	return c, &out, &now
}

func spans(traces ...string) []model.SpanRecord {
	out := make([]model.SpanRecord, len(traces))
	for i, id := range traces {
		out[i] = model.SpanRecord{TraceID: id}
	}
	return out
}

func TestFirstDropLogsAtOnceWithSpanAndTraceCounts(t *testing.T) {
	c, out, _ := testCounter(t)
	c.AddSpans(IngestQueueFull, spans("a", "a", "b"))

	line := out.String()
	for _, want := range []string{"reason=ingest_queue_full", "spans=3", "traces=2", "total_spans=3"} {
		if !strings.Contains(line, want) {
			t.Errorf("log %q lacks %q", line, want)
		}
	}
	if got := c.Total(IngestQueueFull); got.Spans != 3 || got.Traces != 2 {
		t.Errorf("total = %+v, want 3 spans in 2 traces", got)
	}
}

func TestDropsInsideTheIntervalWaitForTheNextLine(t *testing.T) {
	c, out, now := testCounter(t)
	c.AddSpans(WriteFailed, spans("a"))
	out.Reset()

	*now = now.Add(2 * time.Second)
	c.AddSpans(WriteFailed, spans("b", "c"))
	if out.Len() != 0 {
		t.Fatalf("logged inside the interval: %q", out.String())
	}
	if got := c.Total(WriteFailed); got.Spans != 3 {
		t.Errorf("total = %+v, want pending spans included", got)
	}

	*now = now.Add(logInterval)
	c.Flush()
	if !strings.Contains(out.String(), "spans=2 traces=2") || !strings.Contains(out.String(), "total_spans=3") {
		t.Errorf("flush line = %q, want the 2 pending spans and total 3", out.String())
	}
}

func TestReasonsLogApart(t *testing.T) {
	c, out, _ := testCounter(t)
	c.AddSpans(IngestQueueFull, spans("a"))
	c.AddSpans(PublishDropped, spans("b"))
	if n := strings.Count(out.String(), "span exit"); n != 2 {
		t.Errorf("log lines = %d, want one per reason", n)
	}
}

func TestBytesAreCountedWithoutSpans(t *testing.T) {
	c, out, _ := testCounter(t)
	c.AddBytes(SpoolOverwritten, 64<<20)
	if got := c.Total(SpoolOverwritten); got.Bytes != 64<<20 || got.Spans != 0 {
		t.Errorf("total = %+v", got)
	}
	if !strings.Contains(out.String(), "reason=spool_overwritten") {
		t.Errorf("log %q lacks the reason", out.String())
	}
}

func TestRunLogsPendingWhenTheContextEnds(t *testing.T) {
	c, out, now := testCounter(t)
	c.AddSpans(RequeueLost, spans("a"))
	*now = now.Add(time.Second)
	c.AddSpans(RequeueLost, spans("b"))
	out.Reset()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Run(ctx)
	if !strings.Contains(out.String(), "spans=1") {
		t.Errorf("final flush = %q, want the pending span", out.String())
	}
}

func TestNilCounterCountsNothing(t *testing.T) {
	var c *Counter
	c.AddSpans(WriteFailed, spans("a"))
	c.AddBytes(SpoolOverwritten, 1)
	c.Flush()
	if got := c.Total(WriteFailed); got != (Totals{}) {
		t.Errorf("total = %+v", got)
	}
}
