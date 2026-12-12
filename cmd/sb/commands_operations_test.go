package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestWithPerUnitRatiosAndOrder(t *testing.T) {
	rows := []operationRow{
		{Operation: "page /app", Kind: "internal", SpanCount: 42000},
		{Operation: "GET /api/v1/auth/me", Kind: "client", SpanCount: 189000},
		{Operation: "GET /api/v1/runtime-config", Kind: "client", SpanCount: 84000},
	}
	got, err := withPerUnit(rows, "page /app")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		op   string
		unit float64
	}{{"GET /api/v1/auth/me", 4.5}, {"GET /api/v1/runtime-config", 2}, {"page /app", 1}}
	for i, w := range want {
		if got[i].Operation != w.op || got[i].PerUnit == nil || *got[i].PerUnit != w.unit {
			t.Errorf("row %d = %s %v, want %s %v", i, got[i].Operation, got[i].PerUnit, w.op, w.unit)
		}
	}
	if rows[0].PerUnit != nil {
		t.Error("input rows were modified")
	}
}

func TestWithPerUnitNeedsTheBaseOperation(t *testing.T) {
	rows := []operationRow{{Operation: "GET /x", SpanCount: 5}}
	if _, err := withPerUnit(rows, "page /app"); err == nil {
		t.Fatal("want an error when the base operation is absent")
	}
	rows = append(rows, operationRow{Operation: "page /app", SpanCount: 0})
	if _, err := withPerUnit(rows, "page /app"); err == nil {
		t.Fatal("want an error when the base operation has no spans")
	}
}

func TestOperationsSendsTheEnvironmentOnlyWhenAsked(t *testing.T) {
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/projects" {
			_ = json.NewEncoder(rw).Encode([]map[string]any{{"id": 7, "slug": "profotograaf"}})
			return
		}
		queries = append(queries, r.URL.Query())
		_, _ = rw.Write([]byte(`[{"operation":"page /app","kind":"internal","spanCount":4}]`))
	}))
	t.Cleanup(srv.Close)
	cfg, _ := json.Marshal(Config{URL: srv.URL, APIKey: "k"})
	path := filepath.Join(t.TempDir(), "cli.json")
	if err := os.WriteFile(path, cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SB_CONFIG", path)

	if err := cmdOperations([]string{"--project", "profotograaf", "--service", "web", "--environment", "production", "--per", "page /app"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdOperations([]string{"--project", "profotograaf", "--service", "web"}); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 {
		t.Fatalf("got %d operations requests, want 2", len(queries))
	}
	if got := queries[0].Get("environment"); got != "production" {
		t.Errorf("environment = %q, want production", got)
	}
	if _, set := queries[1]["environment"]; set {
		t.Error("environment was sent without the flag")
	}
}
