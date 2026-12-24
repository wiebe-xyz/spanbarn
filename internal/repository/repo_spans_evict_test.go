package repository

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

// DeleteSpansOlderThan deletes in chunks, so it needs more than one of them
// for a large delete and stops between them on a cancelled ctx.
func TestDeleteSpansOlderThanDeletesEveryChunk(t *testing.T) {
	repo := setupTestDB(t)
	p, err := repo.CreateProject("proj", "Proj")
	if err != nil {
		t.Fatal(err)
	}
	spans := make([]Span, 2*spanDeleteChunk+7)
	for i := range spans {
		id := strconv.Itoa(i)
		spans[i] = makeSpan(p.ID, "t"+id, "s"+id, "web", "op", "ok", 100)
	}
	if err := repo.InsertSpans(spans); err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	n, err := repo.DeleteSpansOlderThan(cancelled, time.Now().Add(time.Hour))
	if n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled delete = %d, %v; want 0, context.Canceled", n, err)
	}
	n, err = repo.DeleteSpansOlderThan(context.Background(), time.Now().Add(time.Hour))
	if err != nil || n != 2*spanDeleteChunk+7 {
		t.Fatalf("delete = %d, %v; want %d", n, err, 2*spanDeleteChunk+7)
	}
}
