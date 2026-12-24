package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// setupTestDB creates an in-memory SQLite database with migrations applied, or
// the split layout when SPANBARN_TEST_LAYOUT=split.
func setupTestDB(t *testing.T) *Repository {
	t.Helper()
	if splitTestLayout() {
		return setupSplitTestRepo(t)
	}
	return setupCombinedTemplateDB(t)
}

// setupCombinedTestDB runs the migrations on a new single in-memory file, for
// tests about the migrations themselves that hold in either layout.
func setupCombinedTestDB(t *testing.T) *Repository {
	t.Helper()
	db, err := engine.NewDB(":memory:")
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	if err := engine.MigrateSingleFile(context.Background(), db.DB); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return NewRepository(db.DB)
}

func TestCreateAndGetProject(t *testing.T) {
	repo := setupTestDB(t)

	p, err := repo.CreateProject("my-app", "My App")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if p.Slug != "my-app" || p.Name != "My App" || p.ID == 0 {
		t.Fatalf("unexpected project: %+v", p)
	}

	got, err := repo.GetProjectBySlug("my-app")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	if got.ID != p.ID || got.Slug != p.Slug {
		t.Fatalf("mismatch: got %+v, want %+v", got, p)
	}

	// Duplicate slug should fail.
	_, err = repo.CreateProject("my-app", "Duplicate")
	if err == nil {
		t.Fatal("expected error for duplicate slug")
	}

	// ListProjects
	_, _ = repo.CreateProject("second", "Second")
	list, err := repo.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(list))
	}
}

func TestCreateAndGetUser(t *testing.T) {
	repo := setupTestDB(t)

	if err := repo.CreateUser("alice", "$2a$hash"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	u, err := repo.GetUserByUsername("alice")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if u.Username != "alice" || u.PasswordHash != "$2a$hash" {
		t.Fatalf("unexpected user: %+v", u)
	}

	// Duplicate username should fail.
	if err := repo.CreateUser("alice", "x"); err == nil {
		t.Fatal("expected error for duplicate username")
	}

	// DeleteUser
	if err := repo.DeleteUser("alice"); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	_, err = repo.GetUserByUsername("alice")
	if err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows after delete, got %v", err)
	}

	// Delete nonexistent user.
	if err := repo.DeleteUser("nobody"); err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows for nonexistent user, got %v", err)
	}

	// ListUsers
	_ = repo.CreateUser("bob", "hash1")
	_ = repo.CreateUser("carol", "hash2")
	list, err := repo.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 users, got %d", len(list))
	}
}

func TestUpdateUserPassword(t *testing.T) {
	repo := setupTestDB(t)

	_ = repo.CreateUser("admin", "oldhash")

	if err := repo.UpdateUserPassword("admin", "newhash"); err != nil {
		t.Fatalf("UpdateUserPassword: %v", err)
	}

	u, err := repo.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if u.PasswordHash != "newhash" {
		t.Fatalf("expected newhash, got %q", u.PasswordHash)
	}

	// Non-existent user returns error.
	if err := repo.UpdateUserPassword("nobody", "x"); err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows for nonexistent user, got %v", err)
	}
}

func TestCreateAndGetAPIKey(t *testing.T) {
	repo := setupTestDB(t)

	p, _ := repo.CreateProject("proj", "Proj")

	id, err := repo.CreateAPIKey(p.ID, "test-key", "sha256hash", "ingest")
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero ID")
	}

	k, err := repo.GetAPIKeyByHash("sha256hash")
	if err != nil {
		t.Fatalf("GetAPIKeyByHash: %v", err)
	}
	if k.Name != "test-key" || k.Scope != "ingest" || k.ProjectID != p.ID {
		t.Fatalf("unexpected key: %+v", k)
	}

	// ListAPIKeys
	_, _ = repo.CreateAPIKey(p.ID, "key2", "hash2", "read")
	list, err := repo.ListAPIKeys(p.ID)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(list))
	}
}

func TestRevokeAPIKey(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")
	id, _ := repo.CreateAPIKey(p.ID, "k", "h", "ingest")

	if err := repo.RevokeAPIKey(id); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}

	_, err := repo.GetAPIKeyByHash("h")
	if err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows after revoke, got %v", err)
	}

	// Revoke nonexistent.
	if err := repo.RevokeAPIKey(9999); err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows, got %v", err)
	}
}

