package aggregation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

type fakeRollupWriter struct{ got []repository.MetricRollup }

func (f *fakeRollupWriter) UpsertMetricRollups(r []repository.MetricRollup) error {
	f.got = append(f.got, r...)
	return nil
}

func gaugeRec(name string, attrs string, tNano uint64, v float64) model.MetricRecord {
	return model.MetricRecord{
		ProjectID: 1, Name: name, Type: model.MetricTypeGauge,
		TimeUnixNano: tNano, Value: v, Attributes: json.RawMessage(attrs),
	}
}

func TestMetricAccumulatorGaugeFold(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	w := &fakeRollupWriter{}
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, nil)
	now := base.Add(90 * time.Second)
	acc.now = func() time.Time { return now }

	acc.AddMetric(gaugeRec("g", `{"a":"1"}`, uint64(base.Add(10*time.Second).UnixNano()), 10))
	acc.AddMetric(gaugeRec("g", `{"a":"1"}`, uint64(base.Add(20*time.Second).UnixNano()), 30))
	acc.AddMetric(gaugeRec("g", `{"a":"1"}`, uint64(base.Add(30*time.Second).UnixNano()), 20))

	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if len(w.got) != 1 {
		t.Fatalf("want 1 rollup, got %d", len(w.got))
	}
	r := w.got[0]
	if r.Count != 3 || r.Sum != 60 || r.Min != 10 || r.Max != 30 || r.Last != 20 {
		t.Errorf("gauge fold wrong: %+v", r)
	}
	if r.Bucket.UTC() != base {
		t.Errorf("bucket = %v, want %v", r.Bucket.UTC(), base)
	}
}

func TestMetricAccumulatorKeepsOpenBucket(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	w := &fakeRollupWriter{}
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, nil)
	now := base.Add(90 * time.Second)
	acc.now = func() time.Time { return now }

	// Closed bucket (base..base+1m) and an open bucket (base+1m..base+2m).
	acc.AddMetric(gaugeRec("g", `{}`, uint64(base.Add(10*time.Second).UnixNano()), 5))
	acc.AddMetric(gaugeRec("g", `{}`, uint64(base.Add(75*time.Second).UnixNano()), 9))

	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if len(w.got) != 1 {
		t.Fatalf("want only the closed bucket flushed, got %d", len(w.got))
	}
	if w.got[0].Bucket.UTC() != base {
		t.Errorf("flushed wrong bucket %v", w.got[0].Bucket.UTC())
	}

	// The open bucket is still buffered; advancing time closes it.
	now = base.Add(150 * time.Second)
	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("flush 2: %v", err)
	}
	if len(w.got) != 2 {
		t.Fatalf("want 2 rollups after time advances, got %d", len(w.got))
	}
	if w.got[1].Last != 9 {
		t.Errorf("open-bucket value wrong: %+v", w.got[1])
	}
}

// histogramRecord builds one explicit-bucket histogram point.
func histogramRecord(temporality string, tNano uint64, counts string, obs uint64, sum float64) model.MetricRecord {
	return model.MetricRecord{
		ProjectID: 1, Name: "h", Type: model.MetricTypeHistogram,
		TimeUnixNano: tNano, Value: sum, Count: obs,
		Temporality: temporality,
		Attributes:  json.RawMessage(`{}`),
		Extra:       json.RawMessage(`{"bounds":[10,20],"counts":` + counts + `}`),
	}
}

func flushOne(t *testing.T, acc *MetricAccumulator, w *fakeRollupWriter) repository.MetricRollup {
	t.Helper()
	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if len(w.got) != 1 {
		t.Fatalf("want 1 rollup, got %d", len(w.got))
	}
	return w.got[0]
}

func histogramCounts(t *testing.T, extra string) []float64 {
	t.Helper()
	var h struct {
		Bounds []float64 `json:"bounds"`
		Counts []float64 `json:"counts"`
	}
	if err := json.Unmarshal([]byte(extra), &h); err != nil {
		t.Fatalf("unmarshal extra: %v", err)
	}
	return h.Counts
}

