package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// fillStaging inserts n staged rows, ~1 KB each, in ten-row traces. The first
// old rows carry an ingested_at in the past; the rest are current.
func fillStaging(t *testing.T, repo *Repository, n, old int) {
	t.Helper()
	err := repo.execLow(engine.FamilySpans, func(db *sql.DB) error {
		_, err := db.Exec(fmt.Sprintf(`WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM c WHERE i < %d)
		INSERT INTO spans_staging (project_id, trace_id, span_id, name, service, start_time_us, duration_us, attributes, ingested_at)
		SELECT 1, 'trace-' || (i / 10), 'span-' || i, 'op', 'svc', 1, 1, printf('%%.*c', 1000, 'x'),
		       CASE WHEN i <= %d THEN datetime('now', '-3 hours') ELSE datetime('now') END
		FROM c`, n, old))
		return err
	})
	if err != nil {
		t.Fatalf("fill staging: %v", err)
	}
}

// The two queries the flusher runs every pass read the head of the staging
// table only, so they cost the same however large it grows. Both used to read
// every row, which held the writer 35 s a minute at 1.7M rows. Old rows placed
// behind the head, which ids in insert order never produce, show how far a
// query reads: one that stays at the head does not see them.
func TestStagingHeadQueriesReadTheHeadOnly(t *testing.T) {
	ctx := context.Background()
	repo := setupTestDB(t)
	head := max(stagingHeadRows, retentionDeleteBatch)
	fillStaging(t, repo, head+100, 0)
	err := repo.execLow(engine.FamilySpans, func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE spans_staging SET ingested_at = datetime('now', '-48 hours') WHERE id > ?`, head)
		return err
	})
	if err != nil {
		t.Fatalf("age the tail: %v", err)
	}

	ids, err := repo.ReadyStagingTraceIDs(ctx, time.Now().Add(-time.Hour), 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 {
		t.Errorf("ReadyStagingTraceIDs found %d traces behind the head", len(ids))
	}
	n, err := repo.DeleteStagingOlderThan(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 0 {
		t.Errorf("DeleteStagingOlderThan deleted %v behind the head", n)
	}
}

func TestStagingHeadQueriesKeepTheirMeaning(t *testing.T) {
	ctx := context.Background()
	repo := setupTestDB(t)
	fillStaging(t, repo, 5_000, 300)

	ids, err := repo.ReadyStagingTraceIDs(ctx, time.Now().Add(-time.Hour), 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 31 { // rows 1..300 touch traces 0..30
		t.Errorf("ready traces = %d, want 31", len(ids))
	}
	if ids[0] != "trace-0" {
		t.Errorf("first ready trace = %q, want the oldest, trace-0", ids[0])
	}

	n, err := repo.DeleteStagingOlderThan(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if n[1] != 300 {
		t.Errorf("deleted %v, want the 300 old rows of project 1", n)
	}
	if left, _ := repo.CountStagingRows(ctx); left != 4_700 {
		t.Errorf("%d rows left, want 4700", left)
	}
}

// Rows inserted later get higher ids and later ingested_at, including a batch
// the worker replays after a restart or a Redis reclaim: ingested_at is the time
// of the insert, so id order follows it. The head queries rely on this.
func TestStagingIngestedAtFollowsIdAcrossReplays(t *testing.T) {
	ctx := context.Background()
	repo := setupTestDB(t)
	batch := []Span{stagingSpan("t1", "a", "unset"), stagingSpan("t1", "b", "unset")}
	for i := 0; i < 3; i++ { // the same batch inserted again, as a reclaim does
		if err := repo.InsertSpansStaging(ctx, batch); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1100 * time.Millisecond)
	}
	var inversions int
	if err := repo.db.QueryRow(`SELECT COUNT(*) FROM spans_staging a JOIN spans_staging b ON b.id > a.id AND b.ingested_at < a.ingested_at`).Scan(&inversions); err != nil {
		t.Fatal(err)
	}
	if inversions != 0 {
		t.Errorf("%d row pairs have a later id with an earlier ingested_at", inversions)
	}
}
