package retention

import (
	"context"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// expireShards retires the shard files past their family's window and
// deletes the ones retiring long enough. Rows the families wrote to main
// before their shards keep expiring through the row deletes.
func (w *RetentionWorker) expireShards(ctx context.Context, c *cycle) error {
	cut, st := c.cut, &c.stats
	res, err := w.phases.shards.ExpireShards(ctx, cut.now, repository.ShardCutoffs{
		Logs:      cut.logs,
		Metrics:   cut.metrics,
		Prompts:   cut.prompts,
		ErrorLogs: cut.errorLogs,
	})
	st.shardsRetired, st.shardsDeleted, st.shardRowsTrimmed = res.Retired, res.Deleted, res.RowsTrimmed
	return err
}

// retireShardsForReclaim is reclaim's first step: retire the oldest shard
// files, across families, until the volume is projected under target once
// the retiring files are deleted. It returns that projected usage, and the
// bytes still waiting for deletion. The volume is read again before each file.
// A whole file costs a fraction of the time a row delete of the same data does,
// and frees its space without a vacuum.
func (w *RetentionWorker) retireShardsForReclaim(ctx context.Context, cfg Config, target float64) (float64, int64) {
	r := w.phases.shards
	pending, err := r.RetiringShardBytes(ctx)
	if err != nil {
		w.logger.Warn("retention: could not size retiring shards", "error", err)
		pending = 0
	}
	now := time.Now().UTC()
	errorLogCutoff := winErrorLogs.cutoff(now, cfg)
	for {
		used, err := w.volumeUsed(ctx, cfg, w.phases.space, pending)
		if err != nil {
			w.logger.Warn("retention: disk space probe failed", "error", err)
		}
		if used <= target || ctx.Err() != nil {
			return used, pending
		}
		freed, ok, err := r.RetireOldestShard(ctx, now, errorLogCutoff)
		if err != nil {
			w.logger.Warn("retention: could not retire a shard", "error", err)
			return used, pending
		}
		if !ok {
			return used, pending
		}
		pending += freed
		w.logger.Warn("retention: retired the oldest shard to reclaim space", "freed_bytes", freed)
	}
}
