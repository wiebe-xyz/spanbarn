package tracebuffer

import (
	"context"
	"testing"
	"time"
)

// slowOpLookup sends every trace to the sampler's drop side and carries one
// per-operation slow threshold, the way CachedRatioLookup does for a setting.
type slowOpLookup struct {
	project int64
	op      string
	limitUs int64
}

func (slowOpLookup) Ratio(context.Context, int64, string) int { return 1000000 }

func (l slowOpLookup) SlowThresholdUs(_ context.Context, projectID int64, op string) int64 {
	if projectID == l.project && op == l.op {
		return l.limitUs
	}
	return 0
}

func slowOpBuffer(l slowOpLookup) *TraceBuffer {
	return NewTraceBufferWithRules(10*time.Millisecond, 0, RescueRules{SlowThresholdUs: 500_000}, l, testLogger())
}

func TestSlowOperationThresholdKeepsOnlyThatOperation(t *testing.T) {
	tb := slowOpBuffer(slowOpLookup{project: 1, op: "POST /api/v1/evaluate", limitUs: 1000})
	tb.Add(rootSpan(noSampleID, "POST /api/v1/evaluate", 2_400))
	tb.Add(rootSpan(noSampleID2, "POST /api/v1/evaluate", 400))
	tb.Add(rootSpan(noSampleID3, "reader.tick", 46_000))
	tb.Flush(time.Now().Add(time.Second))

	if !drained(tb) {
		t.Fatal("an evaluate trace over its 1 ms operation threshold must be kept")
	}
	if drained(tb) {
		t.Fatal("an evaluate trace under the threshold, and another operation over it, are sampled out")
	}
}

func TestSlowOperationThresholdLeavesGlobalRuleAlone(t *testing.T) {
	tb := slowOpBuffer(slowOpLookup{project: 1, op: "POST /api/v1/evaluate", limitUs: 1000})
	tb.Add(rootSpan(noSampleID, "reader.tick", 600_000))
	tb.Flush(time.Now().Add(time.Second))
	if !drained(tb) {
		t.Fatal("the global 500 ms rule keeps applying to operations without an override")
	}
}

func TestSlowOperationThresholdIsPerProject(t *testing.T) {
	tb := slowOpBuffer(slowOpLookup{project: 2, op: "POST /api/v1/evaluate", limitUs: 1000})
	tb.Add(rootSpan(noSampleID, "POST /api/v1/evaluate", 2_400)) // project 1
	tb.Flush(time.Now().Add(time.Second))
	if drained(tb) {
		t.Fatal("a threshold set for project 2 must not keep a project 1 trace")
	}
}

func TestCachedRatioLookupReadsSlowThresholdSetting(t *testing.T) {
	repo := mapSettings{SlowThresholdKey(3, "POST /api/v1/evaluate"): "1000"}
	l := NewCachedRatioLookup(repo, time.Minute)
	if got := l.SlowThresholdUs(context.Background(), 3, "POST /api/v1/evaluate"); got != 1000 {
		t.Fatalf("threshold = %d, want 1000", got)
	}
	if got := l.SlowThresholdUs(context.Background(), 3, "GET /"); got != 0 {
		t.Fatalf("unset operation = %d, want 0", got)
	}
	if got := l.SlowThresholdUs(context.Background(), 3, ""); got != 0 {
		t.Fatalf("empty operation = %d, want 0", got)
	}
}

type mapSettings map[string]string

func (m mapSettings) GetSetting(key string) (string, error) { return m[key], nil }
