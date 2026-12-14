package service

import (
	"encoding/json"
	"testing"
)

// The summaries embed LatencyStats. The API contract is flat JSON, so the five
// stats keys must sit at the top level of every summary and no key may hold a
// nested object for them.
func TestSummariesMarshalLatencyStatsFlat(t *testing.T) {
	stats := LatencyStats{ErrorCount: 3, ErrorRate: 0.25, P50Us: 10, P95Us: 20, P99Us: 30}
	want := map[string]float64{"errorCount": 3, "errorRate": 0.25, "p50Us": 10, "p95Us": 20, "p99Us": 30}

	cases := map[string]any{
		"ServiceSummary":       ServiceSummary{LatencyStats: stats},
		"OperationSummary":     OperationSummary{LatencyStats: stats},
		"DependencySummary":    DependencySummary{LatencyStats: stats},
		"DatabaseQuerySummary": DatabaseQuerySummary{LatencyStats: stats},
		"PromptSummary":        PromptSummary{LatencyStats: stats},
		"TraceGroupSummary":    TraceGroupSummary{LatencyStats: stats},
	}
	for name, v := range cases {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: marshal: %v", name, err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatalf("%s: unmarshal: %v", name, err)
		}
		for key, val := range want {
			if got[key] != val {
				t.Errorf("%s: top-level %q = %v, want %v (json %s)", name, key, got[key], val, b)
			}
		}
		for key, val := range got {
			if _, nested := val.(map[string]any); nested {
				t.Errorf("%s: key %q holds a nested object (json %s)", name, key, b)
			}
		}
	}
}
