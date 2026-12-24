package repository

import (
	"context"
	"testing"
	"time"
)

// InsertSpansStaging stamps ingested_at itself, so the window is tested with a
// cutoff on either side of now.
func TestReadyNewestStagingTraceIDsReturnsTheTailFirst(t *testing.T) {
	repo := setupTestDB(t)
	ctx := context.Background()
	var spans []Span
	for _, id := range []string{"first", "second", "third"} {
		spans = append(spans, tsSpan(id, id+"-s", "", "op", "web", "ok", 1000, 10))
	}
	if err := repo.InsertSpansStaging(ctx, spans); err != nil {
		t.Fatalf("InsertSpansStaging: %v", err)
	}

	got, err := repo.ReadyNewestStagingTraceIDs(ctx, time.Now().Add(time.Minute), 2)
	if err != nil {
		t.Fatalf("ReadyNewestStagingTraceIDs: %v", err)
	}
	if len(got) != 2 || got[0] != "third" || got[1] != "second" {
		t.Fatalf("newest ready = %v, want [third second]", got)
	}
	if got, err := repo.ReadyNewestStagingTraceIDs(ctx, time.Now().Add(-time.Minute), 2); err != nil || len(got) != 0 {
		t.Fatalf("traces still buffering came back: %v, %v", got, err)
	}
}

// More rows than one read covers arrive within the buffering window under load.
// The newest ready traces are behind them and still have to be found.
func TestReadyNewestStagingSkipsTheRowsStillBuffering(t *testing.T) {
	ctx := context.Background()
	repo := setupTestDB(t)
	cutoff := time.Now().Add(-time.Hour)
	if got, err := repo.ReadyNewestStagingTraceIDs(ctx, cutoff, 2); err != nil || len(got) != 0 {
		t.Fatalf("empty table: %v, %v", got, err)
	}
	fillStaging(t, repo, stagingHeadRows+600, 500)

	got, err := repo.ReadyNewestStagingTraceIDs(ctx, cutoff, 2)
	if err != nil {
		t.Fatalf("ReadyNewestStagingTraceIDs: %v", err)
	}
	if len(got) != 2 || got[0] != "trace-50" || got[1] != "trace-49" {
		t.Fatalf("newest ready = %v, want [trace-50 trace-49]", got)
	}
}
