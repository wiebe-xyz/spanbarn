package worker

import (
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

type slowOpSettings map[string]string

func (m slowOpSettings) GetSetting(key string) (string, error) { return m[key], nil }

func rootOp(trace, op string, durUs int64) repository.Span {
	return repository.Span{ProjectID: 3, TraceID: trace, SpanID: trace + "-r", Name: op, Status: "ok", DurationUs: durUs, IngestedAt: time.Unix(1000, 0)}
}

func TestInterestingTraceIDsKeepsRootOverItsOperationThreshold(t *testing.T) {
	policy := NewCachedBoringPolicy(slowOpSettings{
		"ingest.slow_threshold_us.project.3.op.POST /api/v1/evaluate": "1000",
	}, time.Minute)
	child := repository.Span{ProjectID: 3, TraceID: "t3", SpanID: "t3-c", ParentSpanID: "t3-r", Name: "POST /api/v1/evaluate", Status: "ok", DurationUs: 9000}
	got := interestingTraceIDs([]repository.Span{
		rootOp("t1", "POST /api/v1/evaluate", 2400),
		rootOp("t2", "POST /api/v1/evaluate", 400),
		rootOp("t3", "reader.tick", 5000),
		child,
		rootOp("t4", "POST /api/v1/events", 5000),
	}, nil, 1_000_000, policy)
	if _, ok := got["t1"]; !ok {
		t.Fatal("t1: evaluate root over 1 ms must be interesting")
	}
	for _, id := range []string{"t2", "t3", "t4"} {
		if _, ok := got[id]; ok {
			t.Fatalf("%s must stay boring (under threshold, other operation, or a child span)", id)
		}
	}
}

func TestInterestingTraceIDsWithoutOperationThresholds(t *testing.T) {
	got := interestingTraceIDs([]repository.Span{rootOp("t1", "POST /api/v1/evaluate", 2400)}, nil, 1_000_000, nil)
	if len(got) != 0 {
		t.Fatalf("no policy, no override: got %v", got)
	}
}
