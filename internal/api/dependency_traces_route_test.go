package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The web client calls /api/v1/dependencies/traces from the dependency detail
// page. The mux registers /api/v1/dependencies as an exact path, so the
// sub-path needs its own entry; without one the call answers 404.
func TestDependencyTracesRouteAnswers(t *testing.T) {
	srv, sm, _ := setupQueryTestServer(t)
	token, _, err := sm.Create("admin", "local", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("requires a session", func(t *testing.T) {
		rec := dashboardGet(t, srv, "", "/api/v1/dependencies/traces", filterRange())
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("reaches the handler", func(t *testing.T) {
		rec := dashboardGet(t, srv, token, "/api/v1/dependencies/traces", filterRange())
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status without target = %d, want 400 from the handler: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("answers a list for a target", func(t *testing.T) {
		p := filterRange()
		p.Set("target", "postgresql")
		p.Set("target_type", "database")
		rec := dashboardGet(t, srv, token, "/api/v1/dependencies/traces", p)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
		}
		var got []json.RawMessage
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatalf("body is not a JSON array: %v", err)
		}
	})
}