func TestTouchAPIKey(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")
	_, _ = repo.CreateAPIKey(p.ID, "k", "h", "ingest")

	k1, _ := repo.GetAPIKeyByHash("h")
	if k1.LastUsedAt.Valid {
		t.Fatal("expected LastUsedAt to be NULL initially")
	}

	if err := repo.TouchAPIKey(k1.ID); err != nil {
		t.Fatalf("TouchAPIKey: %v", err)
	}

	// GetAPIKeyByHash is the auth hot-path and no longer fetches timestamps.
	// Verify touch via ListAPIKeys which does include last_used_at.
	keys, listErr := repo.ListAPIKeys(p.ID)
	if listErr != nil {
		t.Fatalf("ListAPIKeys: %v", listErr)
	}
	if len(keys) == 0 || !keys[0].LastUsedAt.Valid {
		t.Fatal("expected LastUsedAt to be set after touch")
	}
}

func makeSpan(projectID int64, traceID, spanID, service, name, status string, durationUs int64) Span {
	return Span{
		ProjectID:   projectID,
		TraceID:     traceID,
		SpanID:      spanID,
		Name:        name,
		Service:     service,
		Resource:    "/api/test",
		Kind:        "server",
		Status:      status,
		StartTimeUs: time.Now().UnixMicro(),
		DurationUs:  durationUs,
		Attributes:  `{"key":"value"}`,
		Events:      `[]`,
	}
}

func TestInsertAndQuerySpans(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	spans := []Span{
		makeSpan(p.ID, "trace1", "span1", "web", "GET /api", "ok", 1000),
		makeSpan(p.ID, "trace1", "span2", "web", "GET /api", "error", 5000),
		makeSpan(p.ID, "trace2", "span3", "worker", "process", "ok", 200),
	}

	if err := repo.InsertSpans(spans); err != nil {
		t.Fatalf("InsertSpans: %v", err)
	}

	// Query all for project.
	all, err := repo.QuerySpans(SpanFilter{ProjectID: p.ID, Limit: 10})
	if err != nil {
		t.Fatalf("QuerySpans all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 spans, got %d", len(all))
	}

	// Filter by service.
	webSpans, err := repo.QuerySpans(SpanFilter{ProjectID: p.ID, Service: "web", Limit: 10})
	if err != nil {
		t.Fatalf("QuerySpans service: %v", err)
	}
	if len(webSpans) != 2 {
		t.Fatalf("expected 2 web spans, got %d", len(webSpans))
	}

	// Filter by status.
	errSpans, err := repo.QuerySpans(SpanFilter{ProjectID: p.ID, Status: "error", Limit: 10})
	if err != nil {
		t.Fatalf("QuerySpans status: %v", err)
	}
	if len(errSpans) != 1 {
		t.Fatalf("expected 1 error span, got %d", len(errSpans))
	}

	// Filter by operation.
	opSpans, err := repo.QuerySpans(SpanFilter{ProjectID: p.ID, Operation: "GET /api", Limit: 10})
	if err != nil {
		t.Fatalf("QuerySpans operation: %v", err)
	}
	if len(opSpans) != 2 {
		t.Fatalf("expected 2 spans for operation, got %d", len(opSpans))
	}

	// Filter by min duration.
	slowSpans, err := repo.QuerySpans(SpanFilter{ProjectID: p.ID, MinDuration: 2000, Limit: 10})
	if err != nil {
		t.Fatalf("QuerySpans minDuration: %v", err)
	}
	if len(slowSpans) != 1 {
		t.Fatalf("expected 1 slow span, got %d", len(slowSpans))
	}

	// Empty insert should be no-op.
	if err := repo.InsertSpans(nil); err != nil {
		t.Fatalf("InsertSpans empty: %v", err)
	}
}

func TestGetTraceByID(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	spans := []Span{
		makeSpan(p.ID, "trace-abc", "s1", "web", "GET /", "ok", 100),
		makeSpan(p.ID, "trace-abc", "s2", "web", "DB query", "ok", 50),
		makeSpan(p.ID, "trace-other", "s3", "web", "GET /other", "ok", 100),
	}
	_ = repo.InsertSpans(spans)

	trace, err := repo.GetTraceByID("trace-abc")
	if err != nil {
		t.Fatalf("GetTraceByID: %v", err)
	}
	if len(trace) != 2 {
		t.Fatalf("expected 2 spans in trace, got %d", len(trace))
	}
}

