package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/writescheduler"
)

// spanDeleteChunk is the most spans one write job of DeleteSpansByMaxID
// deletes. spans carries 16 indexes on prod, and one DELETE of a whole
// retention batch (6,297 rows) held the write slot 10.2s on 2026-10-28. A chunk
// of 1000 still took 2 to 5 s there on 2026-11-26 and a cold dashboard read
// queued behind it (#611), so the chunk is 250. On a slow disk the jobs of
// DeleteSpansByMaxID shrink towards spanDeleteFloor, see jobSize.
const (
	spanDeleteChunk = 250
	spanDeleteFloor = 10
)

// spanDeleteLabel names every chunk's write job, so slow writes group under
// the label the single DELETE had.
var spanDeleteLabel = "DeleteSpansByMaxID:" + engine.FamilySpans.String()

// spanEvictLabel names the write job of each DeleteSpansOlderThan chunk.
var spanEvictLabel = "DeleteSpansOlderThan:" + engine.FamilySpans.String()

// DeleteSpansByMaxID deletes every span with id <= maxID, the oldest
// spanDeleteChunk at a time, each chunk in its own write job so other writes
// run between them. Ids only grow, so no span with id <= maxID arrives while
// it runs, and the chunks delete what one DELETE would.
func (r *Repository) DeleteSpansByMaxID(maxID int64) (int64, error) {
	return r.deleteSpansByMaxID(context.Background(), maxID)
}

// deleteSpansByMaxID is DeleteSpansByMaxID with a pause after every full chunk
// (yieldAfterBatch: the longer of the configured yield and the chunk's own
// time), so the deletes hold the volume at most half the time and reads get
// the rest. A cancelled ctx ends the pause and the delete with the rows
// deleted so far.
func (r *Repository) deleteSpansByMaxID(ctx context.Context, maxID int64) (int64, error) {
	var total int64
	for {
		size := r.spanAgedJob.rows(spanDeleteChunk)
		started := time.Now()
		n, err := r.deleteSpansByMaxIDJob(maxID, size)
		total += n
		if err != nil || n < int64(size) {
			return total, err
		}
		if err := r.yieldAfterBatch(ctx, time.Since(started)); err != nil {
			return total, err
		}
	}
}

// deleteSpansByMaxIDJob deletes the oldest size spans with id <= maxID in one
// write job and sizes the next job by how long this one held the writer.
func (r *Repository) deleteSpansByMaxIDJob(maxID int64, size int) (int64, error) {
	return r.submitRows(engine.FamilySpans, writescheduler.Low, spanDeleteLabel, func(db *sql.DB) (int64, error) {
		started := time.Now()
		defer func() {
			r.spanAgedJob.ran(size, time.Since(started), spanDeleteFloor, spanDeleteChunk)
		}()
		res, err := db.Exec(`DELETE FROM spans WHERE id IN
			(SELECT id FROM spans WHERE id <= ? ORDER BY id LIMIT ?)`, maxID, size)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	})
}

// deleteInChunks runs chunk until it fails or deletes fewer than size rows,
// and returns the rows deleted in total.
func deleteInChunks(size int64, chunk func() (int64, error)) (int64, error) {
	var total int64
	for {
		n, err := chunk()
		total += n
		if err != nil || n < size {
			return total, err
		}
	}
}

// DeleteSpansOlderThan deletes the spans ingested before cutoff, oldest first
// and spanDeleteChunk at a time like DeleteSpansByMaxID. One DELETE of
// everything older than a cutoff held the spans writer for as long as it ran,
// and nothing else was written. A cancelled ctx ends it between chunks with the
// rows deleted so far.
func (r *Repository) DeleteSpansOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteInChunks(spanDeleteChunk, func() (int64, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		started := time.Now()
		n, err := r.submitRows(engine.FamilySpans, writescheduler.Low, spanEvictLabel, func(db *sql.DB) (int64, error) {
			res, e := db.Exec(`DELETE FROM spans WHERE id IN
				(SELECT id FROM spans WHERE ingested_at < ? ORDER BY ingested_at LIMIT ?)`, cutoff, spanDeleteChunk)
			if e != nil {
				return 0, e
			}
			n, _ := res.RowsAffected()
			return n, nil
		})
		if err != nil || n < spanDeleteChunk {
			return n, err
		}
		return n, r.yieldAfterBatch(ctx, time.Since(started))
	})
}

// CountSpansOlderThan counts the spans ingested at or before cutoff, stopping at
// limit. The count holds a WAL snapshot while it runs, so it is bounded: over
// ten million rows on production's disk it ran into the query timeout after
// minutes in which the log could not be truncated.
func (r *Repository) CountSpansOlderThan(ctx context.Context, cutoff time.Time, limit int64) (int64, error) {
	ctx, cancel := r.readContext(ctx)
	defer cancel()
	var n int64
	err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM (SELECT 1 FROM spans WHERE ingested_at <= ? LIMIT ?)", cutoff, limit).Scan(&n)
	return n, err
}
