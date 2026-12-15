package service

import (
	"context"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/spanhist"
)

// SourceAggregates labels a read answered from the per-minute aggregates,
// whose counts are scaled by each operation's sample rate.
const SourceAggregates = "aggregates"

// allOperations is the operation path value that asks for a service's
// timeseries over every operation.
const allOperations = "*"

// rollupFold sums span rollup rows into one summary.
type rollupFold struct {
	errorCount, effective int64
	hist                  spanhist.Hist
}

func (f *rollupFold) add(s repository.SpanRollup, rate float64) {
	var errors int64
	if s.Status == "error" {
		errors = s.Count
	}
	f.addCounts(s.Count, errors, repository.SpanWeights{Count: s.WeightedCount, Spans: s.WeightedSpans}, s.Hist, rate)
}

// addCounts folds one row in, estimating its spans from their sample
// weights, or from rate when some have none.
func (f *rollupFold) addCounts(count, errors int64, w repository.SpanWeights, hist []byte, rate float64) {
	f.errorCount += errors
	f.effective += estimateSpans(count, errors, w, rate)
	if h, err := spanhist.Decode(hist); err == nil {
		f.hist.Merge(h)
	}
}

func (f *rollupFold) errorRate() float64 {
	if f.effective == 0 {
		return 0
	}
	return float64(f.errorCount) / float64(f.effective)
}

// foldSpanRollups folds the rows q selects into one summary per key. Each row
// is estimated by the sample rate of its own operation, as aggregates are.
func foldSpanRollups[K comparable](ctx context.Context, s *QueryService, projectID int64, q repository.SpanRollupScan, key func(repository.SpanRollup) K) (map[K]*rollupFold, error) {
	rates := s.estimator.opRates(ctx, projectID)
	out := map[K]*rollupFold{}
	err := s.rollups.ScanSpanRollups(ctx, q, func(r repository.SpanRollup) error {
		k := key(r)
		f := out[k]
		if f == nil {
			f = &rollupFold{}
			out[k] = f
		}
		f.add(r, rates.rate(r.Name))
		return nil
	})
	return out, err
}

// servicesFromRollups returns the per-service summaries from span_rollups.
// ok is false when they cannot answer: the window is under an hour, or the
// rollups do not hold all of it.
func (s *QueryService) servicesFromRollups(ctx context.Context, projectID int64, from, to time.Time, kind string) ([]ServiceSummary, bool, error) {
	if from.IsZero() || to.IsZero() || to.Sub(from) < traceGroupRollupMinWindow {
		return nil, false, nil
	}
	segs, ok := s.spanRollupPlan(ctx, from, to, 0)
	if !ok {
		return nil, false, nil
	}
	byService, err := foldSpanRollups(ctx, s, projectID, repository.SpanRollupScan{Segments: segs, ProjectID: projectID, Environment: filter.EnvironmentScope(ctx), Kind: kind},
		func(r repository.SpanRollup) string { return r.Service })
	if err != nil {
		return nil, true, err
	}
	return summarize(byService, func(svc string, spans int64, stats LatencyStats) ServiceSummary {
		return ServiceSummary{Service: svc, SpanCount: spans, LatencyStats: stats, Source: SourceRollups}
	}, func(a, b ServiceSummary) bool {
		if a.SpanCount != b.SpanCount {
			return a.SpanCount > b.SpanCount
		}
		return a.Service < b.Service
	}), true, nil
}

// timeseriesFromRollups returns an operation's timeseries from span_rollups,
// or every operation of the service for allOperations. ok is false when the
// interval is not a multiple of 5 minutes or the rollups do not hold the
// whole range.
func (s *QueryService) timeseriesFromRollups(ctx context.Context, projectID int64, svcName, operation string, from, to time.Time, interval time.Duration) ([]TimeseriesBucket, bool, error) {
	sec := int64(interval / time.Second)
	if from.IsZero() || to.IsZero() || interval%time.Second != 0 {
		return nil, false, nil
	}
	segs, ok := s.spanRollupPlan(ctx, from, to, sec)
	if !ok {
		return nil, false, nil
	}
	name := operation
	if name == allOperations {
		name = ""
	}
	byBucket, err := foldSpanRollups(ctx, s, projectID, repository.SpanRollupScan{Segments: segs, ProjectID: projectID, Environment: filter.EnvironmentScope(ctx), Service: svcName, Name: name},
		func(r repository.SpanRollup) int64 { b := r.Bucket.Unix(); return b - b%sec })
	if err != nil {
		return nil, true, err
	}
	return summarize(byBucket, func(b int64, spans int64, stats LatencyStats) TimeseriesBucket {
		return timeseriesBucket(time.Unix(b, 0).UTC(), spans, stats, SourceRollups)
	}, bucketBefore), true, nil
}

// timeseriesInterval is the chart bucket width for a timeseries request that
// names none: the dashboard's width for the same window.
func timeseriesInterval(from, to time.Time, interval time.Duration) time.Duration {
	if interval > 0 {
		return interval
	}
	if from.IsZero() || to.IsZero() {
		return time.Minute
	}
	// Aggregates are per minute, so a finer chart bucket would show gaps.
	return max(time.Duration(dashboardInterval(to.Sub(from)))*time.Second, time.Minute)
}
