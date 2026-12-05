package worker

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/sampling"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// mockRepo implements the Repository interface for testing.
type mockRepo struct {
	mu    sync.Mutex
	spans []repository.Span
	err   error
	calls int
}

func (m *mockRepo) InsertSpans(_ context.Context, spans []repository.Span) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.err != nil {
		return m.err
	}
	m.spans = append(m.spans, spans...)
	return nil
}

func (m *mockRepo) InsertSpansStaging(_ context.Context, spans []repository.Span) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.err != nil {
		return m.err
	}
	m.spans = append(m.spans, spans...)
	return nil
}

func (m *mockRepo) InsertPromptRecords(_ context.Context, _ []repository.PromptRecord) error {
	return nil
}

func (m *mockRepo) getSpans() []repository.Span {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]repository.Span, len(m.spans))
	copy(cp, m.spans)
	return cp
}

func (m *mockRepo) getCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func TestWorkerProcessesBatch(t *testing.T) {
	dir := t.TempDir()
	sp, err := spool.NewSpool(dir, spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()

	// Write some records to spool.
	records := make([]model.SpanRecord, 5)
	for i := range records {
		records[i] = model.SpanRecord{
			ProjectID:   1,
			TraceID:     fmt.Sprintf("trace-%d", i),
			SpanID:      fmt.Sprintf("span-%d", i),
			Name:        fmt.Sprintf("op-%d", i),
			Service:     "test-svc",
			Kind:        "SERVER",
			Status:      "OK",
			StartTimeUs: int64(i * 1000),
			DurationUs:  500,
		}
	}
	if err := sp.Write(records); err != nil {
		t.Fatal(err)
	}

	repo := &mockRepo{}
	logger := slog.Default()
	w := NewWorker(sp, repo, logger)

	w.ProcessOnce(context.Background())

	got := repo.getSpans()
	if len(got) != 5 {
		t.Fatalf("ProcessOnce inserted %d spans, want 5", len(got))
	}
	for i, s := range got {
		want := fmt.Sprintf("span-%d", i)
		if s.SpanID != want {
			t.Errorf("spans[%d].SpanID = %q, want %q", i, s.SpanID, want)
		}
	}

	// Verify cursor advanced: another ProcessOnce should find nothing new.
	w.ProcessOnce(context.Background())
	if len(repo.getSpans()) != 5 {
		t.Fatalf("second ProcessOnce should not have added more spans, got %d", len(repo.getSpans()))
	}
}

func TestWorkerRetries(t *testing.T) {
	dir := t.TempDir()
	sp, err := spool.NewSpool(dir, spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()

	records := []model.SpanRecord{{
		ProjectID: 1,
		SpanID:    "retry-span",
		Name:      "op",
		Service:   "svc",
		Kind:      "SERVER",
		Status:    "OK",
	}}
	if err := sp.Write(records); err != nil {
		t.Fatal(err)
	}

	repo := &mockRepo{err: fmt.Errorf("storage unavailable")}
	w := NewWorker(sp, repo, slog.Default())
	w.retryBaseDelay = time.Millisecond

	w.ProcessOnce(context.Background())

	// Should have retried maxRetries times.
	if repo.getCalls() != maxRetries {
		t.Fatalf("expected %d retry calls, got %d", maxRetries, repo.getCalls())
	}

	// Error count should be incremented.
	_, errCount, _ := w.GetMetrics()
	if errCount != 1 {
		t.Fatalf("error count = %d, want 1", errCount)
	}
}

// mockAggregator records spans passed to AggregateSpans for test assertions.
type mockAggregator struct {
	mu    sync.Mutex
	spans []repository.Span
	err   error
}

func (m *mockAggregator) AggregateSpans(_ context.Context, spans []repository.Span) ([]repository.Aggregate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	m.spans = append(m.spans, spans...)
	return nil, nil
}

func (m *mockAggregator) Persist(_ context.Context, _ []repository.Aggregate) error { return nil }

func (m *mockAggregator) getSpans() []repository.Span {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]repository.Span, len(m.spans))
	copy(cp, m.spans)
	return cp
}

