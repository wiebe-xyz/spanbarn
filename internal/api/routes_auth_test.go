package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// TestRoutesAdmitAReadKeyOnlyWhereTheyShould pins the auth class of each
// handler's routes. A read key reaches the read routes of every handler type; the
// routes that hold per-user or owner state answer it with 401. A 403 counts as
// admitted: the key passed auth and the handler refused it (the rejection
// counters span every project, so a project-bound key is turned away there).
func TestRoutesAdmitAReadKeyOnlyWhereTheyShould(t *testing.T) {
	sm, repo := newTestSessions(t)
	q := ingest.NewQueue(16)
	sp, err := spool.NewSpool(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Close() })
	const readKey = "read-key-raw"
	lookup := &fakeKeyLookup{hash: auth.HashKey(readKey), rec: auth.APIKeyRecord{ID: 1, ProjectID: 7, Scope: "read"}}
	srv := NewServerWithQuery(ServerConfig{APIKey: "test-key", Version: "test"},
		ingest.NewHandler(q, sp, 0, slog.Default()), service.NewQueryService(repo, nil, nil), sm, slog.Default(),
		WithRepository(repo), WithAuthorizer(auth.NewAuthorizer("", lookup, nil)))

	routes := []struct {
		path     string
		readKey  bool
		describe string
	}{
		{"/api/v1/services", true, "query handlers"},
		{"/api/v1/traces/groups", true, "query handlers, uncached"},
		{"/api/v1/dashboard/counts", true, "query handlers"},
		{"/api/v1/web-vitals", false, "query handlers, session only"},
		{"/api/v1/web-vitals/timeseries", false, "query handlers, session only"},
		{"/api/v1/metrics/names", true, "metrics handlers"},
		{"/api/v1/metrics/series", true, "metrics handlers"},
		{"/api/v1/logs", true, "logs handlers"},
		{"/api/v1/logs/histogram", true, "logs handlers"},
		{"/api/v1/pinned-traces", false, "logs handlers, per-user state"},
		{"/api/v1/projects", true, "project handlers"},
		{"/api/v1/apikey-rejections", true, "key rejection handlers"},
		{"/api/v1/alerts", false, "alert handlers"},
		{"/api/v1/settings", false, "settings handlers"},
		{"/api/v1/saved-queries", false, "saved query handlers"},
		{"/api/v1/trace-exclusions", false, "trace exclusion handlers"},
		{"/api/v1/export", false, "export handlers"},
	}
	for _, rt := range routes {
		req := httptest.NewRequest(http.MethodGet, rt.path, nil)
		req.Header.Set("X-SpanBarn-Api-Key", readKey)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		admitted := rec.Code != http.StatusUnauthorized
		if rec.Code == http.StatusNotFound {
			t.Errorf("%s (%s) is not registered", rt.path, rt.describe)
			continue
		}
		if admitted != rt.readKey {
			t.Errorf("%s (%s) with a read key = %d, readKey admitted want %v", rt.path, rt.describe, rec.Code, rt.readKey)
		}
	}
}
