package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/writescheduler"
)

// logTrimCursor marks how far one project's trim has scanned the
// (project_id, ingested_at) index, or the error-sample delete the
// (project_id, sampled_at) index. Rows before it were either deleted or are
// protected (pinned trace, recent error sample, exemplar trace), so the next
// batch resumes after it instead of walking over the protected rows again.
type logTrimCursor struct {
	set bool
	// at is the stored time text of the last row scanned, so the comparison
	// never depends on how the driver formats times.
	at    string
	rowid int64
	// started is when the scan began at the start of the index.
	started time.Time
}

// logTrimCursorMaxAge is how long a cursor carries over between retention
// passes. A protected row stops being protected when its error sample expires
// or its pin is removed, and kept_logs takes rows with old ingest times when a
// logs shard expires; the cursor has passed both. Starting over every hour
// deletes them at most an hour late, and passes in between skip the protected
// rows already scanned.
const logTrimCursorMaxAge = time.Hour

// logTrimCursors holds each (table, project) cursor between retention passes.
type logTrimCursors struct {
	mu  sync.Mutex
	cur map[string]logTrimCursor
}

func newLogTrimCursors() *logTrimCursors {
	return &logTrimCursors{cur: map[string]logTrimCursor{}}
}

func logTrimKey(table string, pid int64) string {
	return table + ":" + strconv.FormatInt(pid, 10)
}

// load returns the stored cursor, or a fresh one when there is none or it is
// older than logTrimCursorMaxAge. A nil store always starts fresh.
func (c *logTrimCursors) load(key string, now time.Time) logTrimCursor {
	if c == nil {
		return logTrimCursor{started: now}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.cur[key]
	if !ok || now.Sub(cur.started) >= logTrimCursorMaxAge {
		return logTrimCursor{started: now}
	}
	return cur
}

func (c *logTrimCursors) store(key string, cur logTrimCursor) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cur[key] = cur
}

// reset drops every cursor, so the next pass of each scan starts at the start
// of its index.
func (c *logTrimCursors) reset() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.cur)
}

// logProtectedSQL is true for a row of table that retention keeps: its trace
// is pinned, or it has an error sample newer than the errorLogCutoff bound to
// the placeholder sampledAfter.
func logProtectedSQL(table, sampledAfter string) string {
	return table + `.trace_id IS NOT NULL AND (
		           ` + pinnedTraceSQL(table) + `
		           OR EXISTS (
		               SELECT 1 FROM error_samples e
		               WHERE e.trace_id = ` + table + `.trace_id
		                 AND e.sampled_at > ` + sampledAfter + `
		           )
		       )`
}

// logTrimSelectSQL reads one window of rows older than the cutoff in index
// order, each with whether it is protected. The cursor clause is added once
// the scan has moved past the start of the index. Bounding the window by rows
// scanned keeps a batch short however many protected rows a project holds: a
// window bounded by deletable rows found scans every protected row in one
// write slot when nothing is deletable.
func logTrimSelectSQL(table string, resume bool) string {
	return logWindowSelectSQL(table, table, resume)
}

// logWindowSelectSQL is logTrimSelectSQL over any FROM clause; alias is how
// the clause names the logs table.
func logWindowSelectSQL(from, alias string, resume bool) string {
	after := ""
	if resume {
		after = ` AND (` + alias + `.ingested_at, ` + alias + `.rowid) > (?3, ?4)`
	}
	return `
		SELECT ` + alias + `.rowid, CAST(` + alias + `.ingested_at AS TEXT),
		       ` + logProtectedSQL(alias, "?5") + `
		FROM ` + from + `
		WHERE ` + alias + `.project_id = ?1 AND ` + alias + `.ingested_at < ?2` + after + `
		ORDER BY ` + alias + `.ingested_at, ` + alias + `.rowid
		LIMIT ?6`
}

// logTrimDeleteSQL deletes the listed rows and checks each one again: when the
// window was read outside the write slot, a row can have been pinned or given
// an error sample since, and a row id can have been reused by a newer row.
func logTrimDeleteSQL(table string) string {
	return `DELETE FROM ` + table + `
		WHERE rowid IN (SELECT value FROM json_each(?1))
		  AND project_id = ?2 AND ingested_at < ?3
		  AND NOT (` + logProtectedSQL(table, "?4") + `)`
}

