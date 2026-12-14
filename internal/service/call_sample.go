package service

import "github.com/wiebe-xyz/spanbarn/internal/repository"

// callSample accumulates the spans of one call group, a dependency target or a
// database query pattern, and turns them into the figures both lists show.
type callSample struct {
	count      int64
	errorCount int64
	totalTime  int64
	weights    repository.SpanWeights
	durations  []int64
}

// add counts one span towards the group.
func (c *callSample) add(sp repository.Span) {
	c.count++
	c.weights.Add(sp.SampleWeight)
	if sp.Status == "error" {
		c.errorCount++
	}
	c.totalTime += sp.DurationUs
	c.durations = append(c.durations, sp.DurationUs)
}

// callFigures are the numbers a call group reports.
type callFigures struct {
	calls         int64
	errors        int64
	errorRate     float64
	p50, p95, p99 int64
}

// figures estimates the call count from the spans' sample weights (or the
// project's sample rate for unweighted spans) and derives the error rate and
// percentiles from what was read.
func (c *callSample) figures(sampleRate float64) callFigures {
	effective := estimateSpans(c.count, c.errorCount, c.weights, sampleRate)
	var errorRate float64
	if effective > 0 {
		errorRate = float64(c.errorCount) / float64(effective)
	}
	p50, p95, p99 := computePercentiles(c.durations)
	return callFigures{calls: effective, errors: c.errorCount, errorRate: errorRate, p50: p50, p95: p95, p99: p99}
}
