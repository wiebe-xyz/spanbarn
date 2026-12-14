package service

import (
	"context"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// The list groups database spans by pattern and the detail read finds the
// spans of one pattern. Both go through databaseQueryPattern, so every
// pattern the list shows finds exactly as many spans in the detail as the
// list counted, and a span the list skips is never found by the detail.
func TestDatabaseListAndDetailMatchTheSameSpans(t *testing.T) {
	repo := setupTestRepo(t)
	svc := NewQueryService(repo, nil, nil)
	now := time.Now()
	db := func(id, name, kind, attrs string) repository.Span {
		return repository.Span{
			ProjectID: 1, TraceID: "t-" + id, SpanID: id, Name: name, Service: "web", Kind: kind,
			Status: "ok", StartTimeUs: now.UnixMicro(), DurationUs: 100, Attributes: attrs, Events: "[]", IngestedAt: now,
		}
	}
	if err := repo.InsertSpans(append(dbTestSpans(now),
		// No statement: grouped by the lowercased span name, in either kind casing.
		db("n1", "SELECT 1", "client", `{"db.system":"postgresql"}`),
		db("n2", "select 1", "CLIENT", `{"db.system":"postgresql"}`),
		// No statement and no name: the list skips it and the detail must too.
		db("e1", "", "client", `{"db.system":"postgresql"}`),
		// A server span with db.system is not a client span in either read.
		db("x1", "SELECT 1", "server", `{"db.system":"postgresql"}`),
	)); err != nil {
		t.Fatalf("InsertSpans: %v", err)
	}

	ctx := context.Background()
	list, _, err := svc.ListDatabaseQueries(ctx, 1, time.Time{}, time.Time{}, "")
	if err != nil {
		t.Fatalf("ListDatabaseQueries: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("the list is empty")
	}
	for _, q := range list {
		spans, err := svc.GetDatabaseQuerySpans(ctx, 1, time.Time{}, time.Time{}, q.Pattern, "")
		if err != nil {
			t.Fatalf("GetDatabaseQuerySpans(%q): %v", q.Pattern, err)
		}
		if int64(len(spans)) != q.CallCount {
			t.Errorf("pattern %q: the list counts %d calls, the detail finds %d spans", q.Pattern, q.CallCount, len(spans))
		}
	}

	spans, err := svc.GetDatabaseQuerySpans(ctx, 1, time.Time{}, time.Time{}, "", "")
	if err != nil {
		t.Fatalf("GetDatabaseQuerySpans(empty): %v", err)
	}
	if len(spans) != 0 {
		t.Errorf("an empty pattern found %d spans, want 0", len(spans))
	}
}
