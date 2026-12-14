package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/writescheduler"
)

// projectLogCapChunk is how many rows one write job of
// DeleteProjectLogsOlderThan deletes. A job of up to 1000 rows held the core
// writer with its row count unreported (#431). The jobs now
// report write.rows, so this size can be checked against what they show.
const projectLogCapChunk = 250

// projectLogVictimsSQL reads the oldest rows of one project past the cutoff that
// no pinned trace keeps. The last column is read only to load the trace index
// page the DELETE changes into the page cache, outside the write slot.
func projectLogVictimsSQL(table string) string {
	return fmt.Sprintf(`SELECT l.rowid,
		(SELECT 1 FROM %[1]s k WHERE k.trace_id = l.trace_id LIMIT 1)
		FROM %[1]s l
		WHERE l.project_id = ?1 AND l.ingested_at < ?2
		AND (l.trace_id IS NULL OR NOT %[2]s)
		LIMIT ?3`, table, pinnedTraceSQL("l"))
}

// deleteProjectLogRowsSQL deletes the listed rows and checks each one again: the
// list was read outside the write slot, so a trace can have been pinned since.
func deleteProjectLogRowsSQL(table string) string {
	return fmt.Sprintf(`DELETE FROM %[1]s
		WHERE rowid IN (SELECT value FROM json_each(?1))
		AND project_id = ?2 AND ingested_at < ?3
		AND (trace_id IS NULL OR NOT %[2]s)`, table, pinnedTraceSQL(table))
}

// logCapScope is where one project's cap deletes: a table in main or one logs
// shard. deleteLogCapChunks reads a chunk of victims with victims, outside the
// write slot where the scope has a read pool, and removes it with remove, one
// write job per chunk that reports its rows.
type logCapScope struct {
	victims func() ([]int64, error)
	remove  func(ids []int64) (int64, error)
}

// deleteLogCapChunks is the one deleter behind DeleteProjectLogsOlderThan, for
// main's tables and for shards alike. It deletes projectLogCapChunk rows per
// write job and yields between chunks. #493 bounded only the main path; the
// shard path deleted 1000 rows per job with its victim select inside the
// DELETE, unreported and with no yield.
func (r *Repository) deleteLogCapChunks(ctx context.Context, sc logCapScope) (int64, error) {
	var total int64
	for first := true; ; first = false {
		if !first && !r.yieldBetweenBatches(ctx) {
			return total, ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			return total, err
		}
		ids, err := sc.victims()
		if err != nil || len(ids) == 0 {
			return total, err
		}
		n, err := sc.remove(ids)
		total += n
		if err != nil || n == 0 || len(ids) < projectLogCapChunk {
			return total, err
		}
	}
}

// deleteProjectLogsFromTable deletes one project's rows of a table in main past
// the cutoff, projectLogCapChunk per write job, with each chunk read off the
// write slot.
func (r *Repository) deleteProjectLogsFromTable(ctx context.Context, table string, projectID int64, cutoff time.Time) (int64, error) {
	f := engine.TableFamily(table)
	label := "DeleteProjectLogsOlderThan:" + f.String()
	query := deleteProjectLogRowsSQL(table)
	return r.deleteLogCapChunks(ctx, logCapScope{
		victims: func() ([]int64, error) {
			return r.projectLogVictims(ctx, table, projectID, cutoff)
		},
		remove: func(ids []int64) (int64, error) {
			return r.submitRows(f, writescheduler.Low, label, func(db *sql.DB) (int64, error) {
				return deleteRowsByID(ctx, db, query, ids, projectID, cutoff)
			})
		},
	})
}

// shardLogCapSQL read and delete one project's rows in a logs shard. Pins live
// in main, so both take them as a JSON list; the delete checks each row again
// because the list of victims was read in an earlier job.
const (
	shardLogVictimsSQL = `SELECT rowid, NULL FROM logs
		WHERE project_id = ?1 AND ingested_at < ?2
		AND (trace_id IS NULL OR trace_id NOT IN (SELECT value FROM json_each(?3)))
		LIMIT ?4`
	shardLogDeleteSQL = `DELETE FROM logs
		WHERE rowid IN (SELECT value FROM json_each(?1))
		AND project_id = ?2 AND ingested_at < ?3
		AND (trace_id IS NULL OR trace_id NOT IN (SELECT value FROM json_each(?4)))`
)

