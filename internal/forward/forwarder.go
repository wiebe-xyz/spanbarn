package forward

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/spanexit"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

var tracer = otel.Tracer("spanbarn/forward")

const (
	defaultBatchSize    = 500
	defaultTickInterval = 1 * time.Second
	maxRetryDelay       = 30 * time.Second

	// dropReportInterval caps the queue-full ERROR at one line per pod per
	// minute, so an hour at maxmemory files 60 BugBarn events per pod.
	dropReportInterval = time.Minute
)

// Forwarder reads SpanRecords from a spool and POSTs them to a writer endpoint.
type Forwarder struct {
	spool     *spool.Spool
	writerURL string
	apiKey    string
	client    *http.Client
	logger    *slog.Logger
}

// New creates a Forwarder that reads from sp and forwards to writerURL.
func New(sp *spool.Spool, writerURL, apiKey string, logger *slog.Logger) *Forwarder {
	return &Forwarder{
		spool:     sp,
		writerURL: writerURL,
		apiKey:    apiKey,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		logger: logger,
	}
}

// Run starts the forwarding loop until ctx is cancelled.
func (f *Forwarder) Run(ctx context.Context) {
	cursor, err := f.spool.LoadCursor()
	if err != nil {
		f.logger.Warn("failed to load cursor, starting from 0", "error", err)
	}

	ticker := time.NewTicker(defaultTickInterval)
	defer ticker.Stop()

	retryDelay := time.Duration(0)

	for {
		select {
		case <-ctx.Done():
			f.logger.Info("forwarder stopped")
			return
		case <-ticker.C:
			if retryDelay > 0 {
				select {
				case <-ctx.Done():
					f.logger.Info("forwarder stopped")
					return
				case <-time.After(retryDelay):
				}
			}

			records, newCursor, err := f.spool.Read(cursor, defaultBatchSize)
			if err != nil {
				f.logger.Error("spool read failed", "error", err)
				continue
			}
			if len(records) == 0 {
				retryDelay = 0
				continue
			}

			if err := f.send(ctx, records); err != nil {
				f.logger.Error("forward failed, will retry", "error", err, "count", len(records))
				retryDelay = min(retryDelay*2+time.Second, maxRetryDelay)
				continue
			}

			retryDelay = 0
			cursor = newCursor
			if err := f.spool.SaveCursor(cursor); err != nil {
				f.logger.Error("failed to save cursor", "error", err)
			}
		}
	}
}

// spanPublisher is the part of *queue.RedisQueue the RedisForwarder uses.
type spanPublisher interface {
	Publish(ctx context.Context, records []model.SpanRecord) error
}

// RedisForwarder reads SpanRecords from a spool and publishes them to a Redis
// write queue. The file spool acts as the durability anchor: the cursor
// advances only after a successful Publish, so a Redis outage causes the spool
// to accumulate without losing data.
type RedisForwarder struct {
	spool  *spool.Spool
	queue  spanPublisher
	logger *slog.Logger
	ledger *spanledger.Tally
	exits  *spanexit.Counter

	// Drops not logged yet. Run and then Drain use these from one goroutine.
	droppedBatches int64
	droppedSpans   int64
	lastDropCause  error
	lastDropReport time.Time

	failures publishFailures
	// now is the clock; nil reads time.Now. Tests set it.
	now func() time.Time
}

// SetLedger makes the forwarder count the spans it drops. Call it before Run.
func (f *RedisForwarder) SetLedger(t *spanledger.Tally) { f.ledger = t }

// SetExits makes the forwarder count what it drops and what the shutdown drain
// leaves behind (#671). Call it before Run.
func (f *RedisForwarder) SetExits(c *spanexit.Counter) { f.exits = c }

// NewRedisForwarder creates a RedisForwarder that drains sp into q.
func NewRedisForwarder(sp *spool.Spool, q *queue.RedisQueue, logger *slog.Logger) *RedisForwarder {
	if logger == nil {
		logger = slog.Default()
	}
	return &RedisForwarder{spool: sp, queue: q, logger: logger}
}

// Run starts the forwarding loop until ctx is cancelled.
func (f *RedisForwarder) Run(ctx context.Context) {
	cursor, err := f.spool.LoadCursor()
	if err != nil {
		f.logger.Warn("redis forwarder: failed to load cursor, starting from 0", "error", err)
	}

	ticker := time.NewTicker(defaultTickInterval)
	defer ticker.Stop()

	retryDelay := time.Duration(0)

	for {
		select {
		case <-ctx.Done():
			f.logger.Info("redis forwarder stopped")
			return
		case <-ticker.C:
			if retryDelay > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(retryDelay):
				}
			}

			next, _, err := f.forwardBatch(ctx, cursor)
			if err != nil {
				retryDelay = min(retryDelay*2+time.Second, maxRetryDelay)
				continue
			}
			retryDelay = 0
			cursor = next
		}
	}
}

