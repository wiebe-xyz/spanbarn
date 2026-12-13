package service

import (
	"context"
	"testing"
)

// ratioFunc adapts a function to SampleRatioLookup and counts the lookups.
type ratioFunc struct {
	calls int
	fn    func(projectID int64, operation string) int
}

func (r *ratioFunc) Ratio(_ context.Context, projectID int64, operation string) int {
	r.calls++
	return r.fn(projectID, operation)
}

func TestSampleEstimatorProjectRate(t *testing.T) {
	ctx := context.Background()
	if got := (sampleEstimator{}).projectRate(ctx, 1); got != 1.0 {
		t.Errorf("nil lookup rate = %v, want 1", got)
	}
	for ratio, want := range map[int]float64{0: 1.0, 1: 1.0, 4: 0.25, 100: 0.01} {
		e := sampleEstimator{lookup: &ratioFunc{fn: func(int64, string) int { return ratio }}}
		if got := e.projectRate(ctx, 1); got != want {
			t.Errorf("ratio %d: rate = %v, want %v", ratio, got, want)
		}
	}
}

func TestSampleEstimatorOpRatesResolvePerOperationAndMemoise(t *testing.T) {
	look := &ratioFunc{fn: func(_ int64, op string) int {
		if op == "GET /slow" {
			return 10
		}
		return 1
	}}
	rates := (sampleEstimator{lookup: look}).opRates(context.Background(), 7)
	if got := rates.rate("GET /slow"); got != 0.1 {
		t.Errorf("GET /slow rate = %v, want 0.1", got)
	}
	if got := rates.rate("GET /fast"); got != 1.0 {
		t.Errorf("GET /fast rate = %v, want 1", got)
	}
	rates.rate("GET /slow")
	rates.rate("GET /fast")
	if look.calls != 2 {
		t.Errorf("lookups = %d, want 2 (one per operation, memoised)", look.calls)
	}
	if got := (sampleEstimator{}).opRates(context.Background(), 7).rate("x"); got != 1.0 {
		t.Errorf("nil lookup op rate = %v, want 1", got)
	}
}

func TestOperationSummariesOrderBySpanCount(t *testing.T) {
	byOp := map[opKey]*aggStats{
		{operation: "a"}: {effective: 5},
		{operation: "b"}: {effective: 50},
		{operation: "c"}: {effective: 20},
	}
	got := operationSummaries(byOp)
	if len(got) != 3 || got[0].Operation != "b" || got[1].Operation != "c" || got[2].Operation != "a" {
		t.Fatalf("order = %+v, want b, c, a", got)
	}
}
