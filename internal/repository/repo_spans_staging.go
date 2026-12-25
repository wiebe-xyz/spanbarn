package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// stagingCols is the column list shared by staging reads/writes (matches spans,
// minus the auto id). ingested_at is preserved across the staging->spans move so
// a span's received time doesn't jump to flush time.
const stagingCols = `project_id, trace_id, span_id, parent_span_id, name, service, resource, kind, status, start_time_us, duration_us, attributes, events, ingested_at, sample_weight`

// sampleWeightArg stores an unknown weight (0) as NULL, so the column reads the
// same for a span the trace buffer never weighted and a row from before the
// column existed.
func sampleWeightArg(w int) any {
	if w <= 0 {
		return nil
	}
	return w
}

// InsertSpansStaging appends spans to the unindexed-ish spans_staging landing
// table (one trace_id index). This is the cheap write that lets the writer drain
// the Redis queue fast; a background flush later classifies and moves the
// interesting traces into the indexed spans table.
func (r *Repository) InsertSpansStaging(ctx context.Context, spans []Span) error {
	if len(spans) == 0 {
		return nil
	}
	// Writing spans must not emit spans. See WithoutSpanTracing.
	ctx = engine.WithoutSpanTracing(ctx)
	return r.execLow(engine.FamilySpans, func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		stmt, err := tx.PrepareContext(ctx, `INSERT INTO spans_staging
			(project_id, trace_id, span_id, parent_span_id, name, service, resource, kind, status, start_time_us, duration_us, attributes, events, sample_weight)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()

		for _, s := range spans {
			var parentID *string
			if s.ParentSpanID != "" {
				parentID = &s.ParentSpanID
			}
			if _, err := stmt.ExecContext(ctx,
				s.ProjectID, s.TraceID, s.SpanID, parentID,
				s.Name, s.Service, s.Resource, s.Kind, s.Status,
				s.StartTimeUs, s.DurationUs, s.Attributes, s.Events, sampleWeightArg(s.SampleWeight),
			); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
}

// stagingHeadRows is how many of the oldest staged rows (by id) one query
// reads. Ids are monotonic with ingested_at, so the oldest rows are the head of
// the table, and a query that reads only the head costs the same whether the
// table holds a thousand rows or ten million. A query keyed on ingested_at
// instead read every row (the table has no index on it), and at 1.7M rows that
// held the single writer for 35 s a minute.
const stagingHeadRows = 4000

// ReadyNewestStagingTraceIDs is ReadyStagingTraceIDs from the other end: the
// ready traces among the stagingHeadRows rows that end at the newest ready row,
// newest first. During a backlog the flush alternates the two, so fresh traces
// stay readable (#780). The rows still inside the buffering window are skipped
// first: reading the last rows of the table found nothing ready whenever more
// than stagingHeadRows rows arrived within one window.
func (r *Repository) ReadyNewestStagingTraceIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	last, err := r.newestStagingIDBefore(ctx, cutoff)
	if err != nil || last == 0 {
		return nil, err
	}
	return r.readyTraceIDs(ctx,
		`SELECT trace_id FROM (
			SELECT id, trace_id, ingested_at FROM spans_staging WHERE id <= `+strconv.FormatInt(last, 10)+` ORDER BY id DESC LIMIT ?
		 ) WHERE ingested_at < ?
		 GROUP BY trace_id ORDER BY MAX(id) DESC LIMIT ?`, cutoff, limit)
}

// newestStagingIDBefore returns the id of the newest staged row ingested before
// cutoff, 0 when there is none. ingested_at has no index and rises with id, so
// it halves the id range, one indexed row per step.
func (r *Repository) newestStagingIDBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	var first, last sql.NullInt64
	if err := r.db.QueryRowContext(ctx, `SELECT
		(SELECT id FROM spans_staging ORDER BY id LIMIT 1),
		(SELECT id FROM spans_staging ORDER BY id DESC LIMIT 1)`).Scan(&first, &last); err != nil {
		return 0, err
	}
	var found int64
	for lo, hi := first.Int64, last.Int64; first.Valid && lo <= hi; {
		mid := lo + (hi-lo)/2
		var id int64
		var older bool
		err := r.db.QueryRowContext(ctx,
			`SELECT id, ingested_at < ? FROM spans_staging WHERE id >= ? ORDER BY id LIMIT 1`,
			cutoff.UTC(), mid).Scan(&id, &older)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		if err == nil && older {
			found, lo = id, id+1
		} else {
			hi = mid - 1
		}
	}
	return found, nil
}

// ReadyStagingTraceIDs returns up to limit trace_ids with a staged span older
// than cutoff (i.e. the trace has had the full buffering window to arrive),
// oldest first. It reads the first stagingHeadRows rows by id only: a trace
// that has an old row is ready, and old rows are at the head.
func (r *Repository) ReadyStagingTraceIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	return r.readyTraceIDs(ctx,
		`SELECT trace_id FROM (
			SELECT id, trace_id, ingested_at FROM spans_staging ORDER BY id LIMIT ?
		 ) WHERE ingested_at < ?
		 GROUP BY trace_id ORDER BY MIN(id) LIMIT ?`, cutoff, limit)
}

func (r *Repository) readyTraceIDs(ctx context.Context, query string, cutoff time.Time, limit int) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, query, stagingHeadRows, cutoff.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// GetStagingSpansByTraceIDs returns every staged span for the given traces, so
// classification sees the whole trace. Uses the trace_id index.
func (r *Repository) GetStagingSpansByTraceIDs(ctx context.Context, traceIDs []string) ([]Span, error) {
	if len(traceIDs) == 0 {
		return nil, nil
	}
	placeholders := strings.Repeat("?,", len(traceIDs))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, len(traceIDs))
	for i, id := range traceIDs {
		args[i] = id
	}
	q := "SELECT " + spanColumns + " FROM spans_staging WHERE trace_id IN (" + placeholders + ")"
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Span
	for rows.Next() {
		s, err := scanSpan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// CommitStagingFlush atomically moves the interesting spans into the indexed
// spans table (preserving ingested_at) and deletes every staged row for the
// given traces. Boring traces have no interesting spans, so they are dropped by
// the delete without ever hitting the indexed table.
func (r *Repository) CommitStagingFlush(ctx context.Context, traceIDs []string, interesting []Span) error {
	if len(traceIDs) == 0 {
		return nil
	}
	_, err := r.execLowRows(engine.FamilySpans, func(db *sql.DB) (int64, error) {
		n := int64(len(interesting))
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return n, err
		}
		defer tx.Rollback()

		if err := insertStagedSpansTx(ctx, tx, interesting); err != nil {
			return n, err
		}
		if err := r.insertAttrIndexTx(ctx, tx, interesting); err != nil {
			return n, err
		}
		// Roll up the persisted spans into trace_summaries in the same tx so the
		// trace list has a pre-grouped, indexed row instead of scanning spans.
		if sums := buildTraceSummaries(interesting, time.Now().UTC()); len(sums) > 0 {
			if err := upsertTraceSummariesTx(ctx, tx, sums); err != nil {
				return n, err
			}
		}

		placeholders := strings.Repeat("?,", len(traceIDs))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, len(traceIDs))
		for i, id := range traceIDs {
			args[i] = id
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM spans_staging WHERE trace_id IN (`+placeholders+`)`, args...)
		if err != nil {
			return n, err
		}
		staged, _ := res.RowsAffected()
		n += staged
		return n, tx.Commit()
	})
	return err
}