func TestWorkerInlineAggregation(t *testing.T) {
	dir := t.TempDir()
	sp, err := spool.NewSpool(dir, spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()

	records := make([]model.SpanRecord, 3)
	for i := range records {
		records[i] = model.SpanRecord{
			ProjectID: 1, SpanID: fmt.Sprintf("agg-span-%d", i),
			Name: "op", Service: "svc", Kind: "SERVER", Status: "OK",
		}
	}
	if err := sp.Write(records); err != nil {
		t.Fatal(err)
	}

	repo := &mockRepo{}
	agg := &mockAggregator{}
	rollups := &countingAcc{}
	w := NewWorker(sp, repo, slog.Default())
	w.SetAggregator(agg)
	w.SetSpanRollups(rollups)
	w.ProcessOnce(context.Background())

	if len(repo.getSpans()) != 3 {
		t.Fatalf("expected 3 spans inserted, got %d", len(repo.getSpans()))
	}
	if len(agg.getSpans()) != 3 {
		t.Fatalf("expected 3 spans aggregated inline, got %d", len(agg.getSpans()))
	}
	if rollups.n != 3 {
		t.Fatalf("expected 3 spans passed to span rollups, got %d", rollups.n)
	}
}

func TestWorkerNoAggregationOnInsertFailure(t *testing.T) {
	dir := t.TempDir()
	sp, err := spool.NewSpool(dir, spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()

	_ = sp.Write([]model.SpanRecord{{ProjectID: 1, SpanID: "s", Name: "op", Service: "svc"}})

	repo := &mockRepo{err: fmt.Errorf("db down")}
	agg := &mockAggregator{}
	w := NewWorker(sp, repo, slog.Default())
	w.SetAggregator(agg)
	w.retryBaseDelay = time.Millisecond
	w.ProcessOnce(context.Background())

	if len(agg.getSpans()) != 0 {
		t.Fatal("aggregator should not be called when insert fails")
	}
}

func TestWorkerGracefulShutdown(t *testing.T) {
	dir := t.TempDir()
	sp, err := spool.NewSpool(dir, spool.DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()

	records := make([]model.SpanRecord, 3)
	for i := range records {
		records[i] = model.SpanRecord{
			ProjectID: 1,
			SpanID:    fmt.Sprintf("shutdown-span-%d", i),
			Name:      "op",
			Service:   "svc",
			Kind:      "SERVER",
			Status:    "OK",
		}
	}
	if err := sp.Write(records); err != nil {
		t.Fatal(err)
	}

	repo := &mockRepo{}
	w := NewWorker(sp, repo, slog.Default())

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		w.Run(ctx)
		close(done)
	}()

	// Cancel immediately — the worker should still process the final batch.
	time.Sleep(10 * time.Millisecond)
	cancel()

	select {
	case <-done:
		// Worker exited.
	case <-time.After(5 * time.Second):
		t.Fatal("Worker did not shut down within 5 seconds")
	}

	got := repo.getSpans()
	if len(got) != 3 {
		t.Fatalf("after shutdown, got %d spans, want 3", len(got))
	}
}

func TestClassifyInteresting(t *testing.T) {
	spans := []repository.Span{
		{TraceID: "t1", SpanID: "s1", Status: "ok", DurationUs: 100},       // boring
		{TraceID: "t2", SpanID: "s2", Status: "error", DurationUs: 100},    // error → interesting
		{TraceID: "t2", SpanID: "s3", Status: "ok", DurationUs: 100},       // boring but co-trace with error → promoted
		{TraceID: "t3", SpanID: "s4", Status: "ok", DurationUs: 2_000_000}, // slow → interesting
		{TraceID: "t3", SpanID: "s5", Status: "ok", DurationUs: 50},        // boring but co-trace with slow → promoted
	}

	result := classifyInteresting(spans, 1_000_000)

	if len(result) != 4 {
		t.Fatalf("expected 4 interesting spans, got %d", len(result))
	}
	// t1 (boring, no interesting co-trace) must be absent.
	for _, s := range result {
		if s.SpanID == "s1" {
			t.Error("boring span s1 should not appear in interesting set")
		}
	}
}

func TestClassifyInterestingAllBoring(t *testing.T) {
	spans := []repository.Span{
		{TraceID: "t1", SpanID: "s1", Status: "ok", DurationUs: 50},
		{TraceID: "t2", SpanID: "s2", Status: "ok", DurationUs: 100},
	}
	result := classifyInteresting(spans, 1_000_000)
	if result != nil {
		t.Fatalf("expected nil for all-boring batch, got %v", result)
	}
}

func TestClassifyInterestingNoThreshold(t *testing.T) {
	spans := []repository.Span{
		{TraceID: "t1", SpanID: "s1", Status: "ok", DurationUs: 50},
	}
	// threshold=0 means no filter — all spans are interesting.
	result := classifyInteresting(spans, 0)
	if len(result) != 1 {
		t.Fatalf("threshold=0 should pass all spans, got %d", len(result))
	}
}

// mockAccumulator records AddBatch calls for testing.
type mockAccumulator struct {
	mu    sync.Mutex
	added []repository.Span
}

func (m *mockAccumulator) AddBatch(spans []repository.Span) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added = append(m.added, spans...)
}

func (m *mockAccumulator) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.added)
}

