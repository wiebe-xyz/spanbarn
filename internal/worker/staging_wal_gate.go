package worker

import (
	"context"
	"time"
)

// DefaultPauseAtWALBytes is the write-ahead log size at which the staging
// flush stops writing until a checkpoint has truncated the log. The flush adds
// to the WAL faster than the checkpoint can fold it back, and on 2026-12-23 the
// log grew to 6.5 GB on a 41 GB volume. A checkpoint copies pages into the
// database file before it truncates, so it needs free room of its own; a log
// that outgrows the free space can never be checkpointed.
const DefaultPauseAtWALBytes = 1 << 30

// walPauseLogEvery limits the pause message to one line per interval.
const walPauseLogEvery = time.Minute

// DefaultMaxWALPause is the longest the flush waits for a checkpoint. A read
// that stays open keeps the log from being truncated however long the flush
// waits: on 2026-12-24 a row count after a restart did, and nothing new became
// readable. Past this the flush runs walOverdueBatches a tick.
const DefaultMaxWALPause = 10 * time.Minute

// walOverdueBatches is one batch from each end of the backlog.
const walOverdueBatches = 2

// flushBatches is how many batches this tick may write: none while it waits for
// a checkpoint, walOverdueBatches once it has waited past MaxWALPause. An
// unreadable log size lets the flush run: the disk gate and the staging cap
// still apply.
func (f *StagingFlusher) flushBatches(ctx context.Context) int {
	if f.cfg.WALBytes == nil || f.cfg.PauseAtWALBytes <= 0 {
		return maxFlushIterationsPerTick
	}
	size, ok := f.cfg.WALBytes(ctx)
	if !ok || size < f.cfg.PauseAtWALBytes {
		f.walPausedSince = time.Time{}
		return maxFlushIterationsPerTick
	}
	if f.walPausedSince.IsZero() {
		f.walPausedSince = time.Now()
	}
	batches, msg := 0, "staging flush paused until a checkpoint truncates the write-ahead log"
	if time.Since(f.walPausedSince) >= f.cfg.MaxWALPause {
		batches, msg = walOverdueBatches, "staging flush runs in small batches: the write-ahead log has not been truncated within the longest pause"
	}
	if time.Since(f.lastWALPause) >= walPauseLogEvery {
		f.lastWALPause = time.Now()
		f.logger.Warn(msg, "wal_bytes", size, "pause_at_bytes", f.cfg.PauseAtWALBytes,
			"paused_s", int(time.Since(f.walPausedSince).Seconds()))
	}
	return batches
}

// flushTick processes ready traces, capped per tick so the flush yields the
// single connection back to staging inserts. It reports false when the context
// ended and the loop must stop.
func (f *StagingFlusher) flushTick(ctx context.Context) bool {
	batches := f.flushBatches(ctx)
	for i := 0; i < batches; i++ {
		// Every second batch starts from the newest rows, so fresh traces stay
		// readable while the flush works through a backlog (#780).
		newest := i%2 == 1
		pick := f.reader.ReadyStagingTraceIDs
		if newest {
			pick = f.reader.ReadyNewestStagingTraceIDs
		}
		n, err := f.flushFrom(ctx, pick)
		if err != nil {
			if ctx.Err() != nil {
				return false
			}
			f.logger.Error("staging flush error", "error", err)
			break
		}
		// Only the oldest end says whether the flush has caught up: the newest
		// rows can yield a short batch while a backlog waits.
		if !newest && n < f.cfg.BatchTraces {
			break // caught up
		}
	}
	return true
}
