package engine

import (
	"context"
	"testing"
)

// The migration creates the table and its time index, and a second run on the
// same file changes nothing.
func TestSpansAttrIndexMigrationIsRepeatable(t *testing.T) {
	db := spansWriter(t)
	ctx := context.Background()
	for run := 1; run <= 2; run++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := spansAttrIndexUp(ctx, tx); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name IN ('span_attr_index', 'idx_span_attr_index_time')`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("schema objects = %d, %v; want 2", n, err)
	}
}

// A statement that fails comes back as an error: on a finished transaction
// and on a file where the index name is taken by a table.
func TestSpansAttrIndexMigrationReportsFailures(t *testing.T) {
	db := spansWriter(t)
	ctx := context.Background()

	done, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := done.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := spansAttrIndexUp(ctx, done); err == nil {
		t.Error("a finished transaction ran the migration")
	}

	for _, q := range []string{`DROP INDEX IF EXISTS idx_span_attr_index_time`, `CREATE TABLE idx_span_attr_index_time (x INTEGER)`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := spansAttrIndexUp(ctx, tx); err == nil {
		t.Error("the index name taken by a table did not fail the migration")
	}
}