// CommitStagingTracePart moves one part of a trace too large for one job: the
// part's interesting spans go into the indexed spans table and its staged rows,
// named by staging id, leave spans_staging, in one transaction. The trace
// summary adds the part's counts. refresh recomputes the trace's structure from
// its stored spans; the trace's last part sets it, so the structure is read
// once, over every part.
func (r *Repository) CommitStagingTracePart(ctx context.Context, key TraceKey, stagedIDs []int64, interesting []Span, refresh bool) error {
	if len(stagedIDs) == 0 {
		return nil
	}
	ids, err := json.Marshal(stagedIDs)
	if err != nil {
		return err
	}
	_, err = r.execLowRows(engine.FamilySpans, func(db *sql.DB) (int64, error) {
		n := int64(len(interesting))
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return n, err
		}
		defer tx.Rollback()

		if err := insertStagedSpansTx(ctx, tx, interesting); err != nil {
			return n, err
		}
		if err := r.insertAttrIndexTx(ctx, tx, interesting); err != nil {
			return n, err
		}
		if err := upsertTraceSummaryRowsTx(ctx, tx, buildTraceSummaries(interesting, time.Now().UTC())); err != nil {
			return n, err
		}
		if refresh {
			if err := refreshTraceStructureTx(ctx, tx, []TraceKey{key}); err != nil {
				return n, err
			}
		}
		res, err := tx.ExecContext(ctx,
			`DELETE FROM spans_staging WHERE id IN (SELECT value FROM json_each(?)) AND trace_id = ?`,
			string(ids), key.TraceID)
		if err != nil {
			return n, err
		}
		staged, _ := res.RowsAffected()
		n += staged
		return n, tx.Commit()
	})
	return err
}

