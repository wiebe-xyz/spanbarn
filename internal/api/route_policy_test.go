package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// TestEveryRoutePolicyNamesAMountedRoute holds routePolicies to the routes a
// fully wired server mounts. The CORS tier and the read-budget exemption are
// looked up by exact path before routing, so a policy whose path no route has
// (after a rename, say) would silently stop applying: a streaming route would
// get the read budget and an ingest route the strict CORS tier.
func TestEveryRoutePolicyNamesAMountedRoute(t *testing.T) {
	sm, repo := newTestSessions(t)
	q := ingest.NewQueue(16)
	sp, err := spool.NewSpool(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Close() })
	srv := NewServerWithQuery(ServerConfig{APIKey: "test-key", Version: "test"},
		ingest.NewHandler(q, sp, 0, slog.Default()), service.NewQueryService(repo, nil, nil), sm, slog.Default(),
		WithRepository(repo))

	for path, pol := range routePolicies {
		_, pattern := srv.mux.Handler(httptest.NewRequest(http.MethodGet, path, nil))
		if pattern == "" {
			t.Errorf("routePolicies names %s, which no route mounts", path)
		}
		if pol == (routePolicy{}) {
			t.Errorf("routePolicies lists %s with the default policy; drop the entry", path)
		}
	}
}