func TestRedisWorkerBoringBypass(t *testing.T) {
	repo := &mockRepo{}
	acc := &mockAccumulator{}

	records := []model.SpanRecord{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Name: "op", Service: "svc", Status: "OK", DurationUs: 50},        // boring
		{ProjectID: 1, TraceID: "t2", SpanID: "s2", Name: "op", Service: "svc", Status: "error", DurationUs: 50},     // error
		{ProjectID: 1, TraceID: "t2", SpanID: "s3", Name: "op", Service: "svc", Status: "OK", DurationUs: 50},        // boring, co-trace with error → promoted
		{ProjectID: 1, TraceID: "t3", SpanID: "s4", Name: "op", Service: "svc", Status: "OK", DurationUs: 2_000_000}, // slow
	}

	rw := &RedisWorker{repo: repo, logger: slog.Default()}
	rw.SetAccumulator(acc)
	rw.SetConfig(WorkerConfig{SlowThresholdUs: 1_000_000})

	rw.processBatch(context.Background(), records, nil)

	// All 4 spans fed to accumulator.
	if acc.count() != 4 {
		t.Errorf("accumulator received %d spans, want 4", acc.count())
	}

	// Only 3 interesting spans written to SQLite (s1 is boring with no interesting co-trace).
	inserted := repo.getSpans()
	if len(inserted) != 3 {
		t.Errorf("inserted %d spans to SQLite, want 3", len(inserted))
	}
	for _, s := range inserted {
		if s.SpanID == "s1" {
			t.Error("boring span s1 should not be in SQLite")
		}
	}
}

// mockBoringPolicy implements BoringPolicyReader for testing.
type mockBoringPolicy struct {
	ratio        int
	verboseUntil time.Time
	minPerMinute int
	minPerHour   int
}

func (m *mockBoringPolicy) SampleRatio(_ int64) int        { return m.ratio }
func (m *mockBoringPolicy) VerboseUntil(_ int64) time.Time { return m.verboseUntil }
func (m *mockBoringPolicy) MinTracesPerMinute(_ int64) int { return m.minPerMinute }
func (m *mockBoringPolicy) MinTracesPerHour(_ int64) int   { return m.minPerHour }

func TestClassifyForStorageBoringPolicy(t *testing.T) {
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Status: "ok", DurationUs: 100},    // boring
		{ProjectID: 1, TraceID: "t2", SpanID: "s2", Status: "ok", DurationUs: 100},    // boring
		{ProjectID: 1, TraceID: "t3", SpanID: "s3", Status: "error", DurationUs: 100}, // interesting
	}

	rw := &RedisWorker{cfg: WorkerConfig{SlowThresholdUs: 1_000_000}}

	// No policy: boring traces are dropped.
	result := rw.classifyForStorage(spans)
	if len(result) != 1 {
		t.Fatalf("no policy: want 1 interesting span, got %d", len(result))
	}

	// Policy ratio=1: keep all boring traces (all spans).
	rw.boringPolicy = &mockBoringPolicy{ratio: 1}
	result = rw.classifyForStorage(spans)
	if len(result) != 3 {
		t.Fatalf("ratio=1: want all 3 spans, got %d", len(result))
	}
}