func TestDeleteSpansOlderThan(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	_ = repo.InsertSpans([]Span{
		makeSpan(p.ID, "t1", "s1", "web", "op", "ok", 100),
	})

	// Delete with future cutoff should remove everything.
	n, err := repo.DeleteSpansOlderThan(context.Background(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("DeleteSpansOlderThan: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 deleted, got %d", n)
	}

	// Verify empty.
	all, _ := repo.QuerySpans(SpanFilter{ProjectID: p.ID})
	if len(all) != 0 {
		t.Fatalf("expected 0 spans after delete, got %d", len(all))
	}
}

func TestGetSpansForAggregation(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	_ = repo.InsertSpans([]Span{
		makeSpan(p.ID, "t1", "s1", "web", "op", "ok", 100),
		makeSpan(p.ID, "t1", "s2", "web", "op", "ok", 200),
	})

	spans, err := repo.GetSpansForAggregation(time.Now().Add(time.Hour), 10)
	if err != nil {
		t.Fatalf("GetSpansForAggregation: %v", err)
	}
	if len(spans) != 2 {
		t.Fatalf("expected 2 spans, got %d", len(spans))
	}
}

func TestUpsertAggregate(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	bucket := time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC)
	agg := Aggregate{
		ProjectID:     p.ID,
		Service:       "web",
		Operation:     "GET /api",
		Resource:      "/api",
		Kind:          "server",
		Bucket:        bucket,
		Count:         10,
		ErrorCount:    2,
		P50Us:         500,
		P95Us:         1500,
		P99Us:         3000,
		MaxUs:         5000,
		SumDurationUs: 10000,
	}

	if err := repo.UpsertAggregate(agg); err != nil {
		t.Fatalf("UpsertAggregate: %v", err)
	}

	// Upsert again to test conflict resolution.
	agg2 := agg
	agg2.Count = 5
	agg2.ErrorCount = 1
	agg2.MaxUs = 3000 // lower than existing
	agg2.SumDurationUs = 5000
	if err := repo.UpsertAggregate(agg2); err != nil {
		t.Fatalf("UpsertAggregate second: %v", err)
	}

	results, err := repo.QueryAggregates(AggregateFilter{ProjectID: p.ID, Limit: 10})
	if err != nil {
		t.Fatalf("QueryAggregates: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 aggregate, got %d", len(results))
	}

	r := results[0]
	if r.Count != 15 { // 10 + 5
		t.Fatalf("expected count=15, got %d", r.Count)
	}
	if r.ErrorCount != 3 { // 2 + 1
		t.Fatalf("expected error_count=3, got %d", r.ErrorCount)
	}
	if r.MaxUs != 5000 { // MAX(5000, 3000)
		t.Fatalf("expected max_us=5000, got %d", r.MaxUs)
	}
	if r.SumDurationUs != 15000 { // 10000 + 5000
		t.Fatalf("expected sum_duration_us=15000, got %d", r.SumDurationUs)
	}
}

func TestQueryAggregates(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	bucket1 := time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC)
	bucket2 := time.Date(2026, 5, 3, 13, 0, 0, 0, time.UTC)

	_ = repo.UpsertAggregate(Aggregate{ProjectID: p.ID, Service: "web", Operation: "GET /", Bucket: bucket1, Count: 1})
	_ = repo.UpsertAggregate(Aggregate{ProjectID: p.ID, Service: "worker", Operation: "job", Bucket: bucket2, Count: 2})

	// Filter by service.
	webAggs, err := repo.QueryAggregates(AggregateFilter{ProjectID: p.ID, Service: "web", Limit: 10})
	if err != nil {
		t.Fatalf("QueryAggregates service: %v", err)
	}
	if len(webAggs) != 1 {
		t.Fatalf("expected 1, got %d", len(webAggs))
	}

	// Filter by time range.
	rangeAggs, err := repo.QueryAggregates(AggregateFilter{
		ProjectID: p.ID,
		From:      bucket1.Add(-time.Minute),
		To:        bucket1.Add(time.Minute),
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("QueryAggregates range: %v", err)
	}
	if len(rangeAggs) != 1 {
		t.Fatalf("expected 1 in range, got %d", len(rangeAggs))
	}
}

