package session_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
)

const (
	testOrg = "org-1"
	grace   = time.Hour
)

// fakeStore wraps the real repository so a test can flip it read-only or make
// one write fail.
type fakeStore struct {
	*repository.Repository
	readOnly  bool
	createErr error
	updateErr error
}

func (f *fakeStore) ReadOnly() bool { return f.readOnly }

func (f *fakeStore) CreateWebSession(ws service.WebSession) error {
	if f.createErr != nil {
		return f.createErr
	}
	return f.Repository.CreateWebSession(ws)
}

func (f *fakeStore) UpdateWebSessionTokens(idHash, idToken, accessToken, refreshToken string, accessExpiresAt int64, claimsJSON string, lastRefreshAt int64) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	return f.Repository.UpdateWebSessionTokens(idHash, idToken, accessToken, refreshToken, accessExpiresAt, claimsJSON, lastRefreshAt)
}

// issuer is a minimal OIDC provider: discovery, a token endpoint whose reply
// the test chooses, and a revocation endpoint that records what it was sent.
type issuer struct {
	srv         *httptest.Server
	tokenCalls  atomic.Int64
	revoked     atomic.Value // last refresh token sent to /oauth2/revoke
	revokeCode  atomic.Int64
	lastRefresh atomic.Value // refresh_token of the last grant
	reply       func(w http.ResponseWriter, call int64)
}

func newIssuer(t *testing.T) *issuer {
	t.Helper()
	is := &issuer{}
	is.revokeCode.Store(http.StatusOK)
	mux := http.NewServeMux()
	is.srv = httptest.NewServer(mux)
	t.Cleanup(is.srv.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                is.srv.URL,
			"authorization_endpoint":                is.srv.URL + "/oauth2/authorize",
			"token_endpoint":                        is.srv.URL + "/oauth2/token",
			"jwks_uri":                              is.srv.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"EdDSA"},
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{}})
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		is.lastRefresh.Store(r.Form.Get("refresh_token"))
		n := is.tokenCalls.Add(1)
		is.reply(w, n)
	})
	mux.HandleFunc("/oauth2/revoke", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		is.revoked.Store(r.Form.Get("token"))
		w.WriteHeader(int(is.revokeCode.Load()))
	})
	return is
}

// grant answers every refresh with a rotated token pair.
func (is *issuer) grant(access, refresh string, expiresIn int) {
	is.reply = func(w http.ResponseWriter, _ int64) {
		w.Header().Set("Content-Type", "application/json")
		body := map[string]any{"access_token": access, "refresh_token": refresh, "token_type": "Bearer"}
		if expiresIn > 0 {
			body["expires_in"] = expiresIn
		}
		_ = json.NewEncoder(w).Encode(body)
	}
}

func (is *issuer) invalidGrant() {
	is.reply = func(w http.ResponseWriter, _ int64) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}
}

func (is *issuer) down() {
	is.reply = func(w http.ResponseWriter, _ int64) { http.Error(w, "boom", http.StatusInternalServerError) }
}

func (is *issuer) client() *auth.OIDCClient {
	return auth.NewOIDCClient(auth.OIDCConfig{
		Issuer:                  is.srv.URL,
		ClientID:                "spanbarn-web",
		ClientSecret:            "sek",
		RedirectURL:             "https://spanbarn.example.com/api/v1/oidc/callback",
		RequiredOrganizationIDs: []string{testOrg},
		PostLogoutRedirectURI:   "https://spanbarn.example.com/",
	})
}

