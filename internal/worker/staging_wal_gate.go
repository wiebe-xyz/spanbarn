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

// walPaused reports whether the flush must wait for a checkpoint. An unreadable
// log size lets the flush run: the disk gate and the staging cap still apply.
func (f *StagingFlusher) walPaused(ctx context.Context) bool {
	if f.cfg.WALBytes == nil || f.cfg.PauseAtWALBytes <= 0 {
		return false
	}
	size, ok := f.cfg.WALBytes(ctx)
	if !ok || size < f.cfg.PauseAtWALBytes {
		return false
	}
	if time.Since(f.lastWALPause) >= walPauseLogEvery {
		f.lastWALPause = time.Now()
		f.logger.Warn("staging flush paused until a checkpoint truncates the write-ahead log",
			"wal_bytes", size, "pause_at_bytes", f.cfg.PauseAtWALBytes)
	}
	return true
}

// flushTick processes ready traces, capped per tick so the flush yields the
// single connection back to staging inserts. It reports false when the context
// ended and the loop must stop.
func (f *StagingFlusher) flushTick(ctx context.Context) bool {
	if f.walPaused(ctx) {
		return true
	}
	for i := 0; i < maxFlushIterationsPerTick; i++ {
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