func TestDeleteAggregatesOlderThan(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	bucket := time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC)
	_ = repo.UpsertAggregate(Aggregate{ProjectID: p.ID, Service: "web", Operation: "op", Bucket: bucket, Count: 1})

	n, err := repo.DeleteAggregatesOlderThan(context.Background(), bucket.Add(time.Hour))
	if err != nil {
		t.Fatalf("DeleteAggregatesOlderThan: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 deleted, got %d", n)
	}
}

func TestDeleteProject(t *testing.T) {
	repo := setupTestDB(t)

	p, _ := repo.CreateProject("proj", "Proj")
	_, _ = repo.CreateAPIKey(p.ID, "k1", "h1", "ingest")
	_, _ = repo.CreateAPIKey(p.ID, "k2", "h2", "read")

	if err := repo.DeleteProject(p.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}

	_, err := repo.GetProjectBySlug("proj")
	if err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows after delete, got %v", err)
	}

	keys, err := repo.ListAPIKeys(p.ID)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected 0 keys after project delete, got %d", len(keys))
	}

	if err := repo.DeleteProject(9999); err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows for nonexistent, got %v", err)
	}
}

func TestQueryOperationStatsFromSpans(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	spans := []Span{
		makeSpan(p.ID, "t1", "s1", "web", "GET /api", "ok", 1000),
		makeSpan(p.ID, "t1", "s2", "web", "GET /api", "error", 5000),
		makeSpan(p.ID, "t2", "s3", "web", "POST /api", "ok", 200),
	}
	if err := repo.InsertSpans(spans); err != nil {
		t.Fatalf("InsertSpans: %v", err)
	}

	stats, err := repo.QueryOperationStatsFromSpans(p.ID, "web", time.Time{}, time.Time{}, "")
	if err != nil {
		t.Fatalf("QueryOperationStatsFromSpans: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("expected 2 operations, got %d", len(stats))
	}

	var getAPI *OperationStats
	for i := range stats {
		if stats[i].Operation == "GET /api" {
			getAPI = &stats[i]
		}
	}
	if getAPI == nil {
		t.Fatal("GET /api not found")
	}
	if getAPI.Count != 2 || getAPI.ErrorCount != 1 {
		t.Fatalf("unexpected stats: count=%d errors=%d", getAPI.Count, getAPI.ErrorCount)
	}
}

func TestQuerySpanTimeseries(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	spans := []Span{
		makeSpan(p.ID, "t1", "s1", "web", "GET /api", "ok", 1000),
		makeSpan(p.ID, "t1", "s2", "web", "GET /api", "error", 5000),
		makeSpan(p.ID, "t2", "s3", "web", "GET /api", "ok", 200),
	}
	if err := repo.InsertSpans(spans); err != nil {
		t.Fatalf("InsertSpans: %v", err)
	}

	buckets, err := repo.QuerySpanTimeseries(p.ID, "web", "GET /api", time.Time{}, time.Time{}, 3600)
	if err != nil {
		t.Fatalf("QuerySpanTimeseries: %v", err)
	}
	if len(buckets) == 0 {
		t.Fatal("expected at least one bucket")
	}

	var totalCount int64
	for _, b := range buckets {
		totalCount += b.Count
	}
	if totalCount != 3 {
		t.Fatalf("expected 3 total count, got %d", totalCount)
	}
}

func TestEnsureProjectPendingAndApprove(t *testing.T) {
	repo := setupTestDB(t)

	p, err := repo.EnsureProjectPending("test-app", "Test App")
	if err != nil {
		t.Fatalf("EnsureProjectPending: %v", err)
	}
	if p.Status != "pending" {
		t.Fatalf("expected pending status, got %q", p.Status)
	}

	p2, err := repo.EnsureProjectPending("test-app", "Test App")
	if err != nil {
		t.Fatalf("EnsureProjectPending idempotent: %v", err)
	}
	if p2.ID != p.ID {
		t.Fatal("expected same project on second call")
	}

	approved, err := repo.ApproveProject(p.ID)
	if err != nil {
		t.Fatalf("ApproveProject: %v", err)
	}
	if approved.Status != "active" {
		t.Fatalf("expected active status, got %q", approved.Status)
	}

	_, err = repo.ApproveProject(9999)
	if err != sql.ErrNoRows {
		t.Fatalf("expected ErrNoRows for nonexistent, got %v", err)
	}
}

func TestInsertAndQueryErrorSamples(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")

	spans := []Span{
		makeSpan(p.ID, "trace1", "span1", "web", "GET /api", "error", 5000),
		makeSpan(p.ID, "trace2", "span2", "worker", "process", "error", 3000),
	}

	if err := repo.InsertErrorSamples(spans); err != nil {
		t.Fatalf("InsertErrorSamples: %v", err)
	}

	// Query all.
	all, err := repo.QueryErrorSamples(SpanFilter{ProjectID: p.ID, Limit: 10})
	if err != nil {
		t.Fatalf("QueryErrorSamples: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2, got %d", len(all))
	}

	// Filter by service.
	webErrs, err := repo.QueryErrorSamples(SpanFilter{ProjectID: p.ID, Service: "web", Limit: 10})
	if err != nil {
		t.Fatalf("QueryErrorSamples service: %v", err)
	}
	if len(webErrs) != 1 {
		t.Fatalf("expected 1 web error, got %d", len(webErrs))
	}

	// Both traces are their operation's error exemplar; release them, then
	// delete with a future cutoff.
	if _, err := repo.PruneErrorExemplars(context.Background(), time.Now().Add(48*time.Hour)); err != nil {
		t.Fatalf("PruneErrorExemplars: %v", err)
	}
	n, err := repo.DeleteErrorSamplesOlderThan(context.Background(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("DeleteErrorSamplesOlderThan: %v", err)
	}
	if n != 2 {
		t.Fatalf("expected 2 deleted, got %d", n)
	}

	// Empty insert should be no-op.
	if err := repo.InsertErrorSamples(nil); err != nil {
		t.Fatalf("InsertErrorSamples empty: %v", err)
	}
}

func TestNewReadOnlyDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	rw, err := engine.NewDB(path)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := engine.Migrate(rw.DB); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	rw.Close()

	ro, err := engine.NewReadOnlyDB(path)
	if err != nil {
		t.Fatalf("NewReadOnlyDB: %v", err)
	}
	defer ro.Close()

	var count int
	if err := ro.QueryRow("SELECT count(*) FROM api_keys").Scan(&count); err != nil {
		t.Fatalf("read query failed: %v", err)
	}

	_, err = ro.Exec("INSERT INTO api_keys (project_id, name, key_hash, scope) VALUES (1,'x','y','ingest')")
	if err == nil {
		t.Fatal("expected write to fail on read-only connection, but it succeeded")
	}
}

func TestProjectUsageStatsAll(t *testing.T) {
	repo := setupTestDB(t)
	p1, _ := repo.CreateProject("alpha", "Alpha")
	p2, _ := repo.CreateProject("beta", "Beta")

	// ProjectUsageStatsAll reads from the aggregates table. Insert one aggregate
	// row per (project, bucket) carrying the relevant count/error_count for the
	// bucket window we want to test.
	addAgg := func(projectID, count, errors int64, ago string) {
		_, err := repo.writer(engine.FamilySpans).Exec(
			`INSERT INTO aggregates (project_id, service, operation, resource, kind, bucket, count, error_count, p50_us, p95_us, p99_us, max_us, sum_duration_us)
			 VALUES (?, 'svc', 'op', '', 'server', datetime('now', ?), ?, ?, 0, 0, 0, 0, 0)`,
			projectID, ago, count, errors)
		if err != nil {
			t.Fatalf("insert aggregate: %v", err)
		}
	}

	// p1: 10 recent ok + 20 older ok + 5 old errors = 35 total, 5 errors, 10 recent.
	addAgg(p1.ID, 10, 0, "-2 hours")
	addAgg(p1.ID, 20, 0, "-20 hours")
	addAgg(p1.ID, 5, 5, "-19 hours")
	// p2: 3 recent (incl. 1 error) = 3 total, 1 error, 3 recent.
	addAgg(p2.ID, 3, 1, "-1 hours")

	stats, err := repo.ProjectUsageStatsAll(24)
	if err != nil {
		t.Fatalf("ProjectUsageStatsAll: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(stats))
	}

	// Results are ordered by span_count DESC: p1 (35) before p2 (3).
	p1stats := stats[0]
	if p1stats.ProjectID != p1.ID {
		t.Fatalf("expected p1 first (highest volume), got project %d", p1stats.ProjectID)
	}
	if p1stats.SpanCount != 35 {
		t.Errorf("p1 SpanCount: got %d, want 35", p1stats.SpanCount)
	}
	if p1stats.ErrorCount != 5 {
		t.Errorf("p1 ErrorCount: got %d, want 5", p1stats.ErrorCount)
	}
	if p1stats.RecentSpanCount != 10 {
		t.Errorf("p1 RecentSpanCount: got %d, want 10", p1stats.RecentSpanCount)
	}

	p2stats := stats[1]
	if p2stats.SpanCount != 3 || p2stats.ErrorCount != 1 || p2stats.RecentSpanCount != 3 {
		t.Errorf("p2 unexpected: %+v", p2stats)
	}
}

// insertBoringSpans inserts count sampled-boring spans with a stamped expires_at
// already in the past, so retention's boring-span cleanup will delete them.
func insertBoringSpans(t *testing.T, repo *Repository, projectID int64, count int, ingestedAt time.Time) {
	t.Helper()
	exp := ingestedAt // expires_at in the past → immediately deletable
	spans := make([]Span, count)
	for i := range spans {
		spans[i] = Span{
			ProjectID:   projectID,
			TraceID:     fmt.Sprintf("boring-trace-%d", i),
			SpanID:      fmt.Sprintf("boring-span-%d", i),
			Name:        "op",
			Service:     "svc",
			Resource:    "/r",
			Kind:        "server",
			Status:      "ok",
			StartTimeUs: ingestedAt.UnixMicro(),
			DurationUs:  1000, // well under the slow threshold
			Attributes:  "{}",
			Events:      "[]",
			ExpiresAt:   &exp,
		}
	}
	if err := repo.InsertSpans(spans); err != nil {
		t.Fatalf("InsertSpans: %v", err)
	}
	if _, err := repo.writer(engine.FamilySpans).Exec("UPDATE spans SET ingested_at = ?", ingestedAt); err != nil {
		t.Fatalf("backdate ingested_at: %v", err)
	}
}

func countSpans(t *testing.T, repo *Repository) int {
	t.Helper()
	var n int
	if err := repo.DB().QueryRow("SELECT COUNT(*) FROM spans").Scan(&n); err != nil {
		t.Fatalf("count spans: %v", err)
	}
	return n
}

// TestDeleteBoringSpansBatchedAndYields verifies the boring-span cleanup deletes
// in retentionDeleteBatch-sized batches and pauses deleteBatchYield between them,
// so it never holds the write lock for the whole purge.
func TestDeleteBoringSpansBatchedAndYields(t *testing.T) {
	repo := setupTestDB(t)
	if _, err := repo.CreateProject("proj", "Proj"); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// 2.5 batches => 3 statements (1000, 1000, 500) => 2 inter-batch yields.
	total := 2*retentionDeleteBatch + retentionDeleteBatch/2
	old := time.Now().Add(-2 * time.Hour).UTC()
	insertBoringSpans(t, repo, 1, total, old)

	const yield = 15 * time.Millisecond
	repo.SetDeleteBatchYield(yield)

	start := time.Now()
	n, err := repo.DeleteExpiredBoringSpans(context.Background(), time.Now())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("DeleteExpiredBoringSpans: %v", err)
	}
	if int(n) != total {
		t.Fatalf("deleted %d rows, want %d", n, total)
	}
	if remaining := countSpans(t, repo); remaining != 0 {
		t.Fatalf("expected all boring spans deleted, %d remain", remaining)
	}
	// With 3 batches there are 2 yields; allow for scheduler slack.
	if elapsed < 2*yield {
		t.Fatalf("delete finished in %v, expected at least 2 yields (%v): not batched", elapsed, 2*yield)
	}
}

// TestBatchedDeleteRespectsContextCancellation verifies a batched retention
// delete stops promptly when its context is cancelled, leaving rows intact.
func TestBatchedDeleteRespectsContextCancellation(t *testing.T) {
	repo := setupTestDB(t)
	if _, err := repo.CreateProject("proj", "Proj"); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	total := 2 * retentionDeleteBatch
	insertBoringSpans(t, repo, 1, total, time.Now().Add(-2*time.Hour).UTC())

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancelled before the first batch

	n, err := repo.DeleteExpiredBoringSpans(ctx, time.Now())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 rows deleted on immediate cancel, got %d", n)
	}
	if remaining := countSpans(t, repo); remaining != total {
		t.Fatalf("expected %d spans intact after cancel, got %d", total, remaining)
	}
}