// TestMetricAccumulatorCumulativeHistogramKeepsNewestSnapshot: a cumulative
// point carries totals since process start, so the newest one describes the
// bucket. Adding them multiplied the distribution by the number of exports that
// happened to land in the window — at a 10s export interval a 5-minute bucket
// claimed 30 times the observations it saw. It is also what lets compaction
// difference consecutive buckets into real per-window distributions.
//
// A point with no temporality is treated as cumulative, which is the SDK default.
func TestMetricAccumulatorCumulativeHistogramKeepsNewestSnapshot(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	w := &fakeRollupWriter{}
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, nil)
	acc.now = func() time.Time { return base.Add(90 * time.Second) }

	acc.AddMetric(histogramRecord("", uint64(base.Add(5*time.Second).UnixNano()), `[1,2,0]`, 3, 30))
	acc.AddMetric(histogramRecord("cumulative", uint64(base.Add(15*time.Second).UnixNano()), `[3,1,1]`, 5, 55))

	r := flushOne(t, acc, w)
	if r.ObsCount != 5 || r.Sum != 55 {
		t.Errorf("totals = obs %d / sum %v, want the newest snapshot's 5 / 55", r.ObsCount, r.Sum)
	}
	for i, want := range []float64{3, 1, 1} {
		if got := histogramCounts(t, r.Extra)[i]; got != want {
			t.Errorf("counts[%d] = %v, want %v", i, got, want)
		}
	}
}

// TestMetricAccumulatorDeltaHistogramFolds: a delta point holds only what was
// observed since the last export, so points add up.
func TestMetricAccumulatorDeltaHistogramFolds(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	w := &fakeRollupWriter{}
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, nil)
	acc.now = func() time.Time { return base.Add(90 * time.Second) }

	acc.AddMetric(histogramRecord("delta", uint64(base.Add(5*time.Second).UnixNano()), `[1,2,0]`, 3, 30))
	acc.AddMetric(histogramRecord("delta", uint64(base.Add(15*time.Second).UnixNano()), `[3,1,1]`, 5, 55))

	r := flushOne(t, acc, w)
	if r.ObsCount != 8 || r.Sum != 85 {
		t.Errorf("totals = obs %d / sum %v, want 8 / 85", r.ObsCount, r.Sum)
	}
	for i, want := range []float64{4, 3, 1} {
		if got := histogramCounts(t, r.Extra)[i]; got != want {
			t.Errorf("counts[%d] = %v, want %v", i, got, want)
		}
	}
}

// TestMetricAccumulatorStoresTemporality: compaction cannot tell a running total
// from an increment without it, so it has to reach the row.
func TestMetricAccumulatorStoresTemporality(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	w := &fakeRollupWriter{}
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, nil)
	acc.now = func() time.Time { return base.Add(90 * time.Second) }

	acc.AddMetric(model.MetricRecord{
		ProjectID: 1, Name: "c", Type: model.MetricTypeSum,
		TimeUnixNano: uint64(base.Add(5 * time.Second).UnixNano()),
		Value:        7, Temporality: "cumulative",
		Attributes: json.RawMessage(`{}`),
	})

	if got := flushOne(t, acc, w).Temporality; got != "cumulative" {
		t.Errorf("temporality = %q, want %q", got, "cumulative")
	}
}

func TestMetricAccumulatorSplitsByAttributes(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	w := &fakeRollupWriter{}
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, nil)
	acc.now = func() time.Time { return base.Add(90 * time.Second) }

	acc.AddMetric(gaugeRec("g", `{"svc":"a"}`, uint64(base.Add(5*time.Second).UnixNano()), 1))
	acc.AddMetric(gaugeRec("g", `{"svc":"b"}`, uint64(base.Add(6*time.Second).UnixNano()), 2))

	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if len(w.got) != 2 {
		t.Fatalf("want 2 series rollups, got %d", len(w.got))
	}
	if w.got[0].AttrFingerprint == w.got[1].AttrFingerprint {
		t.Error("distinct attribute sets should have distinct fingerprints")
	}
}

