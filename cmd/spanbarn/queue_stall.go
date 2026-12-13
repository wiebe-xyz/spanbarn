package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
)

// queueStallThresholds is when a stall on the node under the queue Redis counts
// as out of hand, from SPANBARN_QUEUE_STALL_MS and
// SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR.
func queueStallThresholds(cfg config.Config) queue.StallThresholds {
	return queue.StallThresholds{
		MaxRoundTrip:    time.Duration(cfg.Queue.StallMS) * time.Millisecond,
		TimeoutsPerHour: int64(cfg.Queue.StallTimeoutsPerHour),
	}
}

// startQueueStallWatch files one BugBarn ERROR an hour while the queue client
// sees stalls over the thresholds, and registers the two self-metrics that show
// the same numbers below them: spanbarn.queue.roundtrip_max_ms (slowest
// non-blocking command in the last 5 minutes) and spanbarn.queue.timeouts_1h.
func startQueueStallWatch(ctx context.Context, wg *sync.WaitGroup, cfg config.Config, rec *selfmetrics.Recorder, q *queue.RedisQueue, logger *slog.Logger) {
	rec.RegisterGauge("spanbarn.queue.roundtrip_max_ms", nil, func() float64 {
		return float64(q.Recent(time.Now(), 5*time.Minute).MaxMs)
	})
	rec.RegisterGauge("spanbarn.queue.timeouts_1h", nil, func() float64 {
		return float64(q.Recent(time.Now(), time.Hour).Timeouts)
	})
	watch := queue.NewStallWatch(q, queueStallThresholds(cfg), logger)
	safeGo("queue-stall-watch", wg, func() { watch.Run(ctx) })
}