func TestEnsureProjectIsIdempotent(t *testing.T) {
	repo := setupTestDB(t)

	p1, err := repo.EnsureProject("bugbarn", "bugbarn")
	if err != nil {
		t.Fatalf("EnsureProject: %v", err)
	}
	if p1.Status != "active" {
		t.Errorf("status = %q, want active", p1.Status)
	}

	p2, err := repo.EnsureProject("bugbarn", "different name")
	if err != nil {
		t.Fatalf("EnsureProject (second): %v", err)
	}
	if p2.ID != p1.ID {
		t.Errorf("ID = %d, want the existing %d", p2.ID, p1.ID)
	}
	if p2.Name != "bugbarn" {
		t.Errorf("name = %q, want the existing project left untouched", p2.Name)
	}
	all, err := repo.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(all) != 1 {
		t.Errorf("got %d projects, want 1", len(all))
	}
}

func TestEnsureAPIKeyIsIdempotent(t *testing.T) {
	repo := setupTestDB(t)
	p, err := repo.EnsureProject("proj", "Proj")
	if err != nil {
		t.Fatalf("EnsureProject: %v", err)
	}

	inserted, err := repo.EnsureAPIKey(p.ID, "otlp", "hash-1", "ingest")
	if err != nil {
		t.Fatalf("EnsureAPIKey: %v", err)
	}
	if !inserted {
		t.Error("inserted = false, want true on first call")
	}

	inserted, err = repo.EnsureAPIKey(p.ID, "otlp", "hash-1", "ingest")
	if err != nil {
		t.Fatalf("EnsureAPIKey (second): %v", err)
	}
	if inserted {
		t.Error("inserted = true, want false when the hash already exists")
	}

	got, err := repo.GetAPIKeyByHash("hash-1")
	if err != nil {
		t.Fatalf("GetAPIKeyByHash: %v", err)
	}
	if got.ProjectID != p.ID || got.Scope != "ingest" || got.Name != "otlp" {
		t.Errorf("got %+v, want project=%d scope=ingest name=otlp", got, p.ID)
	}

	// A rotated key is added alongside the old one: the previous key must keep
	// working until it is explicitly revoked.
	if _, err := repo.EnsureAPIKey(p.ID, "otlp", "hash-2", "ingest"); err != nil {
		t.Fatalf("EnsureAPIKey (rotate): %v", err)
	}
	keys, err := repo.ListAPIKeys(p.ID)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(keys) != 2 {
		t.Errorf("got %d keys after rotation, want 2", len(keys))
	}
}

