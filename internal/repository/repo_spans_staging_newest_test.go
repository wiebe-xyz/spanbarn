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
