package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// A trace search on an attribute key outside the project's allow-list answers
// 400 with the reason; it never falls back to scanning spans (#779).
func TestTraceSearchOnAnUnindexedAttributeAnswers400(t *testing.T) {
	srv, sm, _ := setupQueryTestServer(t)
	token, _, err := sm.Create("admin", "local", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	q := url.Values{
		"project_id": {"1"},
		"from":       {now.Add(-time.Hour).Format(time.RFC3339)},
		"to":         {now.Add(time.Hour).Format(time.RFC3339)},
		"attr_key":   {"visit_id"},
		"attr_value": {"v1"},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/traces?"+q.Encode(), nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: token})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
	}
}
