package repository

import (
	"context"
	"testing"
	"time"
)

// GetTraceByID returns the spans of one trace in start order and nothing of
// the other traces.
func TestGetTraceByIDReturnsOneTraceInStartOrder(t *testing.T) {
	repo := setupTestDB(t)
	if err := repo.InsertSpans([]Span{
		tsSpan("t1", "late", "root", "child", "web", "ok", 300, 10),
		tsSpan("t1", "root", "", "root", "web", "ok", 100, 500),
		tsSpan("t2", "other", "", "root", "web", "ok", 200, 10),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetTraceByID("t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].SpanID != "root" || got[1].SpanID != "late" {
		t.Fatalf("got %+v, want spans root then late", got)
	}

	none, err := repo.GetTraceByID("missing")
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Errorf("got %d spans for an unknown trace, want 0", len(none))
	}
}

// CountSpansOlderThan counts the spans DeleteSpansOlderThan would remove.
func TestCountSpansOlderThanMatchesDelete(t *testing.T) {
	repo := setupTestDB(t)
	if err := repo.InsertSpans([]Span{
		tsSpan("t1", "s1", "", "op", "web", "ok", 100, 10),
		tsSpan("t1", "s2", "s1", "op", "web", "ok", 200, 10),
	}); err != nil {
		t.Fatal(err)
	}

	before, err := repo.CountSpansOlderThan(t.Context(), time.Now().UTC().Add(-time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if before != 0 {
		t.Errorf("counted %d spans older than an hour, want 0", before)
	}

	cutoff := time.Now().UTC().Add(time.Hour)
	capped, err := repo.CountSpansOlderThan(t.Context(), cutoff, 1)
	if err != nil {
		t.Fatal(err)
	}
	if capped != 1 {
		t.Fatalf("counted %d spans with a limit of 1", capped)
	}
	n, err := repo.CountSpansOlderThan(t.Context(), cutoff, 10)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("counted %d spans, want 2", n)
	}
	deleted, err := repo.DeleteSpansOlderThan(context.Background(), cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != n {
		t.Errorf("deleted %d spans, counted %d", deleted, n)
	}
}
