package service

import (
	"testing"
	"time"
)

func TestAggStatsLatencyReportsPopulationAndFigures(t *testing.T) {
	st := &aggStats{errorCount: 5, effective: 20, aggP50Sum: 400, aggP95Sum: 800, aggP99Sum: 1200, aggCount: 4}
	if st.population() != 20 {
		t.Fatalf("population = %d, want 20", st.population())
	}
	want := LatencyStats{ErrorCount: 5, ErrorRate: 0.25, P50Us: 100, P95Us: 200, P99Us: 300}
	if got := st.latency(); got != want {
		t.Fatalf("latency = %+v, want %+v", got, want)
	}
	if got := (&aggStats{}).latency(); got != (LatencyStats{}) {
		t.Fatalf("empty latency = %+v, want zeros", got)
	}
}

func TestRollupFoldLatencyReportsPopulationAndFigures(t *testing.T) {
	f := &rollupFold{errorCount: 2, effective: 8}
	for _, us := range []int64{1000, 1000, 1000, 1000, 50_000} {
		f.hist.Observe(us)
	}
	if f.population() != 8 {
		t.Fatalf("population = %d, want 8", f.population())
	}
	got := f.latency()
	if got.ErrorCount != 2 || got.ErrorRate != 0.25 {
		t.Fatalf("errors = %d at %v, want 2 at 0.25", got.ErrorCount, got.ErrorRate)
	}
	if got.P50Us != f.hist.Percentile(50) || got.P95Us != f.hist.Percentile(95) || got.P99Us != f.hist.Percentile(99) {
		t.Fatalf("percentiles = %d %d %d, want the histogram's", got.P50Us, got.P95Us, got.P99Us)
	}
	if got.P99Us <= got.P50Us {
		t.Fatalf("p99 %d should lie above p50 %d for a skewed histogram", got.P99Us, got.P50Us)
	}
}

func TestSummarizeBuildsEveryRowAndSortsThem(t *testing.T) {
	folds := map[string]*aggStats{
		"b": {effective: 5}, "a": {effective: 5}, "c": {effective: 9}, "d": {effective: 1},
	}
	got := summarize(folds, func(k string, spans int64, _ LatencyStats) ServiceSummary {
		return ServiceSummary{Service: k, SpanCount: spans}
	}, func(a, b ServiceSummary) bool {
		if a.SpanCount != b.SpanCount {
			return a.SpanCount > b.SpanCount
		}
		return a.Service < b.Service
	})
	var order string
	for _, s := range got {
		order += s.Service
	}
	if order != "cabd" {
		t.Fatalf("order = %q, want cabd", order)
	}
	if len(summarize(map[string]*aggStats{}, func(string, int64, LatencyStats) int { return 0 }, func(a, b int) bool { return a < b })) != 0 {
		t.Fatal("no rows should give no summaries")
	}
}

func TestTimeseriesBucketCopiesTheFigures(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	got := timeseriesBucket(at, 7, LatencyStats{ErrorCount: 2, ErrorRate: 0.5, P50Us: 1, P95Us: 2, P99Us: 3}, SourceRollups)
	want := TimeseriesBucket{Bucket: at, Count: 7, ErrorCount: 2, P50Us: 1, P95Us: 2, P99Us: 3, Source: SourceRollups}
	if got != want {
		t.Fatalf("bucket = %+v, want %+v", got, want)
	}
	if !bucketBefore(TimeseriesBucket{Bucket: at}, TimeseriesBucket{Bucket: at.Add(time.Minute)}) {
		t.Fatal("an earlier bucket should sort first")
	}
}
