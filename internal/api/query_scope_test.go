package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseQueryScopeReadsTheSharedParameters(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet,
		"/x?project_id=7&service=checkout&from=2026-12-01T10:00:00Z&to=1764583200", nil)

	got, err := parseQueryScope(r)
	if err != nil {
		t.Fatalf("parseQueryScope: %v", err)
	}
	if got.ProjectID != 7 || got.Service != "checkout" {
		t.Errorf("project/service = %d/%q, want 7/checkout", got.ProjectID, got.Service)
	}
	if want := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC); !got.From.Equal(want) {
		t.Errorf("from = %v, want %v (RFC 3339)", got.From, want)
	}
	if want := time.Unix(1764583200, 0); !got.To.Equal(want) {
		t.Errorf("to = %v, want %v (Unix seconds)", got.To, want)
	}
}

func TestParseQueryScopeDefaults(t *testing.T) {
	got, err := parseQueryScope(httptest.NewRequest(http.MethodGet, "/x?project_id=abc", nil))
	if err != nil {
		t.Fatalf("parseQueryScope: %v", err)
	}
	if got.ProjectID != 0 || got.Service != "" || !got.From.IsZero() || !got.To.IsZero() {
		t.Errorf("scope = %+v, want the zero scope (an unreadable project_id reads as 0)", got)
	}
}

func TestParseQueryScopeRejectsAnUnreadableRange(t *testing.T) {
	for _, q := range []string{"from=yesterday", "to=soon"} {
		if _, err := parseQueryScope(httptest.NewRequest(http.MethodGet, "/x?"+q, nil)); err == nil {
			t.Errorf("?%s: no error, want one", q)
		}
	}
}

func TestParseGetScopeAnswersMethodAndRangeErrors(t *testing.T) {
	cases := []struct {
		name, method, target string
		wantOK               bool
		wantStatus           int
	}{
		{"valid", http.MethodGet, "/x?project_id=3", true, http.StatusOK},
		{"wrong method", http.MethodPost, "/x", false, http.StatusMethodNotAllowed},
		{"bad range", http.MethodGet, "/x?from=nope", false, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			scope, ok := parseGetScope(w, httptest.NewRequest(tc.method, tc.target, nil))
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if w.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if ok && scope.ProjectID != 3 {
				t.Errorf("project = %d, want 3", scope.ProjectID)
			}
		})
	}
}