// env is a session service over a real in-memory store with a movable clock.
type env struct {
	svc   *session.Service
	store *fakeStore
	is    *issuer
	now   time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	db, err := engine.NewDB(":memory:")
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := engine.MigrateSingleFile(context.Background(), db.DB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	e := &env{store: &fakeStore{Repository: repository.NewRepository(db.DB)}, is: newIssuer(t), now: time.Now()}
	e.svc = session.NewService(e.store, 12*3600, int(grace.Seconds()), nil)
	e.svc.SetClock(func() time.Time { return e.now })
	e.svc.SetOIDCProvider(func() *auth.OIDCClient { return e.is.client() })
	return e
}

// mint creates an OIDC session whose access token expires accessIn from now.
func (e *env) mint(t *testing.T, accessIn time.Duration, refreshToken string, roles ...string) string {
	t.Helper()
	token, _, err := e.svc.Create("alice", "oidc", &session.OIDCData{
		Claims:          auth.OIDCClaims{Subject: "sub-1", SessionID: "sid-1", OrganizationID: testOrg, Roles: roles},
		IDToken:         "id-1",
		AccessToken:     "at-1",
		RefreshToken:    refreshToken,
		AccessExpiresAt: e.now.Add(accessIn),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return token
}

func (e *env) row(t *testing.T, token string) (service.WebSession, error) {
	t.Helper()
	return e.store.GetWebSessionByIDHash(auth.HashSessionToken(token))
}

func (e *env) advance(d time.Duration) { e.now = e.now.Add(d) }

func TestFreshAccessTokenNeedsNoRefresh(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 900)
	token := e.mint(t, 10*time.Minute, "rt-1", "operator")

	res, err := e.svc.Authenticate(context.Background(), token)
	if err != nil || res.Session.AccessToken != "at-1" {
		t.Fatalf("Authenticate: %+v, %v", res, err)
	}
	if n := e.is.tokenCalls.Load(); n != 0 {
		t.Fatalf("%d token calls for a live access token", n)
	}
}

func TestExpiredAccessTokenIsRefreshedAndPersisted(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 900)
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.advance(2 * time.Minute)

	res, err := e.svc.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if res.Session.AccessToken != "at-2" || res.Session.RefreshToken != "rt-2" || res.RefreshDue {
		t.Fatalf("returned %+v", res)
	}
	if got := e.is.lastRefresh.Load(); got != "rt-1" {
		t.Fatalf("grant used refresh token %v, want rt-1", got)
	}
	row, err := e.row(t, token)
	if err != nil || row.AccessToken != "at-2" || row.RefreshToken != "rt-2" || row.LastRefreshAt != e.now.Unix() {
		t.Fatalf("stored row %+v, %v", row, err)
	}
	// The next request sees the renewed token and does not call the issuer.
	if _, err := e.svc.Authenticate(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if n := e.is.tokenCalls.Load(); n != 1 {
		t.Fatalf("%d token calls, want 1", n)
	}
}

func TestRefreshStartsInsideTheSkew(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 900)
	token := e.mint(t, 20*time.Second, "rt-1", "operator") // within the 30 s skew
	if _, err := e.svc.Authenticate(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if n := e.is.tokenCalls.Load(); n != 1 {
		t.Fatalf("%d token calls, want 1", n)
	}
}

func TestMissingExpiresInFallsBackToFifteenMinutes(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 0)
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.advance(2 * time.Minute)
	if _, err := e.svc.Authenticate(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	row, _ := e.row(t, token)
	if want := e.now.Add(15 * time.Minute).Unix(); row.AccessExpiresAt != want {
		t.Fatalf("access expiry %d, want %d", row.AccessExpiresAt, want)
	}
}

func TestInvalidGrantEndsTheSessionWithoutGrace(t *testing.T) {
	e := newEnv(t)
	e.is.invalidGrant()
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.advance(2 * time.Minute)

	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	if _, err := e.row(t, token); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("row survived a dead refresh token: %v", err)
	}
}

func TestSessionWithoutRefreshTokenEndsWithItsAccessToken(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 900)
	token := e.mint(t, time.Minute, "", "operator")
	e.advance(2 * time.Minute)

	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	if n := e.is.tokenCalls.Load(); n != 0 {
		t.Fatalf("%d token calls with nothing to refresh", n)
	}
	if _, err := e.row(t, token); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("row survived: %v", err)
	}
}

func TestTransientFailureServesStaleUntilGraceRunsOut(t *testing.T) {
	e := newEnv(t)
	e.is.down()
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.advance(2 * time.Minute)
	failedAt := e.now.Unix()

	res, err := e.svc.Authenticate(context.Background(), token)
	if err != nil || res.Session.AccessToken != "at-1" {
		t.Fatalf("first failure should serve stale: %+v, %v", res, err)
	}
	row, _ := e.row(t, token)
	if row.RefreshFailingSince != failedAt {
		t.Fatalf("failing since %d, want %d", row.RefreshFailingSince, failedAt)
	}

	// Grace is measured from the first failure, not from the latest.
	e.advance(grace - time.Minute)
	if _, err := e.svc.Authenticate(context.Background(), token); err != nil {
		t.Fatalf("still inside grace: %v", err)
	}
	row, _ = e.row(t, token)
	if row.RefreshFailingSince != failedAt {
		t.Fatalf("a later failure moved the stamp to %d", row.RefreshFailingSince)
	}
	e.advance(2 * time.Minute)
	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("grace exhausted: want ErrInvalid, got %v", err)
	}
}

func TestRecoveryClearsTheFailureStamp(t *testing.T) {
	e := newEnv(t)
	e.is.down()
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.advance(2 * time.Minute)
	if _, err := e.svc.Authenticate(context.Background(), token); err != nil {
		t.Fatal(err)
	}

	e.is.grant("at-2", "rt-2", 900)
	res, err := e.svc.Authenticate(context.Background(), token)
	if err != nil || res.Session.AccessToken != "at-2" || res.Session.RefreshFailingSince != 0 {
		t.Fatalf("after recovery: %+v, %v", res, err)
	}
	row, _ := e.row(t, token)
	if row.RefreshFailingSince != 0 {
		t.Fatalf("stored stamp %d after recovery", row.RefreshFailingSince)
	}
}

