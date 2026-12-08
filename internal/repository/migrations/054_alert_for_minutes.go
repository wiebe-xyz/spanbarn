package migrations

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddMigrationContext(up054, down054)
}

// up054 adds how long a metric has to stay over an alert's threshold before the
// alert fires (#655). 0 fires on the newest bucket, which is what existing rules
// get. A run over a database that has the column is a no-op.
func up054(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `ALTER TABLE alerts ADD COLUMN for_minutes INTEGER NOT NULL DEFAULT 0`)
	if err != nil && strings.Contains(err.Error(), "duplicate column") {
		return nil
	}
	return err
}

func down054(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `ALTER TABLE alerts DROP COLUMN for_minutes`)
	return err
}
