package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
)

func TestSessionOrOwnerToken(t *testing.T) {
	sm, _ := newTestSessions(t)
	oc, sign, issuer := newTestOIDC(t, "spanbarn-cli")
	oidcFn := func() *auth.OIDCClient { return oc }

	reached := 0
	handler := SessionOrOwnerToken(sm, oidcFn)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	token := func(roles []string, org string) string {
		return sign(map[string]any{
			"iss": issuer, "sub": "imc_seat", "aud": []string{"spanbarn-cli"},
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
			"token_use": "access_token", "roles": roles,
			"organization_id": org, "client_id": "imc_seat", "client_name": "iambarn-seat",
		})
	}
	call := func(method, bearer string) *httptest.ResponseRecorder {
		reached = 0
		req := httptest.NewRequest(method, "/api/v1/alerts?project_id=7", nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	t.Run("owner token writes and the write is logged with the client id", func(t *testing.T) {
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
		t.Cleanup(func() { slog.SetDefault(prev) })

		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			buf.Reset()
			rec := call(m, token([]string{"owner"}, testOrgHome))
			if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
				t.Fatalf("%s: code = %d, want a success", m, rec.Code)
			}
			if reached != 1 {
				t.Fatalf("%s: handler reached %d times, want 1", m, reached)
			}
			line := buf.String()
			for _, want := range []string{"alert changed through access token", "client_id=imc_seat", "client_name=iambarn-seat", "method=" + m, "project_id=7"} {
				if !strings.Contains(line, want) {
					t.Errorf("%s: audit line %q lacks %q", m, line, want)
				}
			}
		}
	})

	t.Run("owner token reads without an audit line", func(t *testing.T) {
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
		t.Cleanup(func() { slog.SetDefault(prev) })

		if rec := call(http.MethodGet, token([]string{"owner"}, testOrgHome)); rec.Code != http.StatusOK {
			t.Fatalf("code = %d, want 200", rec.Code)
		}
		if buf.Len() != 0 {
			t.Errorf("a read logged %q", buf.String())
		}
	})

	t.Run("operator token reads and cannot write", func(t *testing.T) {
		tok := token([]string{"operator"}, testOrgHome)
		if rec := call(http.MethodGet, tok); rec.Code != http.StatusOK {
			t.Errorf("GET code = %d, want 200", rec.Code)
		}
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			rec := call(m, tok)
			if rec.Code != http.StatusForbidden || reached != 0 {
				t.Errorf("%s: code = %d reached = %d, want 403 and 0", m, rec.Code, reached)
			}
		}
	})

	t.Run("token without an allowed role gets 403 on read and write", func(t *testing.T) {
		tok := token([]string{"member"}, testOrgHome)
		for _, m := range []string{http.MethodGet, http.MethodPost} {
			if rec := call(m, tok); rec.Code != http.StatusForbidden || reached != 0 {
				t.Errorf("%s: code = %d reached = %d, want 403 and 0", m, rec.Code, reached)
			}
		}
	})

	t.Run("owner of another organization gets 403", func(t *testing.T) {
		for _, m := range []string{http.MethodGet, http.MethodPost} {
			if rec := call(m, token([]string{"owner"}, "org-elsewhere")); rec.Code != http.StatusForbidden || reached != 0 {
				t.Errorf("%s: code = %d reached = %d, want 403 and 0", m, rec.Code, reached)
			}
		}
	})

	t.Run("no token gets 401", func(t *testing.T) {
		for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			if rec := call(m, ""); rec.Code != http.StatusUnauthorized || reached != 0 {
				t.Errorf("%s: code = %d reached = %d, want 401 and 0", m, rec.Code, reached)
			}
		}
	})

	t.Run("token for another audience gets 401", func(t *testing.T) {
		tok := sign(map[string]any{
			"iss": issuer, "sub": "imc_seat", "aud": []string{"somebody-else"},
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
			"token_use": "access_token", "roles": []string{"owner"}, "organization_id": testOrgHome,
		})
		if rec := call(http.MethodPost, tok); rec.Code != http.StatusUnauthorized || reached != 0 {
			t.Errorf("code = %d reached = %d, want 401 and 0", rec.Code, reached)
		}
	})

	t.Run("without OIDC a JWT is judged as a session and refused", func(t *testing.T) {
		h := SessionOrOwnerToken(sm, func() *auth.OIDCClient { return nil })(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/alerts", nil)
		req.Header.Set("Authorization", "Bearer "+token([]string{"owner"}, testOrgHome))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("code = %d, want 401", rec.Code)
		}
	})
}
