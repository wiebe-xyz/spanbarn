package service

import (
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

func sampleSpan(status string, durationUs int64, weight int) repository.Span {
	return repository.Span{Status: status, DurationUs: durationUs, SampleWeight: weight}
}

// Unweighted spans scale their ok spans by the project's sample rate; errors
// count once. Total time and the error rate follow from the spans read.
func TestCallSampleScalesUnweightedSpansByTheRate(t *testing.T) {
	var c callSample
	for _, sp := range []repository.Span{
		sampleSpan("ok", 100, 0), sampleSpan("ok", 200, 0), sampleSpan("error", 300, 0),
	} {
		c.add(sp)
	}

	f := c.figures(0.5)
	if c.totalTime != 600 {
		t.Errorf("totalTime = %d, want 600", c.totalTime)
	}
	// 1 error + 2 ok spans at a 0.5 rate = 1 + 4.
	if f.calls != 5 || f.errors != 1 {
		t.Errorf("calls, errors = %d, %d, want 5, 1", f.calls, f.errors)
	}
	if want := 1.0 / 5.0; f.errorRate != want {
		t.Errorf("errorRate = %v, want %v", f.errorRate, want)
	}
	if f.p50 == 0 || f.p99 < f.p95 || f.p95 < f.p50 {
		t.Errorf("percentiles = %d, %d, %d, want ordered and non-zero", f.p50, f.p95, f.p99)
	}
}

// When every span carries a weight, the weights decide the call count and the
// rate is ignored.
func TestCallSampleUsesSampleWeightsWhenEverySpanHasOne(t *testing.T) {
	var c callSample
	c.add(sampleSpan("ok", 10, 100))
	c.add(sampleSpan("error", 20, 1))

	f := c.figures(0.001)
	if f.calls != 101 || f.errors != 1 {
		t.Errorf("calls, errors = %d, %d, want 101, 1", f.calls, f.errors)
	}
}

// A group with no spans reports zeros and no error rate, without dividing by 0.
func TestCallSampleEmptyGroupReportsZeros(t *testing.T) {
	var c callSample
	if f := c.figures(1); f != (callFigures{}) {
		t.Errorf("figures = %+v, want zeros", f)
	}
}