// shardLogCapScope is the scope of one logs shard. A shard has no read pool, so
// the victim read is its own short job on the shard's queue, and the delete is
// a second job that holds nothing but the DELETE.
func (r *Repository) shardLogCapScope(ctx context.Context, row engine.ShardRow, projectID int64, cutoff time.Time, pinned string) logCapScope {
	m := r.shards
	label := "DeleteProjectLogsOlderThan:" + row.Family.String()
	return logCapScope{
		victims: func() ([]int64, error) {
			var ids []int64
			err := m.OnShard(row.Family, row.Start, label+":read", func(db *sql.DB) error {
				var e error
				ids, e = scanVictimIDs(ctx, db, shardLogVictimsSQL, projectID, cutoff.UTC(), pinned, projectLogCapChunk)
				return e
			})
			return ids, err
		},
		remove: func(ids []int64) (int64, error) {
			var n int64
			err := m.OnShardRows(row.Family, row.Start, label, func(db *sql.DB) (int64, error) {
				var e error
				n, e = deleteRowsByID(ctx, db, shardLogDeleteSQL, ids, projectID, cutoff.UTC(), pinned)
				return n, e
			})
			return n, err
		},
	}
}

// projectLogVictims reads up to projectLogCapChunk row ids on the read pool when
// there is one.
func (r *Repository) projectLogVictims(ctx context.Context, table string, projectID int64, cutoff time.Time) ([]int64, error) {
	var q rowQuerier = r.db
	if r.logTrimReads != nil {
		q = r.logTrimReads
	}
	return scanVictimIDs(ctx, q, projectLogVictimsSQL(table), projectID, cutoff, projectLogCapChunk)
}

// scanVictimIDs runs a victim query whose first column is the row id and whose
// second column is read only to warm a page.
func scanVictimIDs(ctx context.Context, q rowQuerier, query string, args ...any) ([]int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		var warm sql.NullInt64
		if err := rows.Scan(&id, &warm); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, rows.Close()
}

// DeleteProjectLogsOlderThan removes one project's log records ingested before
// cutoff, error-trace logs included, from the live and kept tables. It backs a
// per-project cap for projects whose logs hold content that should not outlive
// it. Logs of pinned traces are still kept. With sharded logs the rows live in
// the shard files, so those are trimmed too; main's own tables may be gone.
func (r *Repository) DeleteProjectLogsOlderThan(ctx context.Context, projectID int64, cutoff time.Time) (int64, error) {
	var total int64
	for _, table := range []string{"logs", "kept_logs"} {
		// Main drops a sharded family's table once it is empty.
		if has, err := r.readsHaveTable(ctx, table); err != nil {
			return total, err
		} else if !has {
			continue
		}
		n, err := r.deleteProjectLogsFromTable(ctx, table, projectID, cutoff)
		total += n
		if err != nil {
			return total, err
		}
	}
	n, err := r.deleteProjectLogsFromShards(ctx, projectID, cutoff)
	return total + n, err
}

// deleteProjectLogsFromShards removes one project's logs older than cutoff from
// every logs shard that can hold them, sparing logs of pinned traces. Pins live
// in main, so they are read once and handed to each shard as a JSON list. Each
// shard goes through the same chunked deleter as main's tables.
func (r *Repository) deleteProjectLogsFromShards(ctx context.Context, projectID int64, cutoff time.Time) (int64, error) {
	m := r.shards
	if m == nil || !m.Sharded(engine.FamilyLogs) {
		return 0, nil
	}
	rows, err := m.Rows(ctx)
	if err != nil {
		return 0, err
	}
	pinned, err := r.pinnedTraceIDsJSON(ctx, projectID)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, row := range rows {
		// A shard that starts after the cutoff holds nothing older than it.
		if row.Family != engine.FamilyLogs || row.Start.After(cutoff) {
			continue
		}
		n, err := r.deleteLogCapChunks(ctx, r.shardLogCapScope(ctx, row, projectID, cutoff, pinned))
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
