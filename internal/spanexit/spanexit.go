// Package spanexit counts the spans that leave the pipeline without being
// written, by the point where they leave. The span ledger shows that a bucket
// lost spans; these counters and their log lines show where, in the pod that
// still holds the evidence (#671).
package spanexit

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

// Reason names a point where spans can leave the pipeline.
type Reason string

const (
	// IngestQueueFull: the reader's in-memory queue was full when a span arrived,
	// because the flush to the spool had stalled.
	IngestQueueFull Reason = "ingest_queue_full"
	// SpoolWriteFailed: writing a queue flush to the spool file failed.
	SpoolWriteFailed Reason = "spool_write_failed"
	// SpoolOverwritten: the spool rotated with the previous file still unread, and
	// the newest records were dropped. Counted in bytes.
	SpoolOverwritten Reason = "spool_overwritten"
	// PublishDropped: the write queue refused a batch at its maxmemory.
	PublishDropped Reason = "publish_dropped"
	// ShutdownUnforwarded: the shutdown drain ended with spool records unpublished.
	// Counted in bytes.
	ShutdownUnforwarded Reason = "shutdown_unforwarded"
	// WriteFailed: the writer gave up on a batch after its retries.
	WriteFailed Reason = "write_failed"
	// RequeueLost: the writer could not put a batch back on the queue after a full disk.
	RequeueLost Reason = "requeue_lost"
)

// Reasons lists every reason, for registering a metric per reason up front.
var Reasons = []Reason{
	IngestQueueFull, SpoolWriteFailed, SpoolOverwritten, PublishDropped,
	ShutdownUnforwarded, WriteFailed, RequeueLost,
}

const (
	// logInterval is the shortest time between two log lines of one reason. A
	// stall that drops thousands of spans a second logs once per interval.
	logInterval = 10 * time.Second
	// maxTracked bounds the trace ids remembered per reason between two lines.
	maxTracked = 10000
)

// Totals is what left at one point. Traces counts distinct trace ids per log
// line, so a trace cut off across two lines counts twice. Spans and Traces count what was dropped with
// a known span set; Bytes counts what was dropped as raw file content.
type Totals struct {
	Spans  int64
	Traces int64
	Bytes  int64
}

type window struct {
	spans, bytes int64
	traces       map[string]struct{}
	traceCount   int64
}

// Counter holds the totals per reason and logs each reason at most once per
// interval. A nil Counter counts nothing, so callers need no guard.
type Counter struct {
	logger *slog.Logger
	clock  func() time.Time

	mu      sync.Mutex
	total   map[Reason]Totals
	pending map[Reason]*window
	lastLog map[Reason]time.Time
}

// New returns a Counter that logs to logger.
func New(logger *slog.Logger) *Counter {
	if logger == nil {
		logger = slog.Default()
	}
	return &Counter{
		logger:  logger,
		clock:   time.Now,
		total:   map[Reason]Totals{},
		pending: map[Reason]*window{},
		lastLog: map[Reason]time.Time{},
	}
}

// AddSpans counts spans that left at reason.
func (c *Counter) AddSpans(reason Reason, spans []model.SpanRecord) {
	if c == nil || len(spans) == 0 {
		return
	}
	ids := make([]string, len(spans))
	for i := range spans {
		ids[i] = spans[i].TraceID
	}
	c.AddIDs(reason, ids)
}

// AddIDs counts one span per trace id that left at reason.
func (c *Counter) AddIDs(reason Reason, traceIDs []string) {
	if c == nil || len(traceIDs) == 0 {
		return
	}
	c.mu.Lock()
	w := c.windowLocked(reason)
	w.spans += int64(len(traceIDs))
	for _, id := range traceIDs {
		if _, seen := w.traces[id]; !seen && len(w.traces) < maxTracked {
			w.traces[id] = struct{}{}
			w.traceCount++
		}
	}
	line := c.dueLocked(reason)
	c.mu.Unlock()
	line()
}

// AddBytes counts raw file content that left at reason.
func (c *Counter) AddBytes(reason Reason, n int64) {
	if c == nil || n <= 0 {
		return
	}
	c.mu.Lock()
	c.windowLocked(reason).bytes += n
	line := c.dueLocked(reason)
	c.mu.Unlock()
	line()
}

// Total returns everything counted at reason since start.
func (c *Counter) Total(reason Reason) Totals {
	if c == nil {
		return Totals{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.total[reason]
	if w := c.pending[reason]; w != nil {
		t.Spans += w.spans
		t.Traces += w.traceCount
		t.Bytes += w.bytes
	}
	return t
}

// Run logs what is still pending on a tick, so the last drops of a burst reach
// the log, and once more when ctx ends.
func (c *Counter) Run(ctx context.Context) {
	if c == nil {
		return
	}
	t := time.NewTicker(logInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Flush()
			return
		case <-t.C:
			c.Flush()
		}
	}
}

// Flush logs every reason with counts not yet logged.
func (c *Counter) Flush() {
	if c == nil {
		return
	}
	for _, r := range Reasons {
		c.mu.Lock()
		line := c.logLocked(r)
		c.mu.Unlock()
		line()
	}
}

func (c *Counter) windowLocked(reason Reason) *window {
	w := c.pending[reason]
	if w == nil {
		w = &window{traces: map[string]struct{}{}}
		c.pending[reason] = w
	}
	return w
}

// dueLocked returns the log call when reason has not logged within the interval.
func (c *Counter) dueLocked(reason Reason) func() {
	if c.clock().Sub(c.lastLog[reason]) < logInterval {
		return func() {}
	}
	return c.logLocked(reason)
}

// logLocked moves the pending window into the total and returns the call that
// logs it, to run once the lock is released.
func (c *Counter) logLocked(reason Reason) func() {
	w := c.pending[reason]
	if w == nil || (w.spans == 0 && w.bytes == 0) {
		return func() {}
	}
	delete(c.pending, reason)
	t := c.total[reason]
	t.Spans += w.spans
	t.Traces += w.traceCount
	t.Bytes += w.bytes
	c.total[reason] = t
	c.lastLog[reason] = c.clock()
	logger := c.logger
	return func() {
		logger.Warn("span exit: spans left the pipeline without being written",
			"reason", string(reason), "spans", w.spans, "traces", w.traceCount, "bytes", w.bytes,
			"total_spans", t.Spans, "total_traces", t.Traces, "total_bytes", t.Bytes)
	}
}