// TestClassifyStampsBoringExpiry verifies classification stamps sampled-boring
// spans with expires_at = ingested_at + BoringRetention, while interesting spans
// are left unstamped (nil) so only the cheap indexed cleanup — not the aggregate
// pass — reclaims boring spans.
func TestClassifyStampsBoringExpiry(t *testing.T) {
	ingested := time.Now().Add(-time.Minute).UTC()
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "boring", SpanID: "b1", Status: "ok", DurationUs: 100, IngestedAt: ingested},
		{ProjectID: 1, TraceID: "err", SpanID: "e1", Status: "error", DurationUs: 100, IngestedAt: ingested},
	}

	rw := &RedisWorker{cfg: WorkerConfig{SlowThresholdUs: 1_000_000, BoringRetention: 30 * time.Minute}}
	rw.boringPolicy = &mockBoringPolicy{ratio: 1} // keep boring traces

	result := rw.classifyForStorage(spans)

	byID := make(map[string]repository.Span, len(result))
	for _, s := range result {
		byID[s.SpanID] = s
	}
	boring, ok := byID["b1"]
	if !ok {
		t.Fatal("boring span was not kept")
	}
	if boring.ExpiresAt == nil {
		t.Fatal("boring span must be stamped with expires_at")
	}
	if want := ingested.Add(30 * time.Minute); !boring.ExpiresAt.Equal(want) {
		t.Fatalf("boring expires_at = %v, want %v", boring.ExpiresAt, want)
	}
	if interesting, ok := byID["e1"]; !ok {
		t.Fatal("interesting span was not kept")
	} else if interesting.ExpiresAt != nil {
		t.Fatalf("interesting span must not be stamped, got %v", interesting.ExpiresAt)
	}
}

// TestClassifyNoBoringRetentionLeavesUnstamped verifies that a zero retention
// leaves boring spans unstamped, so they fall back to the aggregate-then-delete
// pass rather than being stamped for immediate deletion.
func TestClassifyNoBoringRetentionLeavesUnstamped(t *testing.T) {
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "boring", SpanID: "b1", Status: "ok", DurationUs: 100, IngestedAt: time.Now().UTC()},
	}
	rw := &RedisWorker{cfg: WorkerConfig{SlowThresholdUs: 1_000_000, BoringRetention: 0}}
	rw.boringPolicy = &mockBoringPolicy{ratio: 1}

	result := rw.classifyForStorage(spans)
	if len(result) != 1 {
		t.Fatalf("want boring span kept, got %d spans", len(result))
	}
	if result[0].ExpiresAt != nil {
		t.Fatalf("zero retention must leave expires_at nil, got %v", result[0].ExpiresAt)
	}
}

func TestClassifyForStorageSamplesWholeTrace(t *testing.T) {
	// A boring trace with 3 spans — when sampled, all 3 must be included.
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "boring-trace", SpanID: "root", Status: "ok", DurationUs: 100},
		{ProjectID: 1, TraceID: "boring-trace", SpanID: "child1", Status: "ok", DurationUs: 50},
		{ProjectID: 1, TraceID: "boring-trace", SpanID: "child2", Status: "ok", DurationUs: 30},
	}

	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{ratio: 1}, // keep all boring traces
	}

	result := rw.classifyForStorage(spans)
	if len(result) != 3 {
		t.Fatalf("all spans of a sampled boring trace must be kept, got %d", len(result))
	}
	ids := make(map[string]bool)
	for _, s := range result {
		ids[s.SpanID] = true
	}
	for _, want := range []string{"root", "child1", "child2"} {
		if !ids[want] {
			t.Errorf("span %q missing from sampled boring trace", want)
		}
	}
}

func TestClassifyForStorageVerboseMode(t *testing.T) {
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Status: "ok", DurationUs: 100},
		{ProjectID: 1, TraceID: "t2", SpanID: "s2", Status: "ok", DurationUs: 100},
	}

	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{verboseUntil: time.Now().Add(time.Hour)},
	}

	result := rw.classifyForStorage(spans)
	if len(result) != 2 {
		t.Fatalf("verbose mode: want all 2 spans, got %d", len(result))
	}
}

func TestClassifyForStorageVerboseExpired(t *testing.T) {
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Status: "ok", DurationUs: 100},
	}

	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{verboseUntil: time.Now().Add(-time.Hour)}, // expired
	}

	result := rw.classifyForStorage(spans)
	if len(result) != 0 {
		t.Fatalf("expired verbose: want 0 spans, got %d", len(result))
	}
}

