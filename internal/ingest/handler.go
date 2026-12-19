package ingest

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/wiebe-xyz/spanbarn/internal/livetail"
	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/observability"
	"github.com/wiebe-xyz/spanbarn/internal/spanexit"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

var tracer = otel.Tracer("spanbarn/ingest")

// DefaultFlushInterval is the default interval between queue-to-spool flushes.
const DefaultFlushInterval = 5 * time.Millisecond

// Handler ties the in-memory queue to the durable spool.
// It runs a background goroutine that periodically drains the queue
// and writes the records to the spool file.
type Handler struct {
	queue         *Queue
	spool         *spool.Spool
	flushInterval time.Duration
	logger        *slog.Logger
	broadcaster   *livetail.Broadcaster
	exits         atomic.Pointer[spanexit.Counter]
	// spoolFailedAt is the unix nanosecond time of the last refused spool
	// write, 0 once a write has succeeded since.
	spoolFailedAt atomic.Int64

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewHandler creates a new ingest handler.
func NewHandler(queue *Queue, sp *spool.Spool, flushInterval time.Duration, logger *slog.Logger) *Handler {
	if flushInterval <= 0 {
		flushInterval = DefaultFlushInterval
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		queue:         queue,
		spool:         sp,
		flushInterval: flushInterval,
		logger:        logger,
		broadcaster:   livetail.NewBroadcaster(),
	}
}

// SetExits makes the handler count the spans it drops: a full queue, and a
// queue flush the spool refused (#671).
func (h *Handler) SetExits(c *spanexit.Counter) { h.exits.Store(c) }

// Broadcaster returns the live tail broadcaster for SSE streaming.
func (h *Handler) Broadcaster() *livetail.Broadcaster {
	return h.broadcaster
}

// Start begins the background flush goroutine.
func (h *Handler) Start(ctx context.Context) {
	ctx, h.cancel = context.WithCancel(ctx)
	h.wg.Add(1)
	observability.SafeGo("ingest-flush", nil, func() { h.flushLoop(ctx) })
}

// Enqueue delegates to the underlying queue and publishes to live tail. A full
// queue drops the record, and the drop is counted here because the callers take
// the span and move on.
func (h *Handler) Enqueue(record model.SpanRecord) bool {
	h.broadcaster.Publish(record)
	ok := h.queue.Enqueue(record)
	if !ok {
		h.exits.Load().AddIDs(spanexit.IngestQueueFull, []string{record.TraceID})
	}
	return ok
}

// Stop cancels the background goroutine and flushes remaining items.
func (h *Handler) Stop() {
	if h.cancel != nil {
		h.cancel()
	}
	h.wg.Wait()

	// Final flush of any remaining items.
	h.flush()
}

func (h *Handler) flushLoop(ctx context.Context) {
	defer h.wg.Done()
	ticker := time.NewTicker(h.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.flush()
		}
	}
}

func (h *Handler) flush() {
	records := h.queue.Drain()
	if len(records) == 0 {
		return
	}
	_, span := tracer.Start(context.Background(), "ingest.flush_to_spool")
	span.SetAttributes(attribute.Int("record_count", len(records)))
	err := h.spool.Write(records)
	if err != nil {
		h.spoolFailedAt.Store(time.Now().UnixNano())
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		h.logger.Error("failed to flush queue to spool", "count", len(records), "error", err)
		h.exits.Load().AddSpans(spanexit.SpoolWriteFailed, records)
	} else {
		h.spoolFailedAt.Store(0)
	}
	span.End()
}

const (
	// congestedFillPercent is the queue fill at which the handler refuses new
	// batches. The trace buffer still holds spans it will release into the queue
	// later, so refusing at 80% leaves room for them.
	congestedFillPercent = 80
	// spoolFailureHold is how long a failed spool write keeps the handler
	// refusing batches; the next successful write clears it earlier.
	spoolFailureHold = 30 * time.Second
)

// Congested reports whether the handler cannot take more spans without
// dropping some: the queue is at 80% of its capacity, or the spool refused its
// last write less than 30 s ago. The API answers 503 with Retry-After while it
// holds, so the exporter keeps the batch and retries (#769).
func (h *Handler) Congested() bool {
	if h.queue.Len()*100 >= h.queue.Capacity()*congestedFillPercent {
		return true
	}
	failed := h.spoolFailedAt.Load()
	return failed != 0 && time.Since(time.Unix(0, failed)) < spoolFailureHold
}