// failingRollupWriter stores nothing while fail is set. With writeFirst set it
// fails like the repository does part way through a batch: it stores that many
// rows and reports the rest as unwritten.
type failingRollupWriter struct {
	fakeRollupWriter
	fail       bool
	writeFirst int
}

func (f *failingRollupWriter) UpsertMetricRollups(r []repository.MetricRollup) error {
	if !f.fail {
		return f.fakeRollupWriter.UpsertMetricRollups(r)
	}
	if f.writeFirst == 0 {
		return errors.New("write failed")
	}
	_ = f.fakeRollupWriter.UpsertMetricRollups(r[:f.writeFirst])
	return &repository.UnwrittenRollupsError{Rows: r[f.writeFirst:], Err: errors.New("write failed")}
}

func flushLogAccumulator(w MetricRollupWriter, now *time.Time) (*MetricAccumulator, *bytes.Buffer) {
	var logs bytes.Buffer
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, slog.New(slog.NewTextHandler(&logs, nil)))
	acc.now = func() time.Time { return *now }
	return acc, &logs
}

func TestMetricAccumulatorRetriesAFailedFlush(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	now := base.Add(90 * time.Second)
	w := &failingRollupWriter{fail: true}
	acc, logs := flushLogAccumulator(w, &now)
	acc.AddMetric(gaugeRec("g", `{"a":"1"}`, uint64(base.Add(10*time.Second).UnixNano()), 10))

	if err := acc.Flush(context.Background()); err == nil {
		t.Fatal("flush with a failing writer returned nil")
	}
	if strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("a flush that will retry logged at ERROR:\n%s", logs)
	}

	w.fail = false
	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(w.got) != 1 || w.got[0].Count != 1 {
		t.Fatalf("after retry got %+v, want the one rollup", w.got)
	}
	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("third flush: %v", err)
	}
	if len(w.got) != 1 {
		t.Fatalf("rollup written %d times, want once", len(w.got))
	}
}

// The upsert adds on conflict, so the chunks that landed must not go again.
func TestMetricAccumulatorRetriesOnlyTheUnwrittenRows(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	now := base.Add(90 * time.Second)
	w := &failingRollupWriter{fail: true, writeFirst: 1}
	acc, _ := flushLogAccumulator(w, &now)
	var persisted int64
	acc.SetOnPersist(func(n int64) { persisted += n })
	for _, name := range []string{"a", "b", "c"} {
		acc.AddMetric(gaugeRec(name, `{}`, uint64(base.Add(10*time.Second).UnixNano()), 1))
	}

	if err := acc.Flush(context.Background()); err == nil {
		t.Fatal("partial flush returned nil")
	}
	w.fail = false
	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	seen := map[string]int{}
	for _, r := range w.got {
		seen[r.Name]++
	}
	if len(seen) != 3 || seen["a"] != 1 || seen["b"] != 1 || seen["c"] != 1 {
		t.Fatalf("written per name = %v, want each once", seen)
	}
	if persisted != 3 {
		t.Fatalf("persisted count = %d, want 3", persisted)
	}
}

// A late point for a bucket waiting on a retry goes in the same batch, and the
// upsert adds the two.
func TestMetricAccumulatorLatePointBesideARetry(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	now := base.Add(90 * time.Second)
	w := &failingRollupWriter{fail: true}
	acc, _ := flushLogAccumulator(w, &now)
	acc.AddMetric(gaugeRec("g", `{}`, uint64(base.Add(10*time.Second).UnixNano()), 10))
	_ = acc.Flush(context.Background())

	acc.AddMetric(gaugeRec("g", `{}`, uint64(base.Add(20*time.Second).UnixNano()), 20))
	w.fail = false
	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	var count int64
	for _, r := range w.got {
		count += r.Count
	}
	if len(w.got) != 2 || count != 2 {
		t.Fatalf("got %+v, want two rows that add to count 2", w.got)
	}
}

