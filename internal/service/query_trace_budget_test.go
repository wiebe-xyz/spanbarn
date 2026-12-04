package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// A trace past the span cap answers with the cap, its root and the real count.
func TestGetTraceSaysWhenItCutATrace(t *testing.T) {
	repo := setupTestRepo(t)
	p, err := repo.CreateProject("trace", "Trace")
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	spans := []repository.Span{{ProjectID: p.ID, TraceID: "big", SpanID: "root", Name: "root", StartTimeUs: 1_000_000}}
	for i := range MaxTraceDetailSpans + 4 {
		spans = append(spans, repository.Span{ProjectID: p.ID, TraceID: "big", SpanID: fmt.Sprintf("c%d", i),
			ParentSpanID: "root", Name: "child", StartTimeUs: int64(i + 1)})
	}
	if err := repo.InsertSpans(spans); err != nil {
		t.Fatalf("insert spans: %v", err)
	}

	detail, err := NewQueryService(repo, nil, nil).GetTrace(context.Background(), "big", p.ID)
	if err != nil || detail == nil {
		t.Fatalf("GetTrace: %v, %v", detail, err)
	}
	if !detail.Truncated || detail.TotalSpans != len(spans) || len(detail.Spans) != MaxTraceDetailSpans || detail.Name != "root" {
		t.Fatalf("truncated=%v total=%d spans=%d name=%q", detail.Truncated, detail.TotalSpans, len(detail.Spans), detail.Name)
	}
}