// logTrimWindow is one scanned window: the unprotected and the protected row
// ids, and the last row scanned.
type logTrimWindow struct {
	ids       []int64
	protected []int64
	scanned   int
	lastAt    string
	lastID    int64
}

// rowQuerier is a *sql.DB or a *sql.Conn.
type rowQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// advance moves cur past the window and reports whether rows before the
// cutoff remain.
func (w logTrimWindow) advance(cur *logTrimCursor, limit int) (more bool) {
	if w.scanned == 0 {
		return false
	}
	cur.set, cur.at, cur.rowid = true, w.lastAt, w.lastID
	return w.scanned == limit
}

// scanLogTrimWindow reads up to limit rows of one project that were ingested
// before cutoff, starting after cur.
func scanLogTrimWindow(
	ctx context.Context, db *sql.DB, table string, pid int64, cutoff, errorLogCutoff time.Time,
	cur logTrimCursor, limit int,
) (logTrimWindow, error) {
	return scanLogWindow(ctx, db, logTrimSelectSQL(table, cur.set), pid, cutoff, errorLogCutoff, cur, limit)
}

// scanLogWindow runs query, a logWindowSelectSQL, from cur on.
func scanLogWindow(
	ctx context.Context, q rowQuerier, query string, pid int64, cutoff, errorLogCutoff time.Time,
	cur logTrimCursor, limit int,
) (logTrimWindow, error) {
	var w logTrimWindow
	rows, err := q.QueryContext(ctx, query, pid, cutoff, cur.at, cur.rowid, errorLogCutoff, limit)
	if err != nil {
		return w, err
	}
	defer rows.Close()
	for rows.Next() {
		var protected bool
		if err := rows.Scan(&w.lastID, &w.lastAt, &protected); err != nil {
			return w, err
		}
		w.scanned++
		if protected {
			w.protected = append(w.protected, w.lastID)
		} else {
			w.ids = append(w.ids, w.lastID)
		}
	}
	if err := rows.Err(); err != nil {
		return w, err
	}
	return w, rows.Close()
}

// deleteLogTrimRows deletes the rows of ids that are still unprotected.
func deleteLogTrimRows(
	ctx context.Context, db *sql.DB, table string, pid int64, cutoff, errorLogCutoff time.Time, ids []int64,
) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	payload, err := json.Marshal(ids)
	if err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, logTrimDeleteSQL(table), string(payload), pid, cutoff, errorLogCutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// trimLogsBatch scans one window on db and deletes its unprotected rows on
// the same handle, then moves the cursor past the last row it scanned. more is
// false once the scan reached the cutoff.
func trimLogsBatch(
	ctx context.Context, db *sql.DB, table string, pid int64, cutoff, errorLogCutoff time.Time,
	cur *logTrimCursor, limit int,
) (deleted int64, more bool, err error) {
	w, err := scanLogTrimWindow(ctx, db, table, pid, cutoff, errorLogCutoff, *cur, limit)
	if err != nil {
		return 0, false, err
	}
	deleted, err = deleteLogTrimRows(ctx, db, table, pid, cutoff, errorLogCutoff, w.ids)
	if err != nil {
		return 0, false, err
	}
	return deleted, w.advance(cur, limit), nil
}

// SetLogTrimReads gives the log trim, the error-sample delete and the
// trace-summary delete a read-only pool for their window reads.
// With it, each batch reads its window outside the write slot and holds the
// slot only for the DELETE. Without it the read runs inside the slot on the
// writer, where one window of cold pages held the slot for 31s and the
// watchdog reported a wedge (#360).
func (r *Repository) SetLogTrimReads(db *sql.DB) { r.logTrimReads = db }