func TestClassifyForStorageFloorRescuesBoringTraces(t *testing.T) {
	// ratio=0 → the ratio sampler drops ALL boring traces. The minute floor
	// must still rescue exactly min per (project, operation, minute).
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Name: "GET /health", Status: "ok", DurationUs: 100, StartTimeUs: 0},
		{ProjectID: 1, TraceID: "t2", SpanID: "s2", Name: "GET /health", Status: "ok", DurationUs: 100, StartTimeUs: 1_000}, // same minute + op
		{ProjectID: 1, TraceID: "t3", SpanID: "s3", Name: "GET /health", Status: "error", DurationUs: 100, StartTimeUs: 0},  // interesting
	}

	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{ratio: 0, minPerMinute: 1},
		floor:        sampling.NewMinuteFloor(),
	}

	result := rw.classifyForStorage(spans)
	// 1 error (always kept) + 1 boring rescued by the floor = 2.
	if len(result) != 2 {
		t.Fatalf("want 2 spans (1 error + 1 floor-rescued boring), got %d", len(result))
	}
}

func TestClassifyForStorageFloorPerOperation(t *testing.T) {
	// Same project and minute, different operations → each operation keeps its
	// own floor trace even though ratio=0 would drop everything.
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Name: "op-a", Status: "ok", DurationUs: 100, StartTimeUs: 0},
		{ProjectID: 1, TraceID: "t2", SpanID: "s2", Name: "op-b", Status: "ok", DurationUs: 100, StartTimeUs: 0},
	}
	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{ratio: 0, minPerMinute: 1},
		floor:        sampling.NewMinuteFloor(),
	}
	if got := len(rw.classifyForStorage(spans)); got != 2 {
		t.Fatalf("per-operation floor: want 2 spans, got %d", got)
	}
}

func TestClassifyForStorageFloorPerEnvironment(t *testing.T) {
	// Same project, operation and minute in two environments: each keeps its
	// own floor trace. A span without an environment shares production's slot.
	staging := `{"deployment.environment":"staging"}`
	prod := `{"deployment.environment":"production"}`
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Name: "GET /x", Status: "ok", DurationUs: 100, Attributes: prod},
		{ProjectID: 1, TraceID: "t2", SpanID: "s2", Name: "GET /x", Status: "ok", DurationUs: 100, Attributes: staging},
		{ProjectID: 1, TraceID: "t3", SpanID: "s3", Name: "GET /x", Status: "ok", DurationUs: 100},
		{ProjectID: 1, TraceID: "t4", SpanID: "s4", Name: "GET /x", Status: "ok", DurationUs: 100, Attributes: staging},
	}
	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{ratio: 0, minPerMinute: 1},
		floor:        sampling.NewMinuteFloor(),
	}
	if got := len(rw.classifyForStorage(spans)); got != 2 {
		t.Fatalf("per-environment floor: want 2 spans (production, staging), got %d", got)
	}
}

func TestClassifyForStorageFloorProjectIsolation(t *testing.T) {
	// Same operation and minute but different projects → each project keeps its
	// own floor trace.
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Name: "op", Status: "ok", DurationUs: 100, StartTimeUs: 0},
		{ProjectID: 2, TraceID: "t2", SpanID: "s2", Name: "op", Status: "ok", DurationUs: 100, StartTimeUs: 0},
	}
	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{ratio: 0, minPerMinute: 1},
		floor:        sampling.NewMinuteFloor(),
	}
	if got := len(rw.classifyForStorage(spans)); got != 2 {
		t.Fatalf("project isolation: want 2 spans, got %d", got)
	}
}

func TestClassifyForStorageFloorAcrossMinutes(t *testing.T) {
	// Two boring traces for the same (project, op) but in different wall-clock
	// minutes → both survive (one per minute).
	const usPerMinute = 60_000_000
	spans := []repository.Span{
		{ProjectID: 1, TraceID: "t1", SpanID: "s1", Name: "op", Status: "ok", DurationUs: 100, StartTimeUs: 0},
		{ProjectID: 1, TraceID: "t2", SpanID: "s2", Name: "op", Status: "ok", DurationUs: 100, StartTimeUs: usPerMinute},
	}
	rw := &RedisWorker{
		cfg:          WorkerConfig{SlowThresholdUs: 1_000_000},
		boringPolicy: &mockBoringPolicy{ratio: 0, minPerMinute: 1},
		floor:        sampling.NewMinuteFloor(),
	}
	if got := len(rw.classifyForStorage(spans)); got != 2 {
		t.Fatalf("per-minute floor: want 2 spans, got %d", got)
	}
}