// Drain publishes what is left in the spool and returns once the spool is
// empty, a publish fails or ctx ends. Shutdown calls it after Run has stopped
// and the ingest handler has written its last spans: the reader's spool is on
// the pod's own disk, so whatever is still in it when the pod goes is lost.
func (f *RedisForwarder) Drain(ctx context.Context) (int, error) {
	defer func() { f.reportDrops(time.Now(), true) }()
	cursor, err := f.spool.LoadCursor()
	if err != nil {
		return 0, err
	}
	total := 0
	for {
		next, n, err := f.forwardBatch(ctx, cursor)
		if err != nil {
			f.exits.AddBytes(spanexit.ShutdownUnforwarded, f.spool.Unread(cursor))
			return total, err
		}
		if n == 0 {
			return total, nil
		}
		total += n
		cursor = next
	}
}

// forwardBatch publishes the next batch after cursor and saves the new cursor.
// It returns that cursor and the batch size, 0 when the spool has nothing
// after cursor. On error the cursor stays where it was.
func (f *RedisForwarder) forwardBatch(ctx context.Context, cursor int64) (int64, int, error) {
	f.reportDrops(time.Now(), false)
	records, newCursor, err := f.spool.Read(cursor, defaultBatchSize)
	if err != nil {
		f.logger.Error("redis forwarder: spool read failed", "error", err)
		return cursor, 0, err
	}
	if len(records) == 0 {
		return cursor, 0, nil
	}

	pubCtx, cancel := context.WithTimeout(ctx, publishTimeout)
	err = f.queue.Publish(pubCtx, records)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			// Shutdown ended the publish. The cursor stays, so Drain sends the
			// batch; nothing is lost, which is why this is not an ERROR.
			f.logger.Warn("redis forwarder: publish interrupted, the spool keeps the batch", "error", err, "count", len(records))
			return cursor, 0, err
		}
		if !isQueueFullError(err) {
			// The queue client has already retried over 10 s or more, and the
			// spool keeps the batch. Only a failure that lasts reaches ERROR.
			f.logger.Log(ctx, f.failures.failed(f.clock()), "redis forwarder: publish failed, will retry", "error", err, "count", len(records))
			return cursor, 0, err
		}
		// Redis is at maxmemory, so this batch is dropped to shed load. The write
		// contention that caused the backup will resolve faster without unbounded
		// retries piling up.
		f.dropBatch(records, err)
	}

	if attempts, lasted := f.failures.ok(f.clock()); attempts > 0 {
		f.logger.Info("redis forwarder: publish recovered", "failed_attempts", attempts, "lasted", lasted.Round(time.Second).String())
	}
	if err := f.spool.SaveCursor(newCursor); err != nil {
		f.logger.Error("redis forwarder: failed to save cursor", "error", err)
	}
	return newCursor, len(records), nil
}

// dropBatch counts a batch Redis refused. The ledger holds the spans per project
// and bucket, because nothing downstream ever sees them.
func (f *RedisForwarder) dropBatch(records []model.SpanRecord, cause error) {
	f.ledger.AddSpans(spanledger.Failed, records, 1)
	f.exits.AddSpans(spanexit.PublishDropped, records)
	f.droppedBatches++
	f.droppedSpans += int64(len(records))
	f.lastDropCause = cause
	f.reportDrops(time.Now(), false)
}

// reportDrops logs the drops since the last line, at most once per
// dropReportInterval unless force is set. A Redis at maxmemory refuses every
// batch, one per tick, and each ERROR files a BugBarn event.
func (f *RedisForwarder) reportDrops(now time.Time, force bool) {
	if f.droppedBatches == 0 || (!force && now.Sub(f.lastDropReport) < dropReportInterval) {
		return
	}
	f.logger.Error("redis forwarder: queue full, dropped batches",
		"batches", f.droppedBatches, "spans", f.droppedSpans, "error", f.lastDropCause)
	f.droppedBatches, f.droppedSpans, f.lastDropCause = 0, 0, nil
	f.lastDropReport = now
}

func (f *Forwarder) send(ctx context.Context, records []model.SpanRecord) error {
	ctx, span := tracer.Start(ctx, "forward.send")
	span.SetAttributes(attribute.Int("record_count", len(records)))
	defer span.End()

	body, err := json.Marshal(records)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.writerURL+"/internal/v1/ingest", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if f.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+f.apiKey)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("send: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)

	if resp.StatusCode != http.StatusAccepted {
		err := fmt.Errorf("writer returned %d", resp.StatusCode)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}

	return nil
}

// isQueueFullError reports whether err indicates Redis rejected the write due
// to maxmemory exhaustion. In that case the caller should drop the batch rather
// than retrying, so the backlog doesn't grow unboundedly.
func isQueueFullError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "OOM") || strings.Contains(s, "maxmemory")
}