// insertStagedSpansTx inserts staged spans into the indexed spans table,
// keeping their ingested_at.
func insertStagedSpansTx(ctx context.Context, tx *sql.Tx, spans []Span) error {
	if len(spans) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO spans
		(`+stagingCols+`, expires_at, durable)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, s := range spans {
		var parentID *string
		if s.ParentSpanID != "" {
			parentID = &s.ParentSpanID
		}
		if _, err := stmt.ExecContext(ctx,
			s.ProjectID, s.TraceID, s.SpanID, parentID,
			s.Name, s.Service, s.Resource, s.Kind, s.Status,
			s.StartTimeUs, s.DurationUs, s.Attributes, s.Events, s.IngestedAt, sampleWeightArg(s.SampleWeight),
			s.ExpiresAt, s.Durable,
		); err != nil {
			return err
		}
	}
	return nil
}

// DeleteStagingOlderThan drops staged rows older than cutoff regardless of
// whether the flush processed them. It deletes in batches of retentionDeleteBatch
// from the head of the table, each batch its own write job, so the writer is
// never held for long. Each batch looks only at the oldest retentionDeleteBatch
// rows by id and deletes those older than cutoff; ids are monotonic with
// ingested_at, so a batch with fewer old rows than its size is the last one. It
// returns the rows deleted per project, so the caller can say whose spans went.
// Matching on ingested_at over the whole table would read every row.
func (r *Repository) DeleteStagingOlderThan(ctx context.Context, cutoff time.Time) (map[int64]int64, error) {
	c := cutoff.UTC()
	perProject := map[int64]int64{}
	_, err := r.batchedDelete(ctx, engine.FamilySpans, func(db *sql.DB) (int64, error) {
		rows, e := db.QueryContext(ctx,
			`DELETE FROM spans_staging WHERE id IN (
				SELECT id FROM (SELECT id, ingested_at FROM spans_staging ORDER BY id LIMIT ?)
				WHERE ingested_at < ?) RETURNING project_id`,
			retentionDeleteBatch, c)
		if e != nil {
			return 0, e
		}
		defer rows.Close()
		var n int64
		for rows.Next() {
			var project int64
			if e := rows.Scan(&project); e != nil {
				return n, e
			}
			perProject[project]++
			n++
		}
		return n, rows.Err()
	})
	return perProject, err
}

// OldestStagingIngestedAt returns when the oldest staged row arrived, zero when
// staging is empty. It reads the first row by id.
func (r *Repository) OldestStagingIngestedAt(ctx context.Context) (time.Time, error) {
	var at time.Time
	err := r.db.QueryRowContext(ctx, `SELECT ingested_at FROM spans_staging ORDER BY id LIMIT 1`).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return at, err
}

// NewestSummaryIngestedAt returns when the newest trace in the trace list
// arrived, zero when the list is empty. It reads one row from each of the two
// partial indexes on ingested_at.
func (r *Repository) NewestSummaryIngestedAt(ctx context.Context) (time.Time, error) {
	var newest time.Time
	for _, hasError := range []string{"0", "1"} {
		var at time.Time
		err := r.db.QueryRowContext(ctx,
			`SELECT ingested_at FROM trace_summaries WHERE has_error = `+hasError+
				` ORDER BY ingested_at DESC LIMIT 1`).Scan(&at)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return time.Time{}, fmt.Errorf("newest trace summary: %w", err)
		}
		if at.After(newest) {
			newest = at
		}
	}
	return newest, nil
}

// CountStagingRows returns the current staging depth for observability.
func (r *Repository) CountStagingRows(ctx context.Context) (int64, error) {
	var n int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM spans_staging`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count spans_staging: %w", err)
	}
	return n, nil
}
