package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
)

func TestAPIKeyMiddleware(t *testing.T) {
	rawKey := "test-api-key"
	hash := auth.HashKey(rawKey)
	authorizer := auth.NewAuthorizer(hash, nil, nil)

	handler := APIKeyMiddleware(authorizer)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pid := GetProjectID(r.Context())
		scope := GetScope(r.Context())
		if scope != "full" {
			t.Errorf("expected scope 'full', got %q", scope)
		}
		if pid != 0 {
			t.Errorf("expected projectID 0, got %d", pid)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-SpanBarn-Api-Key", rawKey)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestAPIKeyMiddlewareNoKey(t *testing.T) {
	authorizer := auth.NewAuthorizer(auth.HashKey("key"), nil, nil)

	handler := APIKeyMiddleware(authorizer)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("handler should not be called")
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestAPIKeyMiddlewareInvalidKey(t *testing.T) {
	authorizer := auth.NewAuthorizer(auth.HashKey("correct"), nil, nil)

	handler := APIKeyMiddleware(authorizer)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("handler should not be called")
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-SpanBarn-Api-Key", "wrong")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

// brokenKeyLookup is a key store that cannot answer, as a database in WAL
// recovery cannot.
type brokenKeyLookup struct{}

func (brokenKeyLookup) GetAPIKeyByHash(string) (auth.APIKeyRecord, error) {
	return auth.APIKeyRecord{}, errors.New("connection hook: attempt to write a readonly database (264)")
}
func (brokenKeyLookup) TouchAPIKey(int64) error { return nil }

// A key the store could not look up was not judged: the exporter gets a 503 it
// retries, and a stored key's absence stays a 401.
func TestAPIKeyMiddlewareAnswers503WhenTheKeyStoreFails(t *testing.T) {
	authorizer := auth.NewAuthorizer("", brokenKeyLookup{}, nil)
	handler := APIKeyMiddleware(authorizer)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("handler should not be called")
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-SpanBarn-Api-Key", "some-key")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("expected a Retry-After header")
	}
}

func TestSessionMiddleware(t *testing.T) {
	svc, _ := newTestSessions(t)
	token := mintSession(t, svc, "admin")

	handler := SessionMiddleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username := GetUsername(r.Context())
		if username != "admin" {
			t.Errorf("expected username 'admin', got %q", username)
		}
		if ws, ok := GetWebSession(r.Context()); !ok || ws.AuthMethod != "local" {
			t.Errorf("expected local web session on context, got %+v (ok=%v)", ws, ok)
		}
		w.WriteHeader(http.StatusOK)
	}))

	// Test with cookie.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: token})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 with cookie, got %d", rec.Code)
	}

	// Test with Bearer token.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	rec2 := httptest.NewRecorder()

	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Errorf("expected 200 with bearer, got %d", rec2.Code)
	}
}

