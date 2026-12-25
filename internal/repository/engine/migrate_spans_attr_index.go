package engine

import (
	"context"
	"database/sql"
)

// spansAttrIndexUp adds span_attr_index: one row per (project, attribute key,
// value, trace) for the keys a project allow-lists (#779). The staging flush
// writes it in the transaction that stores the trace, and only for those
// keys, so a project with no allow-list pays nothing. A lookup by one value
// reads the primary key; the time index lets retention trim old rows without
// a scan. The table starts empty.
func spansAttrIndexUp(ctx context.Context, tx *sql.Tx) error {
	if err := execSpansDDL(ctx, tx, "span attr index", `CREATE TABLE IF NOT EXISTS span_attr_index (
		project_id    INTEGER NOT NULL,
		attr_key      TEXT NOT NULL,
		attr_value    TEXT NOT NULL,
		trace_id      TEXT NOT NULL,
		start_time_us INTEGER NOT NULL,
		environment   TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (project_id, attr_key, attr_value, trace_id)
	) WITHOUT ROWID`); err != nil {
		return err
	}
	return execSpansDDL(ctx, tx, "span attr index time",
		`CREATE INDEX IF NOT EXISTS idx_span_attr_index_time ON span_attr_index(start_time_us)`)
}