func TestUnconfiguredOIDCServesStaleWithinGrace(t *testing.T) {
	e := newEnv(t)
	e.svc.SetOIDCProvider(func() *auth.OIDCClient { return nil })
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.advance(2 * time.Minute)
	if _, err := e.svc.Authenticate(context.Background(), token); err != nil {
		t.Fatalf("want stale service, got %v", err)
	}
	e.advance(grace + time.Minute)
	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("want ErrInvalid after grace, got %v", err)
	}
}

func TestRefreshRevokesASessionWhoseClaimsLostAccess(t *testing.T) {
	cases := map[string][]string{
		"role dropped": {"viewer"},
		"no role":      nil,
	}
	for name, roles := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.is.grant("at-2", "rt-2", 900)
			token := e.mint(t, time.Minute, "rt-1", roles...)
			e.advance(2 * time.Minute)
			if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
				t.Fatalf("want ErrInvalid, got %v", err)
			}
			if _, err := e.row(t, token); !errors.Is(err, service.ErrNotFound) {
				t.Fatalf("row survived: %v", err)
			}
		})
	}
}

func TestPersistFailureEndsTheSession(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 900)
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.advance(2 * time.Minute)
	e.store.updateErr = errors.New("row vanished")
	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
}

func TestReadOnlyReplicaNeverSpendsTheRefreshToken(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 900)
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.store.readOnly = true
	e.advance(2 * time.Minute)

	res, err := e.svc.Authenticate(context.Background(), token)
	if err != nil || !res.RefreshDue || res.Session.AccessToken != "at-1" {
		t.Fatalf("want stale + RefreshDue, got %+v, %v", res, err)
	}
	if n := e.is.tokenCalls.Load(); n != 0 {
		t.Fatalf("read-only replica called the token endpoint %d times", n)
	}

	e.advance(grace + time.Minute)
	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("past grace: want ErrInvalid, got %v", err)
	}
	// The absolute cap has not passed, so the row loads and the refresh is refused.
	if _, err := e.svc.RefreshNow(context.Background(), token, ""); !errors.Is(err, session.ErrRefreshUnavailable) {
		t.Fatalf("RefreshNow on read-only: %v", err)
	}
	if n := e.is.tokenCalls.Load(); n != 0 {
		t.Fatalf("read-only RefreshNow called the token endpoint %d times", n)
	}
}

func TestReadOnlyReplicaKeepsAnExpiredRow(t *testing.T) {
	e := newEnv(t)
	token := e.mint(t, time.Minute, "rt-1", "operator")
	e.store.readOnly = true
	e.advance(13 * time.Hour) // past the 12 h absolute cap
	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	if _, err := e.row(t, token); err != nil {
		t.Fatalf("a read-only replica deleted the row: %v", err)
	}
}

func TestAbsoluteCapDeletesTheRowOnTheWriter(t *testing.T) {
	e := newEnv(t)
	token := e.mint(t, time.Hour, "rt-1", "operator")
	e.advance(13 * time.Hour)
	if _, err := e.svc.Authenticate(context.Background(), token); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	if _, err := e.row(t, token); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("expired row kept: %v", err)
	}
}

func TestRefreshNowForcesAGrantBeforeExpiry(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-2", "rt-2", 900)
	token := e.mint(t, 10*time.Minute, "rt-1", "operator")

	ws, err := e.svc.RefreshNow(context.Background(), token, "")
	if err != nil || ws.AccessToken != "at-2" {
		t.Fatalf("RefreshNow: %+v, %v", ws, err)
	}
	if n := e.is.tokenCalls.Load(); n != 1 {
		t.Fatalf("%d token calls, want 1", n)
	}
}

func TestRefreshNowSkipsAGrantAnotherRequestAlreadyDid(t *testing.T) {
	e := newEnv(t)
	e.is.grant("at-3", "rt-3", 900)
	token := e.mint(t, 10*time.Minute, "rt-1", "operator")

	// The caller saw an older access token than the row now carries.
	ws, err := e.svc.RefreshNow(context.Background(), token, "at-0")
	if err != nil || ws.AccessToken != "at-1" {
		t.Fatalf("RefreshNow: %+v, %v", ws, err)
	}
	if n := e.is.tokenCalls.Load(); n != 0 {
		t.Fatalf("%d token calls for a session that was already refreshed", n)
	}
}

