package engine

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pressly/goose/v3"
)

// The spans family has its own migration track, recorded in spansVersionTable
// of whichever file holds the family: the spans file in the split layout, main
// in the single-file layout. Main-track migrations must not touch span-family
// tables any more: in the split layout main does not have them. A schema
// change to a span-family table is a new entry in spansMigrations.
const spansVersionTable = "goose_spans_version"

// spansBaselineVersion is the main-track version whose span-family schema the
// spans track starts from.
const spansBaselineVersion = 41

func spansMigrations() []*goose.Migration {
	return []*goose.Migration{
		goose.NewGoMigration(1, &goose.GoFunc{RunTx: spansBaselineUp}, nil),
		goose.NewGoMigration(2, &goose.GoFunc{RunTx: spansErrorExemplarsUp}, nil),
		goose.NewGoMigration(3, &goose.GoFunc{RunTx: spansSampleWeightsUp}, nil),
		goose.NewGoMigration(4, &goose.GoFunc{RunTx: spansSpanRollupsUp}, nil),
		goose.NewGoMigration(5, &goose.GoFunc{RunTx: spansSpanEdgesUp}, nil),
		goose.NewGoMigration(6, &goose.GoFunc{RunTx: spansErrorTraceIndexesUp}, nil),
		goose.NewGoMigration(7, &goose.GoFunc{RunTx: spansErrorSummaryIndexesUp}, nil),
		goose.NewGoMigration(8, &goose.GoFunc{RunTx: spansTraceIndexCoveringUp}, nil),
		goose.NewGoMigration(9, &goose.GoFunc{RunTx: spansCleanSummaryIndexUp}, nil),
		goose.NewGoMigration(10, &goose.GoFunc{RunTx: spansAggregatesEnvironmentUp}, nil),
		goose.NewGoMigration(11, &goose.GoFunc{RunTx: spansSpanRollupsEnvironmentUp}, nil),
		goose.NewGoMigration(12, &goose.GoFunc{RunTx: spansSpanEdgesEnvironmentUp}, nil),
		goose.NewGoMigration(13, &goose.GoFunc{RunTx: spansAttrIndexUp}, nil),
	}
}

// MigrateSpans runs the spans migration track against db. goose runs the
// track on one pinned connection and writable handles have only one, so every
// spans migration runs inside the transaction goose passes (GoFunc.RunTx).
func MigrateSpans(ctx context.Context, db *sql.DB) error {
	_, err := migrateSpans(ctx, db)
	return err
}

// migrateSpans is MigrateSpans returning the migrations it applied, with how
// long each took.
func migrateSpans(ctx context.Context, db *sql.DB) ([]*goose.MigrationResult, error) {
	p, err := goose.NewProvider(goose.DialectSQLite3, db, nil,
		goose.WithDisableGlobalRegistry(true),
		goose.WithTableName(spansVersionTable),
		goose.WithGoMigrations(spansMigrations()...),
	)
	if err != nil {
		return nil, err
	}
	return p.Up(ctx)
}

// spansBaselineUp creates the span-family tables and indexes as main-track
// migrations 1 to spansBaselineVersion leave them. Every statement carries IF
// NOT EXISTS, so on a single-file database, where those migrations already
// created them, it changes nothing.
func spansBaselineUp(ctx context.Context, tx *sql.Tx) error {
	ddl, err := familyBaselineDDL(ctx, FamilySpans.Tables())
	if err != nil {
		return err
	}
	for _, stmt := range ddl {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("spans baseline: %w", err)
		}
	}
	return nil
}

var createPrefix = regexp.MustCompile(`(?i)^CREATE\s+(UNIQUE\s+)?(TABLE|INDEX)\s+(IF\s+NOT\s+EXISTS\s+)?`)

// familyBaselineDDL migrates a scratch database to spansBaselineVersion and
// reads back the schema of tables, with IF NOT EXISTS added. Reading it from the
// migrated schema keeps one definition of these tables: migrations 1 to 41 stay
// the source, and a baseline cannot drift from what they build.
//
// The scratch database is a file in a temporary directory: goose holds one
// connection for the whole run while some migrations open another, and every
// connection to ":memory:" would get a database of its own.
func familyBaselineDDL(ctx context.Context, tables []string) ([]string, error) {
	dir, err := os.MkdirTemp("", "spanbarn-baseline-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	scratch, err := sql.Open("sqlite", filepath.Join(dir, "scratch.db"))
	if err != nil {
		return nil, err
	}
	defer scratch.Close()

	p, err := goose.NewProvider(goose.DialectSQLite3, scratch, nil)
	if err != nil {
		return nil, err
	}
	if _, err := p.UpTo(ctx, spansBaselineVersion); err != nil {
		return nil, fmt.Errorf("migrate scratch database: %w", err)
	}

	args := make([]any, len(tables))
	for i, t := range tables {
		args[i] = t
	}
	rows, err := scratch.QueryContext(ctx, `SELECT sql FROM sqlite_master
		WHERE tbl_name IN (`+placeholderList(len(tables))+`) AND sql IS NOT NULL
		ORDER BY type = 'index', rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ddl []string
	for rows.Next() {
		var stmt string
		if err := rows.Scan(&stmt); err != nil {
			return nil, err
		}
		ddl = append(ddl, createPrefix.ReplaceAllStringFunc(stmt, ifNotExists))
	}
	return ddl, rows.Err()
}

func ifNotExists(prefix string) string {
	m := createPrefix.FindStringSubmatch(prefix)
	out := "CREATE "
	if m[1] != "" {
		out += "UNIQUE "
	}
	return out + strings.ToUpper(m[2]) + " IF NOT EXISTS "
}

// spansErrorExemplarsUp adds error_exemplars (issue #320): one trace per
// (project, service, operation, UTC day) of an error span. Retention keeps
// the error_samples and trace summary of a listed trace past the error cutoff,
// until the exemplar window ends, so an error that happens a few times a day
// still has a trace to read after the bulk of its samples are gone.
//
// day is the UTC date (YYYY-MM-DD) of the error span's start. The primary key
// makes the first recorded trace of a day the exemplar; later ones are
// ignored. The trace index serves the NOT EXISTS checks in retention.
func spansErrorExemplarsUp(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS error_exemplars (
			project_id INTEGER NOT NULL,
			service    TEXT NOT NULL,
			name       TEXT NOT NULL,
			day        TEXT NOT NULL,
			trace_id   TEXT NOT NULL,
			PRIMARY KEY (project_id, service, name, day)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_error_exemplars_trace ON error_exemplars(project_id, trace_id)`,
		`CREATE INDEX IF NOT EXISTS idx_error_exemplars_day ON error_exemplars(day)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("error exemplars: %w", err)
		}
	}
	return nil
}
