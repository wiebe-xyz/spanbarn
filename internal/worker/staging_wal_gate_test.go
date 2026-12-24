package worker

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

func walGateFixture(wal *int64, ok bool, logged *bytes.Buffer) (*StagingFlusher, *mockStagingRepo) {
	repo := &mockStagingRepo{
		ready: []string{"tA"},
		spans: []repository.Span{{TraceID: "tA", SpanID: "a1", Status: "error", DurationUs: 1}},
	}
	f := NewStagingFlusher(repo, repo, StagingFlusherConfig{
		SlowThresholdUs: 1000,
		PauseAtWALBytes: 1000,
		WALBytes:        func(context.Context) (int64, bool) { return *wal, ok },
	}, slog.New(slog.NewTextHandler(logged, nil)))
	f.SetAccumulator(&countingAcc{})
	return f, repo
}

func TestStagingFlushPausesWhileTheWALIsOverTheLimit(t *testing.T) {
	var logged bytes.Buffer
	wal := int64(5000)
	f, repo := walGateFixture(&wal, true, &logged)

	if !f.flushTick(context.Background()) {
		t.Fatal("flushTick reported a stopped context")
	}
	if repo.commits != 0 {
		t.Fatalf("flush wrote %d commits with the WAL over the limit", repo.commits)
	}
	if !strings.Contains(logged.String(), "paused until a checkpoint") {
		t.Errorf("no pause message logged: %q", logged.String())
	}

	wal = 10 // a checkpoint truncated the log
	f.flushTick(context.Background())
	if repo.commits == 0 {
		t.Fatal("flush did not resume after the WAL shrank")
	}
}

func TestStagingFlushRunsWhenTheWALSizeCannotBeRead(t *testing.T) {
	var logged bytes.Buffer
	wal := int64(5000)
	f, repo := walGateFixture(&wal, false, &logged)
	f.flushTick(context.Background())
	if repo.commits == 0 {
		t.Fatal("an unreadable WAL size stopped the flush")
	}
}

// Every second batch of a tick starts from the newest rows, so a backlog does
// not hide fresh traces.
func TestFlushTickAlternatesOldestAndNewest(t *testing.T) {
	var logged bytes.Buffer
	wal := int64(0)
	f, repo := walGateFixture(&wal, true, &logged)
	f.cfg.BatchTraces = 1
	f.flushTick(context.Background())
	if repo.newestAsked != 1 {
		t.Fatalf("newest rows asked %d times after a full first batch, want 1", repo.newestAsked)
	}
}

// A read that stays open keeps the log from being truncated, so past the
// longest pause the flush runs anyway, one batch from each end.
func TestStagingFlushRunsSmallBatchesPastTheLongestPause(t *testing.T) {
	var logged bytes.Buffer
	wal := int64(5000)
	f, repo := walGateFixture(&wal, true, &logged)
	f.cfg.BatchTraces = 1
	f.cfg.MaxWALPause = time.Minute
	f.flushTick(context.Background())
	if repo.commits != 0 {
		t.Fatal("flushed before the longest pause had passed")
	}

	f.walPausedSince = time.Now().Add(-2 * time.Minute)
	f.lastWALPause = time.Time{}
	f.flushTick(context.Background())
	// The fixture hands out its one trace once, so the batch from the newest
	// end finds nothing to commit.
	if repo.commits != 1 || repo.newestAsked != 1 {
		t.Fatalf("commits = %d, newest asks = %d past the longest pause, want 1 and 1", repo.commits, repo.newestAsked)
	}
	if !strings.Contains(logged.String(), "small batches") {
		t.Errorf("no warning logged: %q", logged.String())
	}
}