// trimLogsWindow trims one window of one project's rows and reports whether
// rows before the cutoff remain.
func (r *Repository) trimLogsWindow(
	ctx context.Context, table string, pid int64, cutoff, errorLogCutoff time.Time, cur *logTrimCursor,
) (int64, bool, error) {
	f := engine.TableFamily(table)
	label := "deleteLogsFrom:" + f.String()
	var n int64
	if r.logTrimReads == nil {
		var more bool
		err := r.submit(f, writescheduler.Low, label, func(db *sql.DB) error {
			var e error
			n, more, e = trimLogsBatch(ctx, db, table, pid, cutoff, errorLogCutoff, cur, retentionDeleteBatch)
			return e
		})
		return n, more, err
	}
	w, err := scanLogTrimWindow(ctx, r.logTrimReads, table, pid, cutoff, errorLogCutoff, *cur, retentionDeleteBatch)
	if err != nil {
		return 0, false, err
	}
	if len(w.ids) > 0 {
		err = r.submit(f, writescheduler.Low, label, func(db *sql.DB) error {
			var e error
			n, e = deleteLogTrimRows(ctx, db, table, pid, cutoff, errorLogCutoff, w.ids)
			return e
		})
		if err != nil {
			return n, false, err
		}
	}
	return n, w.advance(cur, retentionDeleteBatch), nil
}

// trimLogsFrom trims one project's rows of table, a window per low-priority
// write, resuming from the cursor the previous pass left.
func (r *Repository) trimLogsFrom(ctx context.Context, table string, pid int64, cutoff, errorLogCutoff time.Time) (int64, error) {
	return r.trimByWindows(ctx, r.logTrim, logTrimKey(table, pid), func(cur *logTrimCursor) (int64, bool, error) {
		return r.trimLogsWindow(ctx, table, pid, cutoff, errorLogCutoff, cur)
	})
}

// trimByWindows runs window from the cursor that cursors holds under key
// until it reports that no rows before the cutoff remain, storing the cursor
// after each window and yielding deleteBatchYield between windows. window
// returns the rows it deleted and whether rows remain.
func (r *Repository) trimByWindows(
	ctx context.Context, cursors *logTrimCursors, key string, window func(cur *logTrimCursor) (int64, bool, error),
) (int64, error) {
	cur := cursors.load(key, time.Now())
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, more, err := window(&cur)
		total += n
		if err != nil {
			return total, err
		}
		cursors.store(key, cur)
		if !more {
			return total, nil
		}
		if r.deleteBatchYield > 0 {
			select {
			case <-ctx.Done():
				return total, ctx.Err()
			case <-time.After(r.deleteBatchYield):
			}
		}
	}
}

// DeleteLogsOlderThan removes log records ingested before cutoff, skipping logs
// whose trace_id is pinned or appears in recently-sampled error_samples.
func (r *Repository) DeleteLogsOlderThan(ctx context.Context, cutoff, errorLogCutoff time.Time) (int64, error) {
	// Per project so each batch seeks idx_logs_project_ingested instead of
	// full-scanning the logs table on a global `WHERE ingested_at < ?` (logs has
	// no standalone ingested_at index).
	//
	// The exemptions use NOT EXISTS (indexed seek per candidate row) rather than
	// `trace_id NOT IN (SELECT ... FROM error_samples ...)`. The NOT IN form
	// materialised the whole error_samples table (270k+ rows, a full scan with a
	// per-row sampled_at fetch) on EVERY batch of EVERY project — a single batch
	// took 90s+ and held the one write slot the whole time, wedging the writer.
	// NOT EXISTS seeks idx_error_samples_trace by the candidate row's trace_id, so
	// the cost scales with the small logs set, not the large error_samples table.
	// It is also NULL-safe (NOT IN deletes nothing if the subquery yields a NULL).
	//
	// kept_logs (the error-trace and pinned logs copied out of expired logs
	// shards) expires under the same rule.
	n, err := r.deleteLogsFrom(ctx, "logs", cutoff, errorLogCutoff)
	if err != nil {
		return n, err
	}
	kept, err := r.deleteLogsFrom(ctx, "kept_logs", cutoff, errorLogCutoff)
	return n + kept, err
}

func (r *Repository) deleteLogsFrom(ctx context.Context, table string, cutoff, errorLogCutoff time.Time) (int64, error) {
	pids, err := r.distinctProjectIDs(ctx, table)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, pid := range pids {
		n, err := r.trimLogsFrom(ctx, table, pid, cutoff, errorLogCutoff)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
