package service

import (
	"context"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// sampleEstimator turns what the stores hold back into the population the
// ingest sampling stood for. It looks the 1-in-N ratio up per project and per
// operation, and inflates counts by it. A nil lookup means no correction.
type sampleEstimator struct {
	lookup SampleRatioLookup
}

// projectRate returns the effective sample rate (0–1] for a project.
func (e sampleEstimator) projectRate(ctx context.Context, projectID int64) float64 {
	if e.lookup == nil {
		return 1.0
	}
	ratio := e.lookup.Ratio(ctx, projectID, "")
	if ratio <= 1 {
		return 1.0
	}
	return 1.0 / float64(ratio)
}

// opRates resolves the sample rate per operation for one project and request,
// with the most specific key winning as it does at ingest. Lookups are memoised
// because a result set repeats the same few operations many times.
type opRates struct {
	ctx       context.Context
	lookup    SampleRatioLookup
	projectID int64
	memo      map[string]float64
}

func (e sampleEstimator) opRates(ctx context.Context, projectID int64) *opRates {
	return &opRates{ctx: ctx, lookup: e.lookup, projectID: projectID, memo: map[string]float64{}}
}

// rate returns the (0-1] sample rate for an operation. An empty operation
// resolves to the project level ratio.
func (r *opRates) rate(operation string) float64 {
	if r.lookup == nil {
		return 1.0
	}
	if v, ok := r.memo[operation]; ok {
		return v
	}
	v := 1.0
	if ratio := r.lookup.Ratio(r.ctx, r.projectID, operation); ratio > 1 {
		v = 1.0 / float64(ratio)
	}
	r.memo[operation] = v
	return v
}

// inflateCount returns the estimated true span population given sampled counts.
// errorCount is assumed to be always-sampled; only ok spans are scaled.
func inflateCount(count, errorCount int64, sampleRate float64) int64 {
	if sampleRate >= 1.0 {
		return count
	}
	okCount := count - errorCount
	if okCount < 0 {
		okCount = 0
	}
	return errorCount + int64(float64(okCount)/sampleRate)
}

// estimateCount returns the span population an aggregate row stands for. A row
// whose every span carried a sample weight sums those weights, so a trace kept
// for an error or by the hourly floor counts once and a ratio-sampled trace
// counts for its ratio. Any other row (written before weights existed, or by an
// older binary during a rollback) scales its ok spans by the current rate.
func estimateCount(a repository.Aggregate, sampleRate float64) int64 {
	if n, ok := a.WeightedEstimate(); ok {
		return n
	}
	return inflateCount(a.Count, a.ErrorCount, sampleRate)
}

// estimateSpans is estimateCount for count spans read straight from the spans
// table: their summed sample weights when every one carried a weight,
// otherwise the ok spans scaled by the current rate.
func estimateSpans(count, errorCount int64, w repository.SpanWeights, sampleRate float64) int64 {
	if n, ok := w.Estimate(count); ok {
		return n
	}
	return inflateCount(count, errorCount, sampleRate)
}
