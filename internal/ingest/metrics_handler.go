package ingest

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

const (
	metricsChannelSize   = 256
	metricsFlushSize     = 500
	metricsFlushInterval = 100 * time.Millisecond
	// metricsPendingMax bounds the records a failed flush keeps for the next
	// one. A queue that times out for a second or two holds back at most this
	// many records; a longer outage drops the oldest beyond it, and that drop is
	// the ERROR line.
	metricsPendingMax = 10000
)

// MetricsRepository is the write-side subset of repository.Repository needed
// by MetricsHandler. Using an interface keeps the handler testable without a DB.
type MetricsRepository interface {
	InsertMetrics(ctx context.Context, recs []model.MetricRecord) error
}

// MetricRollupSink receives every ingested metric data point so it can fold it
// into downsampled rollups. Optional; nil disables rollups.
type MetricRollupSink interface {
	AddMetric(rec model.MetricRecord)
}

// MetricsHandler buffers incoming OTLP metric data points and writes them to
// SQLite in batches. It does not use the spool — losing a flush on crash is
// acceptable for metrics. A flush that fails keeps its records for the next
// flush, up to metricsPendingMax, so a queue restart loses nothing (#422 round,
// SPA-82). A timed-out push may have landed, so a retry can store a raw point
// twice; the rollups are fed on arrival and do not see the retry.
type MetricsHandler struct {
	ch     chan []model.MetricRecord
	repo   MetricsRepository
	sink   MetricRollupSink
	logger *slog.Logger
}

// NewMetricsHandler creates a MetricsHandler ready to call Run.
func NewMetricsHandler(repo MetricsRepository, logger *slog.Logger) *MetricsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &MetricsHandler{
		ch:     make(chan []model.MetricRecord, metricsChannelSize),
		repo:   repo,
		logger: logger,
	}
}

// SetRollupSink registers a sink fed every ingested data point. Call before Run.
func (h *MetricsHandler) SetRollupSink(sink MetricRollupSink) {
	h.sink = sink
}

// feed forwards a batch to the rollup sink, if one is registered.
func (h *MetricsHandler) feed(recs []model.MetricRecord) {
	if h.sink == nil {
		return
	}
	for _, rec := range recs {
		h.sink.AddMetric(rec)
	}
}

// Enqueue adds a batch of metric records to the in-memory channel.
// If the channel is full the batch is dropped and a warning is logged.
func (h *MetricsHandler) Enqueue(recs []model.MetricRecord) {
	if len(recs) == 0 {
		return
	}
	select {
	case h.ch <- recs:
	default:
		h.logger.Warn("metrics channel full, dropping batch", "count", len(recs))
	}
}

// Run drains the channel and writes batches to the repository until ctx is
// cancelled. After cancellation it flushes remaining buffered records before
// returning. Blocks until done — intended for use with safeGo.
func (h *MetricsHandler) Run(ctx context.Context) {
	ticker := time.NewTicker(metricsFlushInterval)
	defer ticker.Stop()

	var pending []model.MetricRecord
	retained := false
	failures := flushFailures{logger: h.logger, msg: "metrics insert failed"}
	defer func() { failures.report(time.Now(), true) }()

	flush := func() {
		failures.report(time.Now(), false)
		if len(pending) == 0 {
			return
		}
		if err := h.repo.InsertMetrics(context.Background(), pending); err != nil {
			retained = true
			if over := len(pending) - metricsPendingMax; over > 0 {
				failures.add(over, err, time.Now())
				pending = append(pending[:0], pending[over:]...)
			}
			return
		}
		if retained {
			h.logger.Warn("metrics insert recovered after a failed flush", "count", len(pending))
			retained = false
		}
		pending = pending[:0]
	}

	for {
		select {
		case recs := <-h.ch:
			h.feed(recs)
			pending = append(pending, recs...)
			if len(pending) >= metricsFlushSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-ctx.Done():
			// Drain buffered batches before returning.
			for {
				select {
				case recs := <-h.ch:
					h.feed(recs)
					pending = append(pending, recs...)
				default:
					flush()
					if len(pending) > 0 {
						failures.add(len(pending), errors.New("flush failed at shutdown"), time.Now())
					}
					return
				}
			}
		}
	}
}