func TestMetricAccumulatorLogsRowsLostPastTheRetryWindow(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	now := base.Add(90 * time.Second)
	w := &failingRollupWriter{fail: true}
	acc, logs := flushLogAccumulator(w, &now)
	acc.AddMetric(gaugeRec("g", `{}`, uint64(base.Add(10*time.Second).UnixNano()), 10))
	_ = acc.Flush(context.Background())

	now = base.Add(metricRetryWindow + time.Second)
	_ = acc.Flush(context.Background())
	if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "rows_lost=1") {
		t.Fatalf("drop past the window not logged at ERROR with rows_lost:\n%s", logs)
	}
	if len(acc.pending) != 0 {
		t.Fatalf("pending = %d past the window, want 0", len(acc.pending))
	}
}

func TestMetricAccumulatorFinalFlushWritesPendingAndLogsLoss(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	now := base.Add(90 * time.Second)
	w := &failingRollupWriter{fail: true}
	acc, logs := flushLogAccumulator(w, &now)
	acc.AddMetric(gaugeRec("g", `{}`, uint64(base.Add(10*time.Second).UnixNano()), 10))
	_ = acc.Flush(context.Background())

	acc.AddMetric(gaugeRec("h", `{}`, uint64(now.UnixNano()), 1)) // an open bucket
	acc.flushAll(context.Background())
	if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "rows_lost=2") {
		t.Fatalf("failed final flush not logged at ERROR with rows_lost=2:\n%s", logs)
	}

	w.fail = false
	acc.pending = []repository.MetricRollup{{Name: "waiting"}}
	acc.flushAll(context.Background())
	if w.got[len(w.got)-1].Name != "waiting" {
		t.Fatalf("final flush skipped a pending rollup: %+v", w.got)
	}
}

// TestMetricAccumulatorKeepsEnvironmentsApart pins what keeps metric_rollups
// free of an environment column: resource attributes join the label set, so
// two environments in one bucket are two series with two fingerprints.
func TestMetricAccumulatorKeepsEnvironmentsApart(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	w := &fakeRollupWriter{}
	acc := NewMetricAccumulator(w, time.Minute, time.Minute, nil)
	acc.now = func() time.Time { return base.Add(90 * time.Second) }

	at := uint64(base.Add(10 * time.Second).UnixNano())
	acc.AddMetric(gaugeRec("g", `{"deployment.environment":"production"}`, at, 1))
	acc.AddMetric(gaugeRec("g", `{"deployment.environment":"staging"}`, at, 2))
	acc.AddMetric(gaugeRec("g", `{"deployment.environment":"staging"}`, at, 4))

	if err := acc.Flush(context.Background()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if len(w.got) != 2 {
		t.Fatalf("want 2 rollups (one per environment), got %d: %+v", len(w.got), w.got)
	}
	counts := map[string]int64{}
	for _, r := range w.got {
		counts[r.AttrFingerprint] += r.Count
	}
	if w.got[0].AttrFingerprint == w.got[1].AttrFingerprint {
		t.Errorf("both environments share fingerprint %s", w.got[0].AttrFingerprint)
	}
	if len(counts) != 2 {
		t.Errorf("counts by fingerprint = %v", counts)
	}
}

// onPersist is read by the Run goroutine, so a callback set after Run started
// is a startup ordering bug (H60). It must fail loudly at startup instead of
// racing or silently dropping the count of the first flushes.
func TestSetOnPersistAfterRunPanics(t *testing.T) {
	acc := NewMetricAccumulator(&fakeRollupWriter{}, time.Minute, time.Minute, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	acc.Run(ctx) // returns at once on the cancelled context, but has started

	defer func() {
		if recover() == nil {
			t.Fatal("SetOnPersist after Run did not panic")
		}
	}()
	acc.SetOnPersist(func(int64) {})
}

func TestSetOnPersistBeforeRunCountsTheFirstFlush(t *testing.T) {
	base := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	now := base.Add(90 * time.Second)
	acc := NewMetricAccumulator(&fakeRollupWriter{}, time.Minute, time.Minute, nil)
	acc.now = func() time.Time { return now }
	var persisted int64
	acc.SetOnPersist(func(n int64) { persisted += n })
	acc.AddMetric(gaugeRec("a", `{}`, uint64(base.Add(10*time.Second).UnixNano()), 1))
	if err := acc.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if persisted != 1 {
		t.Fatalf("persisted = %d, want 1", persisted)
	}
}
