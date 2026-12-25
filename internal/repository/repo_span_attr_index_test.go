package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

func idxSpan(trace, span, parent, attrs string, startUs int64) Span {
	s := tsSpan(trace, span, parent, "op", "web", "ok", startUs, 10)
	s.Attributes = attrs
	return s
}

// flushAttrTrace stores one trace through the staging flush path, which is
// where the index rows are written.
func flushAttrTrace(t *testing.T, repo *Repository, spans []Span) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	for i := range spans {
		spans[i].IngestedAt = now
	}
	if err := repo.InsertSpansStaging(ctx, spans); err != nil {
		t.Fatalf("InsertSpansStaging: %v", err)
	}
	staged, err := repo.GetStagingSpansByTraceIDs(ctx, []string{spans[0].TraceID})
	if err != nil || len(staged) != len(spans) {
		t.Fatalf("staged %d spans, %v", len(staged), err)
	}
	ids := make([]int64, len(staged))
	for i, s := range staged {
		ids[i] = s.ID
	}
	key := TraceKey{ProjectID: spans[0].ProjectID, TraceID: spans[0].TraceID}
	if err := repo.CommitStagingTracePart(ctx, key, ids, staged, true); err != nil {
		t.Fatalf("CommitStagingTracePart: %v", err)
	}
}

func attrSearch(t *testing.T, repo *Repository, f SpanFilter) []string {
	t.Helper()
	f.ProjectID = 1
	f.AttrKey = "visit_id"
	rows, err := repo.SearchTraceSummaries(t.Context(), f, 0)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.TraceID)
	}
	return ids
}

func TestAttrIndexFindsTracesByAllowListedKey(t *testing.T) {
	repo := setupTestDB(t)
	repo.SetSpanAttrIndexKeys(map[int64][]string{1: {"visit_id"}})

	// Two spans of trace A carry the same visit: one row, earliest start.
	flushAttrTrace(t, repo, []Span{
		idxSpan("A", "a1", "", `{"visit_id":"v1"}`, 2000),
		idxSpan("A", "a2", "a1", `{"visit_id":"v1"}`, 1000),
	})
	flushAttrTrace(t, repo, []Span{idxSpan("B", "b1", "", `{"visit_id":"v2"}`, 3000)})
	flushAttrTrace(t, repo, []Span{idxSpan("C", "c1", "", `{"other":"v1"}`, 4000)})

	got := attrSearch(t, repo, SpanFilter{AttrValue: "v1"})
	if len(got) != 1 || got[0] != "A" {
		t.Fatalf("visit v1 found %v, want [A]", got)
	}
	if got := attrSearch(t, repo, SpanFilter{AttrValue: "nope"}); len(got) != 0 {
		t.Fatalf("unknown visit found %v", got)
	}
}

func TestAttrIndexRefusesAKeyOffTheAllowList(t *testing.T) {
	repo := setupTestDB(t)
	repo.SetSpanAttrIndexKeys(map[int64][]string{1: {"visit_id"}})
	_, err := repo.SearchTraceSummaries(t.Context(), SpanFilter{ProjectID: 1, AttrKey: "session", AttrValue: "x"}, 0)
	if !errors.Is(err, ErrAttrNotIndexed) {
		t.Fatalf("err = %v, want ErrAttrNotIndexed", err)
	}
	_, err = repo.SearchTraceSummaries(t.Context(), SpanFilter{AttrKey: "visit_id", AttrValue: "x"}, 0)
	if err == nil {
		t.Fatal("a search without a project must fail")
	}
}

func TestAttrIndexWritesNothingForProjectsWithoutKeys(t *testing.T) {
	repo := setupTestDB(t)
	flushAttrTrace(t, repo, []Span{idxSpan("A", "a1", "", `{"visit_id":"v1"}`, 1000)})
	var n int
	if err := repo.writer(engine.FamilySpans).QueryRow(`SELECT COUNT(*) FROM span_attr_index`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("index rows = %d, %v; want 0", n, err)
	}
}

func TestAttrIndexScopesToEnvironment(t *testing.T) {
	repo := setupTestDB(t)
	repo.SetSpanAttrIndexKeys(map[int64][]string{1: {"visit_id"}})
	flushAttrTrace(t, repo, []Span{idxSpan("P", "p1", "", `{"visit_id":"v","deployment.environment":"production"}`, 1000)})
	flushAttrTrace(t, repo, []Span{idxSpan("U", "u1", "", `{"visit_id":"v"}`, 2000)})
	flushAttrTrace(t, repo, []Span{idxSpan("S", "s1", "", `{"visit_id":"v","deployment.environment":"staging"}`, 3000)})

	cases := map[string]int{"": 3, "all": 3, "production": 2, "staging": 1}
	for env, want := range cases {
		if got := attrSearch(t, repo, SpanFilter{AttrValue: "v", AttrEnvironment: env}); len(got) != want {
			t.Errorf("environment %q found %v, want %d", env, got, want)
		}
	}
}

func TestAttrIndexTrimDropsOldRows(t *testing.T) {
	repo := setupTestDB(t)
	repo.SetSpanAttrIndexKeys(map[int64][]string{1: {"visit_id"}})
	old := time.Now().Add(-48 * time.Hour).UnixMicro()
	fresh := time.Now().UnixMicro()
	flushAttrTrace(t, repo, []Span{idxSpan("OLD", "o1", "", `{"visit_id":"v"}`, old)})
	flushAttrTrace(t, repo, []Span{idxSpan("NEW", "n1", "", `{"visit_id":"v"}`, fresh)})

	n, err := repo.DeleteSpanAttrIndexOlderThan(context.Background(), time.Now().Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("trim deleted %d, %v; want 1", n, err)
	}
	if got := attrSearch(t, repo, SpanFilter{AttrValue: "v"}); len(got) != 1 || got[0] != "NEW" {
		t.Fatalf("after trim found %v, want [NEW]", got)
	}
}
