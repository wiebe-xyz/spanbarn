package service

import "sort"

// latencyFold is the folded state behind one summary row: aggStats for the
// stored aggregates, rollupFold for the span rollups. Both report the row's
// estimated span population and its latency figures.
type latencyFold interface {
	population() int64
	latency() LatencyStats
}

func (a *aggStats) population() int64 { return a.effective }

func (a *aggStats) latency() LatencyStats {
	p50, p95, p99 := a.percentiles()
	return LatencyStats{ErrorCount: a.errorCount, ErrorRate: a.errorRate(), P50Us: p50, P95Us: p95, P99Us: p99}
}

func (f *rollupFold) population() int64 { return f.effective }

func (f *rollupFold) latency() LatencyStats {
	return LatencyStats{
		ErrorCount: f.errorCount, ErrorRate: f.errorRate(),
		P50Us: f.hist.Percentile(50), P95Us: f.hist.Percentile(95), P99Us: f.hist.Percentile(99),
	}
}

// summarize turns folded rows into summaries: build makes one summary from a
// row's key, population and latency figures, and less orders the result.
func summarize[K comparable, F latencyFold, S any](folds map[K]F, build func(key K, spans int64, stats LatencyStats) S, less func(a, b S) bool) []S {
	out := make([]S, 0, len(folds))
	for k, f := range folds {
		out = append(out, build(k, f.population(), f.latency()))
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}
