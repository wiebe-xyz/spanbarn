package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// storeExpiredM2MConfig writes the config an `sb login --client-id ...
// --client-secret ...` leaves behind, with an access token that is already past
// its expiry, and points the CLI at it.
func storeExpiredM2MConfig(t *testing.T, apiURL, issuer string, expiry int64) {
	t.Helper()
	t.Setenv("SB_CONFIG", filepath.Join(t.TempDir(), "cli.json"))
	err := saveConfig(Config{
		URL: apiURL, AuthType: "oidc-m2m", OIDCIssuer: issuer,
		OIDCClientID: "svc", OIDCClientSecret: "s3cret",
		AccessToken: "stale-token", TokenExpiry: expiry,
	})
	if err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
}

// fakeAPI accepts only the token the issuer mints and counts its requests.
func fakeAPI(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer m2m-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid or expired token"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

// An M2M login holds a client id and secret, so no command needs a human after
// the access token expires: the CLI mints a new one and stores it.
func TestM2MTokenIsReMintedBeforeARequestPastItsExpiry(t *testing.T) {
	issuer, st := fakeIssuer(t)
	api, seen := fakeAPI(t)
	storeExpiredM2MConfig(t, api.URL, issuer.URL, time.Now().Add(-time.Hour).Unix())

	c, err := newClient()
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	if _, err := c.get("/api/v1/projects"); err != nil {
		t.Fatalf("request after expiry: %v", err)
	}
	if st.lastGrant != "client_credentials" {
		t.Errorf("issuer saw grant %q, want client_credentials", st.lastGrant)
	}
	if len(*seen) != 1 || (*seen)[0] != "Bearer m2m-token" {
		t.Errorf("API saw %v, want one request with the new token (no wasted 401)", *seen)
	}
	saved, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if saved.AccessToken != "m2m-token" || saved.TokenExpiry <= time.Now().Unix() {
		t.Errorf("stored token %q expiry %d: the new token and its expiry were not written back",
			saved.AccessToken, saved.TokenExpiry)
	}
}

// A token with no stored expiry (or one the API rejects early) is renewed from
// the 401 and the request retried once.
func TestM2MTokenIsReMintedAfterA401(t *testing.T) {
	issuer, _ := fakeIssuer(t)
	api, seen := fakeAPI(t)
	storeExpiredM2MConfig(t, api.URL, issuer.URL, 0)

	c, err := newClient()
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	if _, err := c.get("/api/v1/projects"); err != nil {
		t.Fatalf("request after 401: %v", err)
	}
	if len(*seen) != 2 || (*seen)[1] != "Bearer m2m-token" {
		t.Errorf("API saw %v, want the stale token then the new one", *seen)
	}
}

// The scope asked at login is stored and asked again at every renewal, so a
// renewed token carries what the first one did.
func TestM2MRenewalAsksForTheScopeOfTheLogin(t *testing.T) {
	issuer, st := fakeIssuer(t)
	api, _ := fakeAPI(t)
	t.Setenv("SB_CONFIG", filepath.Join(t.TempDir(), "cli.json"))

	cfg := Config{URL: api.URL}
	if err := clientCredentialsLogin(&cfg, issuer.URL, "svc", "s3cret", "spanbarn.read"); err != nil {
		t.Fatalf("login: %v", err)
	}
	if st.lastScope != "spanbarn.read" {
		t.Fatalf("login asked for scope %q, want spanbarn.read", st.lastScope)
	}
	cfg.TokenExpiry = time.Now().Add(-time.Hour).Unix()
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	c, err := newClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.get("/api/v1/projects"); err != nil {
		t.Fatalf("request after expiry: %v", err)
	}
	if st.lastScope != "spanbarn.read" {
		t.Errorf("renewal asked for scope %q, want spanbarn.read", st.lastScope)
	}
}

// When the renewal itself fails (a rotated client secret, an unreachable
// issuer), the 401 the caller sees says so.
func TestFailedRenewalIsNamedInTheError(t *testing.T) {
	issuer, _ := fakeIssuer(t)
	api, _ := fakeAPI(t)
	storeExpiredM2MConfig(t, api.URL, issuer.URL, time.Now().Add(-time.Hour).Unix())
	issuer.Close() // the token endpoint is gone

	c, err := newClient()
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.get("/api/v1/projects")
	if err == nil {
		t.Fatal("request with a stale token and no issuer must fail")
	}
	for _, want := range []string{"HTTP 401", "renewing the access token failed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}