func TestSessionMiddlewareNoSession(t *testing.T) {
	svc, _ := newTestSessions(t)

	handler := SessionMiddleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("handler should not be called")
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

// fakeKeyLookup implements auth.KeyLookup, returning a fixed record for a
// single known hash.
type fakeKeyLookup struct {
	hash string
	rec  auth.APIKeyRecord
}

func (f *fakeKeyLookup) GetAPIKeyByHash(keyHash string) (auth.APIKeyRecord, error) {
	if keyHash == f.hash {
		return f.rec, nil
	}
	return auth.APIKeyRecord{}, auth.ErrKeyNotFound
}

func (f *fakeKeyLookup) TouchAPIKey(int64) error { return nil }

func TestSessionOrReadKey(t *testing.T) {
	sm, _ := newTestSessions(t)
	token := mintSession(t, sm, "admin")

	readKey := "read-key-raw"
	ingestKey := "ingest-key-raw"
	lookup := &fakeKeyLookup{}
	authorizer := auth.NewAuthorizer("", lookup, nil)

	newHandler := func() http.Handler {
		return SessionOrReadKey(sm, authorizer, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_ = r
		}))
	}

	t.Run("read key allows GET and scopes project", func(t *testing.T) {
		lookup.hash = auth.HashKey(readKey)
		lookup.rec = auth.APIKeyRecord{ID: 1, ProjectID: 7, Scope: "read"}

		var gotPID int64
		var gotQueryPID string
		handler := SessionOrReadKey(sm, authorizer, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPID = GetProjectID(r.Context())
			gotQueryPID = r.URL.Query().Get("project_id")
			w.WriteHeader(http.StatusOK)
		}))

		// The client names the key's own project: the request passes, scoped to it.
		req := httptest.NewRequest(http.MethodGet, "/api/v1/traces?project_id=7", nil)
		req.Header.Set("X-SpanBarn-Api-Key", readKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if gotPID != 7 {
			t.Errorf("expected ctx projectID 7, got %d", gotPID)
		}
		if gotQueryPID != "7" {
			t.Errorf("expected project_id query 7, got %q", gotQueryPID)
		}

		// No project named: the key's project is injected.
		gotQueryPID = ""
		req = httptest.NewRequest(http.MethodGet, "/api/v1/traces", nil)
		req.Header.Set("X-SpanBarn-Api-Key", readKey)
		handler.ServeHTTP(httptest.NewRecorder(), req)
		if gotQueryPID != "7" {
			t.Errorf("expected project_id 7 injected, got %q", gotQueryPID)
		}
	})

	t.Run("read key refuses a request that names another project", func(t *testing.T) {
		lookup.hash = auth.HashKey(readKey)
		lookup.rec = auth.APIKeyRecord{ID: 1, ProjectID: 7, Scope: "read"}

		reached := false
		handler := SessionOrReadKey(sm, authorizer, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reached = true
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/v1/traces?project_id=99", nil)
		req.Header.Set("X-SpanBarn-Api-Key", readKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for another project, got %d", rec.Code)
		}
		if reached {
			t.Error("the handler ran for a request naming another project")
		}
		body := rec.Body.String()
		if !strings.Contains(body, "7") || !strings.Contains(body, "99") {
			t.Errorf("the answer should name both projects, got %q", body)
		}
	})

	t.Run("read key rejects non-GET", func(t *testing.T) {
		lookup.hash = auth.HashKey(readKey)
		lookup.rec = auth.APIKeyRecord{ID: 1, ProjectID: 7, Scope: "read"}

		req := httptest.NewRequest(http.MethodPost, "/api/v1/traces", nil)
		req.Header.Set("X-SpanBarn-Api-Key", readKey)
		rec := httptest.NewRecorder()
		newHandler().ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for non-GET read key, got %d", rec.Code)
		}
	})

	t.Run("ingest key forbidden", func(t *testing.T) {
		lookup.hash = auth.HashKey(ingestKey)
		lookup.rec = auth.APIKeyRecord{ID: 2, ProjectID: 7, Scope: "ingest"}

		req := httptest.NewRequest(http.MethodGet, "/api/v1/traces", nil)
		req.Header.Set("X-SpanBarn-Api-Key", ingestKey)
		rec := httptest.NewRecorder()
		newHandler().ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for ingest key, got %d", rec.Code)
		}
	})

	t.Run("invalid key unauthorized", func(t *testing.T) {
		lookup.hash = auth.HashKey(readKey)
		lookup.rec = auth.APIKeyRecord{ID: 1, ProjectID: 7, Scope: "read"}

		req := httptest.NewRequest(http.MethodGet, "/api/v1/traces", nil)
		req.Header.Set("X-SpanBarn-Api-Key", "totally-wrong")
		rec := httptest.NewRecorder()
		newHandler().ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for invalid key, got %d", rec.Code)
		}
	})

	t.Run("session still works without key", func(t *testing.T) {
		var gotUser string
		handler := SessionOrReadKey(sm, authorizer, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotUser = GetUsername(r.Context())
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/v1/traces", nil)
		req.AddCookie(&http.Cookie{Name: "session", Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for session, got %d", rec.Code)
		}
		if gotUser != "admin" {
			t.Errorf("expected username 'admin', got %q", gotUser)
		}
	})

	t.Run("no credentials unauthorized", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/traces", nil)
		rec := httptest.NewRecorder()
		newHandler().ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 with no creds, got %d", rec.Code)
		}
	})

	t.Run("nil authorizer falls back to session", func(t *testing.T) {
		handler := SessionOrReadKey(sm, nil, nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		// A key is ignored when no authorizer is configured; session required.
		req := httptest.NewRequest(http.MethodGet, "/api/v1/traces", nil)
		req.Header.Set("X-SpanBarn-Api-Key", readKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 (no session, key ignored), got %d", rec.Code)
		}
	})
}

func TestSessionMiddlewareExpired(t *testing.T) {
	// Mint a session, then move the service clock past its absolute cap.
	svc, _ := newTestSessions(t)
	expiredToken := mintSession(t, svc, "admin")
	svc.SetClock(func() time.Time { return time.Now().Add(2 * time.Hour) })

	handler := SessionMiddleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("handler should not be called")
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: expiredToken})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for expired session, got %d", rec.Code)
	}
}

// TestSessionMiddlewareForgedToken: a syntactically fine but unknown opaque
// handle has no row, so it must be rejected.
func TestSessionMiddlewareForgedToken(t *testing.T) {
	svc, _ := newTestSessions(t)
	handler := SessionMiddleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("handler should not be called")
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: auth.NewSessionToken()})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for forged token, got %d", rec.Code)
	}
}

// lockedSessionStore fails every session lookup the way a busy database does.
type lockedSessionStore struct{ *repository.Repository }

func (lockedSessionStore) GetWebSessionByIDHash(string) (service.WebSession, error) {
	return service.WebSession{}, errors.New("database is locked")
}

// A session lookup that fails answers 503. A 401 would send the SPA to the
// login page and drop a working session.
func TestSessionMiddlewareAnswers503WhenTheLookupFails(t *testing.T) {
	_, repo := newTestSessions(t)
	svc := session.NewService(lockedSessionStore{repo}, 3600, 3600, nil)
	handler := SessionMiddleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("handler should not be called")
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "some-token"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", rec.Code)
	}
}