func TestRefreshNowLeavesLocalSessionsAlone(t *testing.T) {
	e := newEnv(t)
	token, _, err := e.svc.Create("admin", "local", nil)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := e.svc.RefreshNow(context.Background(), token, "")
	if err != nil || ws.Username != "admin" {
		t.Fatalf("RefreshNow: %+v, %v", ws, err)
	}
	if _, err := e.svc.RefreshNow(context.Background(), "nope", ""); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("unknown token: %v", err)
	}
}

func TestCreateStoresOIDCArtifactsAndDefaultsTheAccessExpiry(t *testing.T) {
	e := newEnv(t)
	token, _, err := e.svc.Create("alice", "oidc", &session.OIDCData{
		Claims:       auth.OIDCClaims{Subject: "sub-1", SessionID: "sid-1"},
		AccessToken:  "at",
		RefreshToken: "rt",
	})
	if err != nil {
		t.Fatal(err)
	}
	row, _ := e.row(t, token)
	if row.IdpSub != "sub-1" || row.IdpSid != "sid-1" || row.AccessToken != "at" || row.RefreshToken != "rt" {
		t.Fatalf("row %+v", row)
	}
	if want := e.now.Add(15 * time.Minute).Unix(); row.AccessExpiresAt != want {
		t.Fatalf("access expiry %d, want %d", row.AccessExpiresAt, want)
	}
	if row.AbsoluteExpiresAt != e.now.Add(12*time.Hour).Unix() {
		t.Fatalf("absolute expiry %d", row.AbsoluteExpiresAt)
	}
}

func TestCreateReportsAStoreFailure(t *testing.T) {
	e := newEnv(t)
	e.store.createErr = errors.New("disk full")
	if token, _, err := e.svc.Create("a", "local", nil); err == nil || token != "" {
		t.Fatalf("want an error and no token, got %q, %v", token, err)
	}
}

func TestNewServiceDefaults(t *testing.T) {
	svc := session.NewService(nil, 0, 0, nil)
	if svc.TTL() != 12*time.Hour {
		t.Fatalf("default TTL %v", svc.TTL())
	}
	// A nil store makes every token invalid instead of panicking.
	if _, err := svc.Authenticate(context.Background(), "x"); !errors.Is(err, session.ErrInvalid) {
		t.Fatalf("nil store: %v", err)
	}
	if url := svc.Logout(context.Background(), "x"); url != "" {
		t.Fatalf("nil store logout: %q", url)
	}
}

func TestLogoutRevokesAtTheIssuerAndBuildsTheEndSessionURL(t *testing.T) {
	e := newEnv(t)
	token := e.mint(t, time.Hour, "rt-1", "operator")

	raw := e.svc.Logout(context.Background(), token)
	u, err := url.Parse(raw)
	if err != nil || !strings.HasSuffix(u.Path, "/oauth2/end-session") {
		t.Fatalf("logout URL %q, %v", raw, err)
	}
	q := u.Query()
	if q.Get("id_token_hint") != "id-1" || q.Get("client_id") != "spanbarn-web" ||
		q.Get("post_logout_redirect_uri") != "https://spanbarn.example.com/" {
		t.Fatalf("query %v", q)
	}
	if got := e.is.revoked.Load(); got != "rt-1" {
		t.Fatalf("revoked %v, want rt-1", got)
	}
	if _, err := e.row(t, token); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("row survived logout: %v", err)
	}
}

func TestLogoutStillEndsTheSessionWhenRevocationFails(t *testing.T) {
	e := newEnv(t)
	e.is.revokeCode.Store(http.StatusInternalServerError)
	token := e.mint(t, time.Hour, "rt-1", "operator")

	if raw := e.svc.Logout(context.Background(), token); raw == "" {
		t.Fatal("no end-session URL after a failed revocation")
	}
	if _, err := e.row(t, token); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("row survived logout: %v", err)
	}
}

func TestLogoutOfAnUnknownTokenIsANoOp(t *testing.T) {
	e := newEnv(t)
	if raw := e.svc.Logout(context.Background(), "nope"); raw != "" {
		t.Fatalf("unknown token returned %q", raw)
	}
	if raw := e.svc.Logout(context.Background(), ""); raw != "" {
		t.Fatalf("empty token returned %q", raw)
	}
}

func TestLogoutWithoutOIDCClientSkipsTheIssuer(t *testing.T) {
	e := newEnv(t)
	token := e.mint(t, time.Hour, "rt-1", "operator")
	e.svc.SetOIDCProvider(func() *auth.OIDCClient { return nil })
	if raw := e.svc.Logout(context.Background(), token); raw != "" {
		t.Fatalf("got %q", raw)
	}
	if _, err := e.row(t, token); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("row survived logout: %v", err)
	}
}
