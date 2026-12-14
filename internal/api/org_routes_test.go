package api

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// routePaths lists every route the api package names in its source as
// "METHOD /path": the string literals that start like a route, with GET for a
// pattern that names no method. A route that is added later shows up
// here without anyone touching a test table.
func routePaths(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("list sources: %v", err)
	}
	seen := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			method, path := http.MethodGet, v
			if m, rest, found := strings.Cut(v, " /"); found && m == strings.ToUpper(m) {
				method, path = m, "/"+rest
			}
			for _, prefix := range []string{"/api/", "/v1/", "/internal/", "/metrics", "/.well-known/"} {
				if strings.HasPrefix(path, prefix) && !strings.ContainsAny(path, " \n%") {
					seen[method+" "+path] = true
				}
			}
			return true
		})
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

var wildcard = regexp.MustCompile(`\{[^}]*\}`)

// routesOpenToAnyOrganization are the routes a signed-in session from an
// organization other than the owner's may reach, with the reason each one is
// open. Every other route that answers must refuse it with 403.
var routesOpenToAnyOrganization = map[string]string{
	"/api/v1/health":                  "public",
	"/api/v1/version":                 "public",
	"/api/v1/client-config":           "public",
	"/.well-known/iambarn-theme.json": "public",
	"/metrics":                        "public, bearer token of its own",
	"/api/v1/client-errors":           "public, browser crash reports",
	"/api/v1/oidc/login":              "sign-in",
	"/api/v1/oidc/callback":           "sign-in",
	"/api/v1/oidc/logout-complete":    "sign-in",
	"/api/v1/oidc/backchannel-logout": "IdP call",
	"/api/v1/session/refresh":         "answers about the caller's own session",
	"/api/v1/me":                      "answers about the caller itself",
	"/api/iam-proxy/":                 "forwards the caller's own token to IamBarn",
	"/api/iam-proxy":                  "redirects to /api/iam-proxy/",
	"/api/v1/projects":                "lists only the projects that name the organization",
	"/api/v1/projects/":               "lists only the projects that name the organization",
	"/api/v1/spans":                   "ingest key, not a session",
	"/v1/traces":                      "ingest key, not a session",
	"/v1/metrics":                     "ingest key, not a session",
	"/v1/logs":                        "ingest key, not a session",
	"/internal/v1/ingest":             "internal key, not a session",
	"/api/v1/e2e/session":             "ingest key, not a session",
}

// TestForeignOrganizationIsRefusedOnEveryRoute is lead 18: a session from an
// organization besides the owner's gets 403 on every route the package names,
// except the ones listed above. The read routes refuse it by project, the
// session-only routes by organization; a probe with no project_id reaches the
// first check on both, so a route added without either guard answers something
// else and fails here.
func TestForeignOrganizationIsRefusedOnEveryRoute(t *testing.T) {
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
	srv.SetOIDCClient(auth.NewOIDCClient(auth.OIDCConfig{RequiredOrganizationIDs: []string{testOrgHome, testOrgOther}}))

	mint := func(org string) string {
		token, _, err := sm.Create("user-"+org, "oidc", &session.OIDCData{
			Claims:          auth.OIDCClaims{Subject: "sub-" + org, OrganizationID: org},
			AccessExpiresAt: time.Now().Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	foreign, owner := mint(testOrgOther), mint(testOrgHome)
	probe := func(route, token string) int {
		method, path, _ := strings.Cut(route, " ")
		// The live tail streams until its request ends, so a route that lets
		// the caller in must not hang the test.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, method, wildcard.ReplaceAllString(path, "1"), nil)
		req.AddCookie(&http.Cookie{Name: "session", Value: token})
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	paths := routePaths(t)
	named := map[string]bool{}
	for _, route := range paths {
		_, path, _ := strings.Cut(route, " ")
		named[path] = true
	}
	for path := range routesOpenToAnyOrganization {
		if !named[path] {
			t.Errorf("routesOpenToAnyOrganization lists %s, which no source file names; drop it", path)
		}
	}
	checked := 0
	for _, route := range paths {
		_, path, _ := strings.Cut(route, " ")
		if _, open := routesOpenToAnyOrganization[path]; open {
			continue
		}
		code := probe(route, foreign)
		if code == http.StatusNotFound {
			continue // not a registered route
		}
		checked++
		if code != http.StatusForbidden {
			t.Errorf("%s as a foreign organization = %d, want 403", route, code)
		}
	}
	if checked < 30 {
		t.Fatalf("only %d routes were probed of %d paths; the probe is not reaching the routes", checked, len(paths))
	}
	// The owner organization passes the same gate, so the 403s above come from
	// the organization check and not from a missing session.
	if code := probe("GET /api/v1/settings", owner); code == http.StatusForbidden || code == http.StatusUnauthorized {
		t.Errorf("GET /api/v1/settings as the owner organization = %d", code)
	}
}

// ownerOnly lets through every caller except one from a foreign organization.
func TestOwnerOnlyRefusesOnlyAForeignOrganization(t *testing.T) {
	oc := auth.NewOIDCClient(auth.OIDCConfig{RequiredOrganizationIDs: []string{"org-owner", "org-e2e"}})
	cases := []struct {
		name string
		org  string
		oidc func() *auth.OIDCClient
		want int
	}{
		{"owner organization", "org-owner", func() *auth.OIDCClient { return oc }, 200},
		{"no organization (local session or key)", "", func() *auth.OIDCClient { return oc }, 200},
		{"foreign organization", "org-e2e", func() *auth.OIDCClient { return oc }, 403},
		{"OIDC client not wired yet", "org-e2e", func() *auth.OIDCClient { return nil }, 200},
		{"no OIDC getter", "org-e2e", nil, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, caller := withCaller(httptest.NewRequest("GET", "/x", nil).Context())
			caller.org = tc.org
			rec := httptest.NewRecorder()
			ownerOnly(tc.oidc)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })).
				ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil).WithContext(ctx))
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
