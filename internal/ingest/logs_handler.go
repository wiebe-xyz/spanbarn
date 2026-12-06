package ingest

import (
	"context"
	"log/slog"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

const (
	logsChannelSize   = 256
	logsFlushSize     = 500
	logsFlushInterval = 100 * time.Millisecond
	// logsPendingMax bounds the records a failed flush keeps for the next one.
	// A queue that times out for a second or two holds back at most this many
	// records; a longer outage drops the oldest beyond it, and that drop is the
	// ERROR line.
	logsPendingMax = 10000
)

// LogsRepository is the write-side subset needed by LogsHandler.
type LogsRepository interface {
	InsertLogs(ctx context.Context, recs []model.LogRecord) error
}

// LogsHandler buffers incoming OTLP log records and writes them to SQLite in
// batches. No spool: a crash loses the buffered records. A flush that fails
// keeps its records for the next flush, up to logsPendingMax, so one queue
// timeout loses nothing. A timed-out push may have landed, so a retry can store
// a record twice; a duplicate log line costs less than a lost one.
type LogsHandler struct {
	ch     chan []model.LogRecord
	repo   LogsRepository
	logger *slog.Logger
}

// NewLogsHandler creates a LogsHandler ready to call Run.
func NewLogsHandler(repo LogsRepository, logger *slog.Logger) *LogsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &LogsHandler{
		ch:     make(chan []model.LogRecord, logsChannelSize),
		repo:   repo,
		logger: logger,
	}
}

// Enqueue adds a batch of log records to the in-memory channel.
// If the channel is full the batch is dropped and a warning is logged.
func (h *LogsHandler) Enqueue(recs []model.LogRecord) {
	if len(recs) == 0 {
		return
	}
	select {
	case h.ch <- recs:
	default:
		h.logger.Warn("logs channel full, dropping batch", "count", len(recs))
	}
}

// Run drains the channel and writes batches to the repository until ctx is
// cancelled. After cancellation it flushes remaining buffered records before
// returning. Blocks until done — intended for use with safeGo.
func (h *LogsHandler) Run(ctx context.Context) {
	ticker := time.NewTicker(logsFlushInterval)
	defer ticker.Stop()

	batch := newRetainedBatch("logs", logsPendingMax, h.logger, h.repo.InsertLogs)

	for {
		select {
		case recs := <-h.ch:
			batch.add(recs)
			if batch.size() >= logsFlushSize {
				batch.flush()
			}
		case <-ticker.C:
			batch.flush()
		case <-ctx.Done():
			// Drain buffered batches before returning.
			for {
				select {
				case recs := <-h.ch:
					batch.add(recs)
				default:
					batch.finish()
					return
				}
			}
		}
	}
}
