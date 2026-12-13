package service

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

func TestToSpanFilterCarriesTheSharedFields(t *testing.T) {
	from := time.Unix(1_000, 0)
	to := time.Unix(2_000, 0)
	f := TraceSearchFilter{
		ProjectID: 4, Service: "web", Status: "error", MinDurationUs: 9,
		ExcludeOperations: []string{"caller"}, From: from, To: to,
		// Fields only one read uses stay off the shared filter.
		Operation: "GET /", RootOnly: true, Limit: 5, Offset: 6, Environment: "staging",
	}
	got := f.toSpanFilter([]string{"caller", "saved"})
	want := repository.SpanFilter{
		ProjectID: 4, Service: "web", Status: "error", MinDuration: 9,
		ExcludeOperations: []string{"caller", "saved"}, From: from, To: to,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("toSpanFilter = %+v, want %+v", got, want)
	}
}

// Every field the groups read filters on must change the key, or one filter's
// cached rows answer another.
func TestTraceGroupsCacheKeyCoversEveryField(t *testing.T) {
	base := TraceSearchFilter{ProjectID: 1, Service: "web", Status: "ok", MinDurationUs: 10,
		From: time.Unix(1_000, 0), To: time.Unix(2_000, 0)}
	baseKey := base.cacheKey("production", nil)

	variants := map[string]string{
		"project":      func() string { f := base; f.ProjectID = 2; return f.cacheKey("production", nil) }(),
		"service":      func() string { f := base; f.Service = "api"; return f.cacheKey("production", nil) }(),
		"status":       func() string { f := base; f.Status = "error"; return f.cacheKey("production", nil) }(),
		"min duration": func() string { f := base; f.MinDurationUs = 11; return f.cacheKey("production", nil) }(),
		"from":         func() string { f := base; f.From = time.Unix(1_001, 0); return f.cacheKey("production", nil) }(),
		"to":           func() string { f := base; f.To = time.Unix(2_001, 0); return f.cacheKey("production", nil) }(),
		"environment":  base.cacheKey("staging", nil),
		"exclusions":   base.cacheKey("production", []string{"GET /health"}),
	}
	seen := map[string]string{baseKey: "base"}
	for name, key := range variants {
		if other, dup := seen[key]; dup {
			t.Errorf("%s yields the same key as %s: %s", name, other, key)
		}
		seen[key] = name
	}
}

// mutableExclusions answers the saved-exclusion lookup from a list the test
// changes between calls.
type mutableExclusions struct {
	QueryRepository
	ops []string
}

func (m *mutableExclusions) ExcludedOperations(int64) ([]string, error) { return m.ops, nil }

// A project that saves an exclusion after a groups read is cached must see the
// next read without that operation, not the cached one.
func TestTraceGroupsCacheKeyFollowsSavedExclusions(t *testing.T) {
	repo := setupTestRepo(t)
	now := time.Now().UnixMicro()
	span := func(trace, id, name string) repository.Span {
		return repository.Span{ProjectID: 1, TraceID: trace, SpanID: id, Name: name, Service: "web",
			Resource: "/", Kind: "server", Status: "ok", StartTimeUs: now, DurationUs: 1000,
			Attributes: `{}`, Events: `[]`}
	}
	if err := repo.InsertSpans([]repository.Span{span("t1", "s1", "GET /"), span("t2", "s2", "GET /health")}); err != nil {
		t.Fatal(err)
	}
	saved := &mutableExclusions{QueryRepository: repo}
	svc := NewQueryService(saved, nil, nil)
	svc.SetCache(cache.New(cache.NewMemoryStore(), time.Minute))
	filter := TraceSearchFilter{ProjectID: 1, To: time.Now().Add(time.Hour)}

	before, err := svc.ListTraceGroups(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 2 {
		t.Fatalf("want 2 groups before the exclusion, got %d", len(before))
	}
	saved.ops = []string{"GET /health"}
	after, err := svc.ListTraceGroups(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 || after[0].Operation != "GET /" {
		t.Fatalf("want only GET / once GET /health is excluded, got %+v", after)
	}
}
