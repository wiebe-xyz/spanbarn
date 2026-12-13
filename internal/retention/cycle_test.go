package retention

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
)

func TestNewCycleCutoffs(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	cut := newCycleCutoffs(now, Config{
		InterestingRetentionHours: 2,
		ErrorRetentionDays:        3,
		AggregateRetentionDays:    4,
		MetricsRetentionDays:      5,
		LogRetentionHours:         6,
		ErrorLogRetentionDays:     7,
	})
	checks := map[string]struct{ got, want time.Time }{
		"interesting": {cut.interesting, now.Add(-2 * time.Hour)},
		"errors":      {cut.errors, now.Add(-72 * time.Hour)},
		"aggregates":  {cut.aggregates, now.Add(-96 * time.Hour)},
		"metrics":     {cut.metrics, now.Add(-120 * time.Hour)},
		"logs":        {cut.logs, now.Add(-6 * time.Hour)},
		"errorLogs":   {cut.errorLogs, now.Add(-168 * time.Hour)},
	}
	for name, c := range checks {
		if !c.got.Equal(c.want) {
			t.Errorf("%s cutoff = %v, want %v", name, c.got, c.want)
		}
	}
}

func TestCycleStatsReportsEveryCounter(t *testing.T) {
	st := cycleStats{spansDeleted: 4, backlogRemains: true}
	attrs := st.attributes()
	args := st.logArgs()
	if len(attrs) != 23 {
		t.Fatalf("attributes = %d, want 23", len(attrs))
	}
	if len(args) != 46 {
		t.Fatalf("log args = %d, want 46 (23 key/value pairs)", len(args))
	}
}

// wantCounterNames is the set of names dashboards and alerts read from the
// retention cycle span and log line. Adding a counter means adding it here.
var wantCounterNames = []string{
	"errors_sampled", "slow_samples_skipped", "spans_deleted", "boring_deleted",
	"error_samples_deleted", "error_exemplars_pruned", "aggregates_deleted",
	"metrics_deleted", "rollup_rows_deleted", "span_rollup_rows_deleted",
	"rollup_backlog_remains", "logs_deleted", "shards_retired", "shards_deleted",
	"shard_rows_trimmed", "prompts_deleted", "prompt_backlog_remains",
	"e2e_users_deleted", "web_sessions_deleted", "span_ledger_deleted",
	"project_traces_evicted", "project_logs_deleted", "backlog_remains",
}

func TestCycleCounterNamesAreStable(t *testing.T) {
	var names []string
	for _, k := range cycleCounters {
		names = append(names, k.name)
	}
	if !reflect.DeepEqual(names, wantCounterNames) {
		t.Fatalf("counter names = %v, want %v", names, wantCounterNames)
	}
}

func TestCycleStatsAttributesAndLogArgsAgree(t *testing.T) {
	st := cycleStats{
		errorsSampled: 1, spansDeleted: 2, shardsRetired: 3, shardsDeleted: 4,
		rollupBacklogRemains: true, backlogRemains: true,
	}
	attrs := st.attributes()
	args := st.logArgs()
	for i, name := range wantCounterNames {
		if string(attrs[i].Key) != name {
			t.Errorf("attribute %d = %q, want %q", i, attrs[i].Key, name)
		}
		if args[2*i] != name {
			t.Errorf("log key %d = %v, want %q", i, args[2*i], name)
		}
		// The log value and the span attribute carry the same value and type.
		var want any
		switch attrs[i].Value.Type() {
		case attribute.INT64:
			want = attrs[i].Value.AsInt64()
		case attribute.BOOL:
			want = attrs[i].Value.AsBool()
		}
		if want != nil && fmt.Sprint(args[2*i+1]) != fmt.Sprint(want) {
			t.Errorf("%s log value = %v (%T), want %v", name, args[2*i+1], args[2*i+1], want)
		}
	}
	if got := args[2*12+1]; got != 3 {
		t.Errorf("shards_retired log value = %v (%T), want int 3", got, got)
	}
}

// newCycle works the cutoffs out once, from the config it is given, and starts
// the counters at zero.
func TestNewCycleBuildsCutoffsOnceFromConfig(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	cfg := Config{InterestingRetentionHours: 2, ErrorRetentionDays: 3}
	c := newCycle(cfg, now, nil)
	if c.cfg.InterestingRetentionHours != 2 {
		t.Errorf("cfg not kept: %+v", c.cfg)
	}
	if want := now.Add(-2 * time.Hour); !c.cut.interesting.Equal(want) {
		t.Errorf("interesting cutoff = %v, want %v", c.cut.interesting, want)
	}
	if !c.cut.now.Equal(now) {
		t.Errorf("now = %v, want %v", c.cut.now, now)
	}
	if c.stats != (cycleStats{}) {
		t.Errorf("stats not zero: %+v", c.stats)
	}
}
