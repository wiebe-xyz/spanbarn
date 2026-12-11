package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// ShardCutoffs are the retention cutoffs of the sharded families. ErrorLogs
// is the cutoff of the error-trace logs that kept_logs keeps.
type ShardCutoffs struct {
	Logs      time.Time
	Metrics   time.Time
	Prompts   time.Time
	ErrorLogs time.Time
}

func (c ShardCutoffs) of(f engine.Family) time.Time {
	switch f {
	case engine.FamilyLogs:
		return c.Logs
	case engine.FamilyMetrics:
		return c.Metrics
	case engine.FamilyPrompts:
		return c.Prompts
	}
	return time.Time{}
}

// ShardExpiry counts what one ExpireShards call did.
type ShardExpiry struct {
	Retired     int
	Deleted     int
	RowsTrimmed int64
	// MainTablesDropped counts the heavy tables main dropped after row
	// retention emptied them.
	MainTablesDropped int
}

// ExpireShards applies retention to the shard files. A shard whose whole
// period is older than its family's cutoff is marked retiring, after its
// error-trace and pinned logs are copied to kept_logs; a shard retiring for
// engine.ShardDeleteDelay is deleted. A window shorter than one period (the disk
// ladder cut it) also deletes the rows older than the cutoff inside the shard
// that straddles it. Main's copy of a sharded family's table is dropped once
// it is empty. Without shards it does nothing.
func (r *Repository) ExpireShards(ctx context.Context, now time.Time, c ShardCutoffs) (ShardExpiry, error) {
	var out ShardExpiry
	m := r.shards
	if m == nil {
		return out, nil
	}
	rows, err := m.Rows(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err := r.expireShard(ctx, row, now, c, &out); err != nil {
			return out, err
		}
	}
	out.MainTablesDropped, err = r.retireMainTables(ctx, now)
	return out, err
}

// expireShard applies retention to one shard and counts what it did in out.
func (r *Repository) expireShard(ctx context.Context, row engine.ShardRow, now time.Time, c ShardCutoffs, out *ShardExpiry) error {
	m := r.shards
	cutoff := c.of(row.Family)
	switch {
	case row.State == engine.ShardRetiring:
		if now.Sub(row.RetiringAt) < engine.ShardDeleteDelay {
			return nil
		}
		if err := m.Remove(ctx, row); err != nil {
			return err
		}
		out.Deleted++
	case cutoff.IsZero():
	case !row.End.After(cutoff) && !m.Writable(row, now):
		if err := r.retireShard(ctx, row, now, c.ErrorLogs); err != nil {
			return err
		}
		out.Retired++
	case now.Sub(cutoff) < m.PeriodLength(row.Family) && row.Start.Before(cutoff) && cutoff.Before(row.End):
		n, err := r.trimShard(ctx, row, cutoff, c.ErrorLogs)
		out.RowsTrimmed += n
		return err
	}
	return nil
}

// RetireOldestShard retires the oldest shard of any family that inserts no
// longer reach, and returns the bytes its deletion will free. The disk
// ladder's reclaim calls it before it evicts span rows. It reports false when
// no shard can go.
func (r *Repository) RetireOldestShard(ctx context.Context, now, errorLogCutoff time.Time) (int64, bool, error) {
	m := r.shards
	if m == nil {
		return 0, false, nil
	}
	rows, err := m.Rows(ctx)
	if err != nil {
		return 0, false, err
	}
	for _, row := range rows {
		if row.State != engine.ShardActive || m.Writable(row, now) {
			continue
		}
		if err := r.retireShard(ctx, row, now, errorLogCutoff); err != nil {
			return 0, false, err
		}
		db, wal := m.FileBytes(row.File)
		return db + wal, true, nil
	}
	return 0, false, nil
}

// RetiringShardBytes returns the bytes of the shards waiting for deletion:
// space the volume gets back within engine.ShardDeleteDelay.
func (r *Repository) RetiringShardBytes(ctx context.Context) (int64, error) {
	m := r.shards
	if m == nil {
		return 0, nil
	}
	rows, err := m.Rows(ctx)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, row := range rows {
		if row.State == engine.ShardRetiring {
			db, wal := m.FileBytes(row.File)
			total += db + wal
		}
	}
	return total, nil
}

func (r *Repository) retireShard(ctx context.Context, row engine.ShardRow, now, errorLogCutoff time.Time) error {
	if row.Family == engine.FamilyLogs {
		if err := r.keepLogs(ctx, row, row.End, errorLogCutoff); err != nil {
			return err
		}
	}
	return r.shards.MarkRetiring(ctx, row, now)
}

// trimShard deletes the rows ingested before cutoff from one shard, per
// project and in batches along its (project_id, ingested_at) index, then
// returns the freed pages to the volume.
func (r *Repository) trimShard(ctx context.Context, row engine.ShardRow, cutoff, errorLogCutoff time.Time) (int64, error) {
	if row.Family == engine.FamilyLogs {
		if err := r.keepLogs(ctx, row, cutoff, errorLogCutoff); err != nil {
			return 0, err
		}
	}
	table := row.Family.Tables()[0]
	m := r.shards
	var pids []int64
	if err := m.OnShard(row.Family, row.Start, "trimShard", func(db *sql.DB) error {
		var err error
		pids, err = projectIDs(ctx, db, table)
		return err
	}); err != nil {
		return 0, err
	}
	q := `DELETE FROM ` + table + ` WHERE rowid IN (SELECT rowid FROM ` + table +
		` WHERE project_id = ? AND ingested_at < ? LIMIT ?)`
	var total int64
	for _, pid := range pids {
		for {
			var n int64
			if err := m.OnShard(row.Family, row.Start, "trimShard", func(db *sql.DB) error {
				res, err := db.ExecContext(ctx, q, pid, cutoff.UTC(), retentionDeleteBatch)
				if err != nil {
					return err
				}
				n, _ = res.RowsAffected()
				return nil
			}); err != nil {
				return total, err
			}
			total += n
			if n < retentionDeleteBatch || ctx.Err() != nil {
				break
			}
		}
	}
	err := m.OnShard(row.Family, row.Start, "trimShard", func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `PRAGMA incremental_vacuum`)
		return err
	})
	return total, err
}

// projectIDsSQL lists the distinct project ids of table in ascending order, one
// index seek per project, on an index that starts with project_id. SELECT
// DISTINCT reads every entry of that index: over a day of logs it held the
// write slot for 13s on 2026-12-11 (#422).
func projectIDsSQL(table string) string {
	return `WITH RECURSIVE p(id) AS (
		SELECT min(project_id) FROM ` + table + `
		UNION ALL
		SELECT (SELECT min(project_id) FROM ` + table + ` WHERE project_id > p.id) FROM p WHERE p.id IS NOT NULL
	) SELECT id FROM p WHERE id IS NOT NULL`
}

func projectIDs(ctx context.Context, db rowQuerier, table string) ([]int64, error) {
	rows, err := db.QueryContext(ctx, projectIDsSQL(table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
