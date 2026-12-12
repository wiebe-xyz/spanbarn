package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// alertsServer answers the project list, the alert list of project 7 and the
// alert routes, and records every alert write it receives.
func alertsServer(t *testing.T) (writes *[]string, bodies *[]map[string]any) {
	t.Helper()
	var w []string
	var b []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer m2m-token" {
			http.Error(rw, "bad auth", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/projects":
			_ = json.NewEncoder(rw).Encode([]map[string]any{{"id": 7, "slug": "staging"}, {"id": 8, "slug": "prod"}})
		case r.URL.Path == "/api/v1/alerts" && r.Method == http.MethodGet:
			if r.URL.Query().Get("project_id") == "7" {
				_ = json.NewEncoder(rw).Encode([]map[string]any{{"id": 41}})
				return
			}
			_ = json.NewEncoder(rw).Encode([]map[string]any{})
		default:
			w = append(w, r.Method+" "+r.URL.Path)
			if r.Method == http.MethodPost {
				raw, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				b = append(b, body)
				rw.WriteHeader(http.StatusCreated)
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"id": 42})
		}
	}))
	t.Cleanup(srv.Close)
	cfg, _ := json.Marshal(Config{URL: srv.URL, AuthType: "oidc-m2m", AccessToken: "m2m-token"})
	path := filepath.Join(t.TempDir(), "cli.json")
	if err := os.WriteFile(path, cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SB_CONFIG", path)
	return &w, &b
}

func TestAlertsCreateSendsTheFormFieldsWithTheToken(t *testing.T) {
	writes, bodies := alertsServer(t)
	err := cmdAlerts([]string{"create", "--project", "staging", "--metric", "db.sql.connection.wait",
		"--agg", "rate", "--threshold", "0", "--for", "10", "--label", "db.pool=rw"})
	if err != nil {
		t.Fatal(err)
	}
	if len(*writes) != 1 || (*writes)[0] != "POST /api/v1/alerts" {
		t.Fatalf("writes = %v", *writes)
	}
	body := (*bodies)[0]
	if body["projectId"] != float64(7) || body["type"] != "metric_threshold" || body["metricName"] != "db.sql.connection.wait" ||
		body["metricAgg"] != "rate" || body["forMinutes"] != float64(10) || body["enabled"] != true {
		t.Errorf("body = %v", body)
	}
	if labels, _ := body["labelFilters"].(map[string]any); labels["db.pool"] != "rw" {
		t.Errorf("labelFilters = %v", body["labelFilters"])
	}
}

func TestAlertsDeleteRefusesAnAlertOfAnotherProject(t *testing.T) {
	writes, _ := alertsServer(t)
	if err := cmdAlerts([]string{"delete", "--project", "prod", "41"}); err == nil {
		t.Fatal("deleted an alert that belongs to another project")
	}
	if len(*writes) != 0 {
		t.Errorf("writes = %v, want none", *writes)
	}
	if err := cmdAlerts([]string{"delete", "--project", "staging", "41"}); err != nil {
		t.Fatal(err)
	}
	if len(*writes) != 1 || (*writes)[0] != "DELETE /api/v1/alerts/41" {
		t.Errorf("writes = %v", *writes)
	}
}

func TestAlertsNeedAProjectAndASubcommand(t *testing.T) {
	alertsServer(t)
	t.Chdir(t.TempDir())
	if err := cmdAlerts(nil); err == nil {
		t.Error("no subcommand was accepted")
	}
	if err := cmdAlerts([]string{"create", "--metric", "m"}); err == nil {
		t.Error("create without a project was accepted")
	}
}
