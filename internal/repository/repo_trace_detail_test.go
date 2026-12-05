package repository

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// seedTrace stores a root that starts after its four children.
func seedTrace(t *testing.T, repo *Repository) int64 {
	t.Helper()
	p, err := repo.CreateProject("trace", "Trace")
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	spans := []Span{{ProjectID: p.ID, TraceID: "big", SpanID: "root", Name: "root", StartTimeUs: 100}}
	for i := range 4 {
		spans = append(spans, Span{ProjectID: p.ID, TraceID: "big", SpanID: fmt.Sprintf("c%d", i), ParentSpanID: "root",
			Name: "child", StartTimeUs: int64(i + 1), Attributes: `{"k":"` + strings.Repeat("x", 100) + `"}`})
	}
	if err := repo.InsertSpans(spans); err != nil {
		t.Fatalf("insert spans: %v", err)
	}
	return p.ID
}

func readIDs(read TraceRead) string {
	ids := make([]string, len(read.Spans))
	for i, sp := range read.Spans {
		ids[i] = sp.SpanID
	}
	return strings.Join(ids, ",")
}

func TestReadTraceBounds(t *testing.T) {
	repo := setupTestDB(t)
	seedTrace(t, repo)

	for _, tc := range []struct {
		name               string
		project            int64
		maxSpans, maxBytes int
		ids                string
		cut                bool
		total              int
	}{
		{name: "fits", maxSpans: 5, maxBytes: 1 << 20, ids: "c0,c1,c2,c3,root"},
		{name: "too many spans keeps the root", maxSpans: 3, maxBytes: 1 << 20, ids: "root,c1,c2", cut: true, total: 5},
		{name: "too many bytes", maxSpans: 5, maxBytes: 150, ids: "root,c1", cut: true, total: 5},
		{name: "one large span is still read", maxSpans: 5, maxBytes: 0, ids: "root", cut: true, total: 5},
		{name: "another project", project: 999, maxSpans: 5, maxBytes: 1 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read, err := repo.ReadTrace(context.Background(), "big", tc.project, tc.maxSpans, tc.maxBytes)
			if err != nil {
				t.Fatalf("ReadTrace: %v", err)
			}
			if readIDs(read) != tc.ids || read.Cut != tc.cut || read.Total != tc.total {
				t.Fatalf("got %q cut=%v total=%d, want %q cut=%v total=%d", readIDs(read), read.Cut, read.Total, tc.ids, tc.cut, tc.total)
			}
		})
	}
}

func TestReadTraceReportsAQueryError(t *testing.T) {
	repo := setupTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := repo.ReadTrace(ctx, "big", 0, 5, 100); err == nil {
		t.Fatal("cancelled read returned no error")
	}
}
