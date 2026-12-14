package api

import (
	"encoding/json"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

func TestMergeAttrsJSONLaterLayerWins(t *testing.T) {
	got := mergeAttrsJSON(
		map[string]any{"a": "resource", "b": "resource"},
		nil,
		map[string]any{"b": "record", "c": 3},
	)
	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatalf("not JSON: %v (%s)", err, got)
	}
	if m["a"] != "resource" || m["b"] != "record" || m["c"] != float64(3) || len(m) != 3 {
		t.Fatalf("merged attributes = %v", m)
	}
}

func TestMergeAttrsJSONNilWhenNoLayerHoldsAnAttribute(t *testing.T) {
	if got := mergeAttrsJSON(nil, map[string]any{}, nil); got != nil {
		t.Fatalf("got %s, want nil", got)
	}
	if got := mergeAttrsJSON(); got != nil {
		t.Fatalf("got %s, want nil", got)
	}
}

// The JSON API and OTLP both end in finishSpanRecord, so a span carrying a SQL
// statement comes out the same whichever door it came in by.
func TestFinishSpanRecord(t *testing.T) {
	cases := []struct {
		name         string
		rec          model.SpanRecord
		wantName     string
		wantResource string
	}{
		{
			"resource derived from attributes, parameter lists collapsed",
			model.SpanRecord{Name: "SELECT", Attributes: json.RawMessage(`{"db.statement":"SELECT * FROM t WHERE id IN (?,?,?)"}`)},
			"SELECT",
			"SELECT * FROM t WHERE id IN (?, …)",
		},
		{
			"a resource the client sent is kept",
			model.SpanRecord{Name: "GET", Resource: "GET /x", Attributes: json.RawMessage(`{"http.route":"/y"}`)},
			"GET",
			"GET /x",
		},
		{"no attributes, no resource", model.SpanRecord{Name: "op"}, "op", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := tc.rec
			finishSpanRecord(&rec)
			if rec.Name != tc.wantName || rec.Resource != tc.wantResource {
				t.Fatalf("name %q resource %q, want %q and %q", rec.Name, rec.Resource, tc.wantName, tc.wantResource)
			}
		})
	}
}
