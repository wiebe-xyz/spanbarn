package repository

import (
	"context"
	"errors"
	"testing"
	"time"
)

// DeleteSpansOlderThan deletes in chunks, so it needs more than one of them
// for a large delete and stops between them on a cancelled ctx.
func TestDeleteSpansOlderThanDeletesEveryChunk(t *testing.T) {
	repo := setupTestDB(t)
	old := time.Now().UTC().Add(-time.Hour)
	if _, err := repo.DB().Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
		INSERT INTO spans (project_id, trace_id, span_id, name, service, start_time, duration_us, status, ingested_at)
		SELECT 1, 't' || i, 's' || i, 'op', 'svc', ?, 1, 'ok', ? FROM n`, 2*spanDeleteChunk+7, old, old); err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	n, err := repo.DeleteSpansOlderThan(cancelled, time.Now().UTC())
	if n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled delete = %d, %v; want 0, context.Canceled", n, err)
	}
	n, err = repo.DeleteSpansOlderThan(context.Background(), time.Now().UTC())
	if err != nil || n != 2*spanDeleteChunk+7 {
		t.Fatalf("delete = %d, %v; want %d", n, err, 2*spanDeleteChunk+7)
	}
}
