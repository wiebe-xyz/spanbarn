package repository

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestProjectIDsListsEveryProjectOnce(t *testing.T) {
	repo := setupCombinedTestDB(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`CREATE TABLE scratch (project_id INTEGER NOT NULL)`,
		`CREATE INDEX idx_scratch_project ON scratch(project_id)`,
	} {
		if _, err := repo.DB().Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	got, err := projectIDs(ctx, repo.DB(), "scratch")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("empty table: got %v, want none", got)
	}

	// 0 is the project of SpanBarn's own telemetry.
	if _, err := repo.DB().Exec(`INSERT INTO scratch VALUES (7), (0), (3), (7), (3), (7), (95)`); err != nil {
		t.Fatal(err)
	}
	got, err = projectIDs(ctx, repo.DB(), "scratch")
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{0, 3, 7, 95}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Shard expiry lists a shard's projects inside a write slot, so the listing
// must seek the project index on every sharded table. A scan of the table or of
// the whole index grows with the rows in the shard.
func TestProjectIDsPlanSeeksOnEveryShardedTable(t *testing.T) {
	repo := setupCombinedTestDB(t)
	for _, table := range []string{"spans", "logs", "metrics", "prompt_records"} {
		rows, err := repo.DB().Query("EXPLAIN QUERY PLAN " + projectIDsSQL(table))
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()

		seeks := 0
		for _, line := range plan {
			if strings.HasPrefix(line, "SCAN "+table) {
				t.Errorf("%s: scans instead of seeking:\n%s", table, strings.Join(plan, "\n"))
			}
			if strings.HasPrefix(line, "SEARCH "+table+" USING COVERING INDEX") {
				seeks++
			}
		}
		if seeks != 2 {
			t.Errorf("%s: %d index seeks in the plan, want 2:\n%s", table, seeks, strings.Join(plan, "\n"))
		}
	}
}
