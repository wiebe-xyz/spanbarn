package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/wiebe-xyz/spanbarn/internal/session"
)

func browserCallback(query string, cookies ...*http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/callback?"+query, nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	return req
}

func staleCookies(next string) []*http.Cookie {
	cs := []*http.Cookie{
		{Name: oidcStateCookie, Value: "state-1|" + oauth2.GenerateVerifier()},
		{Name: oidcNonceCookie, Value: "nonce-1"},
	}
	if next != "" {
		cs = append(cs, &http.Cookie{Name: oidcNextCookie, Value: next})
	}
	return cs
}

func newSigninServer(t *testing.T) (*Server, *session.Service) {
	t.Helper()
	idp := newFakeIdP(t)
	svc, _ := newTestSessions(t)
	return &Server{logger: slog.Default(), oidc: idp.client(), sessions: svc}, svc
}

func hasCookie(rec *httptest.ResponseRecorder, name string) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name && c.MaxAge >= 0 && c.Value != "" {
			return true
		}
	}
	return false
}

func TestStaleStateRestartsSignInOnceKeepingTheWantedPage(t *testing.T) {
	s, _ := newSigninServer(t)
	rec := httptest.NewRecorder()
	s.handleOIDCCallback(rec, browserCallback("code=c&state=evil", staleCookies("/services?x=1")...))

	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", rec.Code)
	}
	want := "/api/v1/oidc/login?next=" + url.QueryEscape("/services?x=1")
	if got := rec.Header().Get("Location"); got != want {
		t.Fatalf("location = %q, want %q", got, want)
	}
	if !hasCookie(rec, oidcRetryCookie) {
		t.Fatal("retry cookie not set")
	}
}

func TestSecondStaleStateDoesNotLoop(t *testing.T) {
	s, _ := newSigninServer(t)
	cs := append(staleCookies("/services"), &http.Cookie{Name: oidcRetryCookie, Value: "1"})
	rec := httptest.NewRecorder()
	s.handleOIDCCallback(rec, browserCallback("code=c&state=evil", cs...))

	if got := rec.Header().Get("Location"); got != "/login?error=expired" {
		t.Fatalf("location = %q, want the sign-in page with expired", got)
	}
	if hasCookie(rec, oidcRetryCookie) {
		t.Error("retry cookie must be cleared on the final failure")
	}
}

func TestStaleCallbackWithLiveSessionGoesToTheWantedPage(t *testing.T) {
	s, svc := newSigninServer(t)
	token, _, err := svc.Create("wiebe", "oidc", &session.OIDCData{})
	if err != nil {
		t.Fatal(err)
	}
	cs := append(staleCookies("/services"), &http.Cookie{Name: "session", Value: token})
	rec := httptest.NewRecorder()
	s.handleOIDCCallback(rec, browserCallback("code=c&state=evil", cs...))

	if got := rec.Header().Get("Location"); got != "/services" {
		t.Fatalf("location = %q, want /services without an error", got)
	}
}

func TestForeignReturnPathIsNotFollowed(t *testing.T) {
	s, svc := newSigninServer(t)
	token, _, err := svc.Create("wiebe", "oidc", &session.OIDCData{})
	if err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{"https://evil.example/x", "//evil.example"} {
		cs := append(staleCookies(next), &http.Cookie{Name: "session", Value: token})
		rec := httptest.NewRecorder()
		s.handleOIDCCallback(rec, browserCallback("code=c&state=evil", cs...))
		if got := rec.Header().Get("Location"); got != "/" {
			t.Errorf("next %q: location = %q, want /", next, got)
		}
		rec = httptest.NewRecorder()
		s.handleOIDCCallback(rec, browserCallback("code=c&state=evil", staleCookies(next)...))
		if got := rec.Header().Get("Location"); got != "/api/v1/oidc/login" {
			t.Errorf("next %q: restart location = %q, want the bare login URL", next, got)
		}
	}
}

func TestAPIClientKeepsTheJSONAnswer(t *testing.T) {
	s, _ := newSigninServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/callback?code=c&state=evil", nil)
	req.Header.Set("Accept", "application/json")
	for _, c := range staleCookies("") {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	s.handleOIDCCallback(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "oidc state mismatch") {
		t.Errorf("body = %q", rec.Body.String())
	}
	if rec.Header().Get("Location") != "" {
		t.Error("an API client must not be redirected")
	}
}

func TestProviderErrorsMapToFixedCodes(t *testing.T) {
	s, _ := newSigninServer(t)
	cases := map[string]string{
		"access_denied":           "access_denied",
		"server_error":            "unavailable",
		"temporarily_unavailable": "unavailable",
		"<script>alert(1)":        "failed",
	}
	for providerErr, code := range cases {
		rec := httptest.NewRecorder()
		s.handleOIDCCallback(rec, browserCallback("error="+url.QueryEscape(providerErr)+"&error_description=secret+text&state=x", staleCookies("")...))
		loc := rec.Header().Get("Location")
		if loc != "/login?error="+code {
			t.Errorf("provider error %q: location = %q, want code %q", providerErr, loc, code)
		}
		if strings.Contains(loc, "secret") || strings.Contains(loc, "script") {
			t.Errorf("provider text leaked into %q", loc)
		}
	}
}

func TestMissingCodeAndFailedExchangeEndOnTheSignInPage(t *testing.T) {
	s, _ := newSigninServer(t)
	state := "state-1"
	cs := []*http.Cookie{
		{Name: oidcStateCookie, Value: state + "|" + oauth2.GenerateVerifier()},
		{Name: oidcNonceCookie, Value: "nonce-1"},
	}
	rec := httptest.NewRecorder()
	s.handleOIDCCallback(rec, browserCallback("state="+state, cs...))
	if got := rec.Header().Get("Location"); got != "/login?error=failed" {
		t.Errorf("missing code: location = %q", got)
	}
	rec = httptest.NewRecorder()
	s.handleOIDCCallback(rec, browserCallback("code=bad&state="+state, cs...))
	if got := rec.Header().Get("Location"); got != "/login?error=failed" {
		t.Errorf("failed exchange: location = %q", got)
	}
}

func TestLoginStartFailureEndsOnTheSignInPage(t *testing.T) {
	s, _ := newSigninServer(t)
	s.sessions = nil
	rec := httptest.NewRecorder()
	s.handleOIDCCallback(rec, browserCallback("code=c&state=x"))
	if got := rec.Header().Get("Location"); got != "/login?error=unavailable" {
		t.Errorf("location = %q", got)
	}
}
