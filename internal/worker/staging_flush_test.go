package worker

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

type mockStagingRepo struct {
	ready           []string
	spans           []repository.Span
	committed       [][]repository.Span
	committedTraces [][]string
	gcCutoff        time.Time
	gcDeleted       map[int64]int64
	oldest          time.Time
	count           int64
	commits         int
	failCommit      int // the 1-based commit call that fails; 0 never fails
	parts           []partCommit
	newestAsked     int
}

// partCommit records one CommitStagingTracePart call.
type partCommit struct {
	staged, interesting int
	refresh             bool
}

func (m *mockStagingRepo) ReadyNewestStagingTraceIDs(ctx context.Context, c time.Time, n int) ([]string, error) {
	m.newestAsked++
	return m.ReadyStagingTraceIDs(ctx, c, n)
}

func (m *mockStagingRepo) ReadyStagingTraceIDs(_ context.Context, _ time.Time, _ int) ([]string, error) {
	r := m.ready
	m.ready = nil // one-shot so the drain loop terminates
	return r, nil
}
func (m *mockStagingRepo) GetStagingSpansByTraceIDs(_ context.Context, _ []string) ([]repository.Span, error) {
	return m.spans, nil
}
func (m *mockStagingRepo) CommitStagingFlush(_ context.Context, traceIDs []string, interesting []repository.Span) error {
	m.commits++
	if m.commits == m.failCommit {
		return errors.New("commit failed")
	}
	m.committedTraces = append(m.committedTraces, traceIDs)
	m.committed = append(m.committed, interesting)
	return nil
}
func (m *mockStagingRepo) CommitStagingTracePart(_ context.Context, key repository.TraceKey, stagedIDs []int64, interesting []repository.Span, refresh bool) error {
	m.commits++
	if m.commits == m.failCommit {
		return errors.New("commit failed")
	}
	m.committedTraces = append(m.committedTraces, []string{key.TraceID})
	m.committed = append(m.committed, interesting)
	m.parts = append(m.parts, partCommit{len(stagedIDs), len(interesting), refresh})
	return nil
}
func (m *mockStagingRepo) NewestSummaryIngestedAt(_ context.Context) (time.Time, error) {
	return time.Now().Add(-3 * time.Minute), nil
}

func (m *mockStagingRepo) OldestStagingIngestedAt(_ context.Context) (time.Time, error) {
	return m.oldest, nil
}
func (m *mockStagingRepo) DeleteStagingOlderThan(_ context.Context, cutoff time.Time) (map[int64]int64, error) {
	m.gcCutoff = cutoff
	return m.gcDeleted, nil
}
func (m *mockStagingRepo) CountStagingRows(_ context.Context) (int64, error)     { return m.count, nil }
func (m *mockStagingRepo) InsertPromptRecords(_ []repository.PromptRecord) error { return nil }

type countingAcc struct{ n int }

func (c *countingAcc) AddBatch(spans []repository.Span) { c.n += len(spans) }

func TestStagingFlusherFlushOnce(t *testing.T) {
	repo := &mockStagingRepo{
		ready: []string{"tA", "tB"},
		spans: []repository.Span{
			{TraceID: "tA", SpanID: "a1", Status: "unset", DurationUs: 1},
			{TraceID: "tA", SpanID: "a2", Status: "error", DurationUs: 1},
			{TraceID: "tB", SpanID: "b1", Status: "unset", DurationUs: 1},
		},
	}
	acc := &countingAcc{}
	f := NewStagingFlusher(repo, repo, StagingFlusherConfig{SlowThresholdUs: 1000}, nil)
	f.SetAccumulator(acc)

	n, err := f.flushOnce(context.Background())
	if err != nil {
		t.Fatalf("flushOnce: %v", err)
	}
	if n != 2 {
		t.Fatalf("expected 2 traces flushed, got %d", n)
	}
	if acc.n != 3 {
		t.Fatalf("accumulator must see all 3 spans (boring included), got %d", acc.n)
	}
	if len(repo.committed) != 1 {
		t.Fatalf("expected 1 commit, got %d", len(repo.committed))
	}
	// Only trace A (has the error span) is interesting -> its 2 spans stored;
	// boring trace B is dropped.
	if got := len(repo.committed[0]); got != 2 {
		t.Fatalf("expected 2 interesting spans stored (trace A), got %d", got)
	}
	// Both traces are deleted from staging regardless of interesting-ness.
	if len(repo.committedTraces[0]) != 2 {
		t.Fatalf("expected both traces deleted from staging, got %v", repo.committedTraces[0])
	}
}

func TestStagingFlusherGCUsesMaxAge(t *testing.T) {
	repo := &mockStagingRepo{gcDeleted: map[int64]int64{4: 3}, count: 10}
	f := NewStagingFlusher(repo, repo, StagingFlusherConfig{MaxAge: 10 * time.Minute}, nil)
	f.gcOnce(context.Background())
	if age := time.Since(repo.gcCutoff); age < 9*time.Minute || age > 11*time.Minute {
		t.Fatalf("gc cutoff should be ~MaxAge ago, was %v ago", age)
	}
}