// A key's environment defaults to empty, is set and cleared by id, comes back
// from the hash lookup, and a missing id reports sql.ErrNoRows (#558).
func TestAPIKeyEnvironment(t *testing.T) {
	repo := setupTestDB(t)
	p, _ := repo.CreateProject("proj", "Proj")
	id, _ := repo.CreateAPIKey(p.ID, "k", "env-hash", "ingest")

	k, err := repo.GetAPIKeyByHash("env-hash")
	if err != nil || k.Environment != "" {
		t.Fatalf("new key = %+v, %v; want empty environment", k, err)
	}
	if err := repo.SetAPIKeyEnvironment(id, "staging"); err != nil {
		t.Fatalf("SetAPIKeyEnvironment: %v", err)
	}
	if k, _ = repo.GetAPIKeyByHash("env-hash"); k.Environment != "staging" {
		t.Errorf("environment = %q, want staging", k.Environment)
	}
	if err := repo.SetAPIKeyEnvironment(id, ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if k, _ = repo.GetAPIKeyByHash("env-hash"); k.Environment != "" {
		t.Errorf("environment after clear = %q", k.Environment)
	}
	if err := repo.SetAPIKeyEnvironment(9999, "staging"); err != sql.ErrNoRows {
		t.Errorf("missing id = %v, want sql.ErrNoRows", err)
	}
}
