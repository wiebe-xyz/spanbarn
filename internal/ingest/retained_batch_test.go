package ingest

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// storeOf is an insert that fails while failing is set and keeps what it stores.
type storeOf struct {
	failing bool
	stored  []int
}

func (s *storeOf) insert(_ context.Context, recs []int) error {
	if s.failing {
		return errors.New("queue: lpush metrics: dial tcp: lookup spanbarn-redis-queue: i/o timeout")
	}
	s.stored = append(s.stored, recs...)
	return nil
}

// A flush the queue refuses keeps its records for the next flush (SPA-82): the
// queue Redis restart of 2026-12-06 lost 90 metric records.
func TestRetainedBatchKeepsRecordsOfAFailedFlush(t *testing.T) {
	var logs bytes.Buffer
	store := &storeOf{failing: true}
	b := newRetainedBatch("metrics", 100, slog.New(slog.NewTextHandler(&logs, nil)), store.insert)

	b.add([]int{1, 2, 3})
	b.flush()
	b.add([]int{4, 5})
	b.flush()
	if len(store.stored) != 0 || b.size() != 5 {
		t.Fatalf("after two failed flushes stored = %v, waiting = %d, want none and 5", store.stored, b.size())
	}

	store.failing = false
	b.flush()
	if len(store.stored) != 5 || b.size() != 0 {
		t.Fatalf("after recovery stored = %v, waiting = %d, want 5 and none", store.stored, b.size())
	}
	if !strings.Contains(logs.String(), "metrics insert recovered after a failed flush") || strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("want one recovery line and no ERROR:\n%s", logs.String())
	}
}

// Past max the oldest records go, the newest stay, and the ERROR line counts
// what went.
func TestRetainedBatchDropsTheOldestBeyondItsBound(t *testing.T) {
	var logs bytes.Buffer
	store := &storeOf{failing: true}
	b := newRetainedBatch("metrics", 3, slog.New(slog.NewTextHandler(&logs, nil)), store.insert)

	b.add([]int{1, 2, 3, 4, 5})
	b.flush()
	store.failing = false
	b.flush()
	if len(store.stored) != 3 || store.stored[0] != 3 || store.stored[2] != 5 {
		t.Fatalf("stored = %v, want [3 4 5]", store.stored)
	}
	b.finish()
	if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "count=2") {
		t.Errorf("want an ERROR line counting the 2 dropped records:\n%s", logs.String())
	}
}

// Records still waiting when the handler stops are lost and counted.
func TestRetainedBatchCountsWhatShutdownLoses(t *testing.T) {
	var logs bytes.Buffer
	store := &storeOf{failing: true}
	b := newRetainedBatch("logs", 100, slog.New(slog.NewTextHandler(&logs, nil)), store.insert)

	b.add([]int{1, 2, 3, 4})
	b.finish()
	if !strings.Contains(logs.String(), "logs insert failed") || !strings.Contains(logs.String(), "count=4") {
		t.Errorf("want an ERROR line counting the 4 records:\n%s", logs.String())
	}
}