// With a disk reading wired in, rows past MaxAge stay until the volume is at the
// drop fraction, and the drop names the lost spans per project.
func TestStagingFlusherGCKeepsUnprocessedRowsWhileTheVolumeHasRoom(t *testing.T) {
	used := 0.60
	cfg := StagingFlusherConfig{MaxAge: time.Hour, DiskUsed: func(context.Context) (float64, bool) { return used, true }}

	repo := &mockStagingRepo{gcDeleted: map[int64]int64{131: 7, 46: 2}, count: 10}
	f := NewStagingFlusher(repo, repo, cfg, nil)
	f.gcOnce(context.Background())
	if !repo.gcCutoff.IsZero() {
		t.Fatal("rows past MaxAge were deleted with the volume at 60%")
	}

	used = 0.93
	var logged bytes.Buffer
	f = NewStagingFlusher(repo, repo, cfg, slog.New(slog.NewTextHandler(&logged, nil)))
	f.gcOnce(context.Background())
	if repo.gcCutoff.IsZero() {
		t.Fatal("rows past MaxAge were kept with the volume at 93%")
	}
	if out := logged.String(); !strings.Contains(out, "131:7") || !strings.Contains(out, "46:2") {
		t.Errorf("drop log does not name the lost spans per project: %s", out)
	}
}

// A disk reading that cannot be taken keeps the rows.
func TestStagingFlusherGCKeepsRowsWhenTheVolumeCannotBeRead(t *testing.T) {
	repo := &mockStagingRepo{gcDeleted: map[int64]int64{1: 1}}
	f := NewStagingFlusher(repo, repo, StagingFlusherConfig{MaxAge: time.Hour,
		DiskUsed: func(context.Context) (float64, bool) { return 0.99, false }}, nil)
	f.gcOnce(context.Background())
	if !repo.gcCutoff.IsZero() {
		t.Fatal("rows were deleted without a disk reading")
	}
}

// The oldest staged span waiting past the limit logs an ERROR, once per
// interval, and below the limit nothing is logged.
func TestStagingFlusherAlertsWhenTheOldestSpanIsStale(t *testing.T) {
	var logged bytes.Buffer
	repo := &mockStagingRepo{count: 5, oldest: time.Now().Add(-45 * time.Minute)}
	f := NewStagingFlusher(repo, repo, StagingFlusherConfig{MaxAge: 12 * time.Hour,
		DiskUsed: func(context.Context) (float64, bool) { return 0.1, true }}, slog.New(slog.NewTextHandler(&logged, nil)))

	f.gcOnce(context.Background())
	f.gcOnce(context.Background())
	if got := strings.Count(logged.String(), "level=ERROR"); got != 1 {
		t.Errorf("%d ERROR lines for a 45 minute backlog over two passes, want 1", got)
	}
	if got := f.OldestStagingAgeSeconds(); got < 44*60 {
		t.Errorf("oldest age gauge = %v s, want about 2700", got)
	}

	logged.Reset()
	repo.oldest = time.Now().Add(-5 * time.Minute)
	f.lastBacklog = time.Time{}
	f.gcOnce(context.Background())
	if strings.Contains(logged.String(), "level=ERROR") {
		t.Errorf("a 5 minute backlog logged an ERROR: %s", logged.String())
	}
}

// A flush that moves rows reports them per second in the staging depth line.
func TestStagingFlusherReportsItsFlushRate(t *testing.T) {
	var logged bytes.Buffer
	repo := &mockStagingRepo{count: 5}
	f := NewStagingFlusher(repo, repo, StagingFlusherConfig{MaxAge: time.Hour,
		DiskUsed: func(context.Context) (float64, bool) { return 0.1, true }}, slog.New(slog.NewTextHandler(&logged, nil)))

	f.gcOnce(context.Background()) // first pass: no interval yet
	if strings.Contains(logged.String(), "flushed_rows_per_s") {
		t.Fatalf("first pass reported a rate: %s", logged.String())
	}
	if err := f.commitChunk(context.Background(), stagingChunk{
		traceIDs: []string{"a"}, spans: make([]repository.Span, 40), interesting: make([]repository.Span, 3),
	}); err != nil {
		t.Fatal(err)
	}
	f.lastRate = f.lastRate.Add(-10 * time.Second)
	logged.Reset()
	f.gcOnce(context.Background())
	if !strings.Contains(logged.String(), "flushed_rows_per_s=3.99") || !strings.Contains(logged.String(), "stored_rows_per_s=0.29") {
		t.Errorf("rate line missing 40 rows over 10 s (4/s) and 3 stored (0.3/s): %s", logged.String())
	}
}
