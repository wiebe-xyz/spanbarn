package service

import (
	"context"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

type recentRows struct {
	rows []repository.Aggregate
	got  []repository.AggregateFilter
}

func (r *recentRows) QueryRecent(f repository.AggregateFilter) []repository.Aggregate {
	r.got = append(r.got, f)
	return r.rows
}

func recentWindowFixture(acc RecentAggregateQuerier) (*QueryService, *opRates) {
	svc := &QueryService{}
	if acc != nil {
		svc.SetAccumulator(acc)
	}
	return svc, svc.estimator.opRates(context.Background(), 1)
}

// With an accumulator the window folds from its rows, keyed by aggKey, and the
// raw-span reader is never called.
func TestFoldRecentWindowReadsAccumulatorWhenWired(t *testing.T) {
	acc := &recentRows{rows: []repository.Aggregate{
		{Service: "web", Operation: "GET /", Count: 3, ErrorCount: 1},
		{Service: "web", Operation: "GET /x", Count: 2},
		{Service: "db", Operation: "SELECT", Count: 5},
	}}
	svc, rates := recentWindowFixture(acc)
	stats := map[string]*aggStats{}
	f := repository.AggregateFilter{ProjectID: 1, Environment: "production"}

	foldRecentWindow(svc, stats, rates, f, func(a repository.Aggregate) string { return a.Service }, func() {
		t.Error("raw spans read although an accumulator is wired")
	})

	if len(acc.got) != 1 || acc.got[0].Environment != "production" {
		t.Fatalf("accumulator read %+v, want one read with the filter", acc.got)
	}
	if stats["web"] == nil || stats["web"].count != 5 || stats["web"].errorCount != 1 {
		t.Errorf("web stats = %+v, want count 5, errors 1", stats["web"])
	}
	if stats["db"] == nil || stats["db"].count != 5 {
		t.Errorf("db stats = %+v, want count 5", stats["db"])
	}
}

// Without an accumulator an unscoped read falls back to the raw spans.
func TestFoldRecentWindowFallsBackToSpans(t *testing.T) {
	svc, rates := recentWindowFixture(nil)
	called := false
	foldRecentWindow(svc, map[string]*aggStats{}, rates, repository.AggregateFilter{ProjectID: 1},
		func(repository.Aggregate) string { return "" }, func() { called = true })
	if !called {
		t.Error("raw spans not read without an accumulator")
	}
}

// The raw-span tail does not split by environment, so a scoped read leaves it out.
func TestFoldRecentWindowSkipsSpansWhenEnvironmentScoped(t *testing.T) {
	svc, rates := recentWindowFixture(nil)
	foldRecentWindow(svc, map[string]*aggStats{}, rates, repository.AggregateFilter{ProjectID: 1, Environment: "staging"},
		func(repository.Aggregate) string { return "" }, func() { t.Error("raw spans read for an environment-scoped read") })
}
