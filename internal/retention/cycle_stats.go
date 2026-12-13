package retention

import "go.opentelemetry.io/otel/attribute"

// cycleStats counts what one retention cycle did.
type cycleStats struct {
	errorsSampled         int64
	slowSamplesSkipped    int64
	spansDeleted          int64
	boringDeleted         int64
	errorSamplesDeleted   int64
	exemplarsPruned       int64
	aggregatesDeleted     int64
	metricsDeleted        int64
	rollupRowsDeleted     int64
	spanRollupRowsDeleted int64
	rollupBacklogRemains  bool
	logsDeleted           int64
	shardsRetired         int
	shardsDeleted         int
	shardRowsTrimmed      int64
	promptsDeleted        int64
	promptBacklogRemains  bool
	e2eUsersDeleted       int64
	webSessionsDeleted    int64
	spanLedgerDeleted     int64
	projectTracesEvicted  int64
	projectLogsDeleted    int64
	backlogRemains        bool
}

// cycleCounter names one cycleStats field as it appears in the cycle span
// attributes and in the "retention cycle complete" log line. value returns an
// int64, an int or a bool; the span attribute and the log argument keep that
// type. Dashboards and alerts read these names, so renaming one breaks them.
type cycleCounter struct {
	name  string
	value func(*cycleStats) any
}

// cycleCounters lists every counter once, in the order the span attributes and
// the log line report them.
var cycleCounters = []cycleCounter{
	{"errors_sampled", func(c *cycleStats) any { return c.errorsSampled }},
	{"slow_samples_skipped", func(c *cycleStats) any { return c.slowSamplesSkipped }},
	{"spans_deleted", func(c *cycleStats) any { return c.spansDeleted }},
	{"boring_deleted", func(c *cycleStats) any { return c.boringDeleted }},
	{"error_samples_deleted", func(c *cycleStats) any { return c.errorSamplesDeleted }},
	{"error_exemplars_pruned", func(c *cycleStats) any { return c.exemplarsPruned }},
	{"aggregates_deleted", func(c *cycleStats) any { return c.aggregatesDeleted }},
	{"metrics_deleted", func(c *cycleStats) any { return c.metricsDeleted }},
	{"rollup_rows_deleted", func(c *cycleStats) any { return c.rollupRowsDeleted }},
	{"span_rollup_rows_deleted", func(c *cycleStats) any { return c.spanRollupRowsDeleted }},
	{"rollup_backlog_remains", func(c *cycleStats) any { return c.rollupBacklogRemains }},
	{"logs_deleted", func(c *cycleStats) any { return c.logsDeleted }},
	{"shards_retired", func(c *cycleStats) any { return c.shardsRetired }},
	{"shards_deleted", func(c *cycleStats) any { return c.shardsDeleted }},
	{"shard_rows_trimmed", func(c *cycleStats) any { return c.shardRowsTrimmed }},
	{"prompts_deleted", func(c *cycleStats) any { return c.promptsDeleted }},
	{"prompt_backlog_remains", func(c *cycleStats) any { return c.promptBacklogRemains }},
	{"e2e_users_deleted", func(c *cycleStats) any { return c.e2eUsersDeleted }},
	{"web_sessions_deleted", func(c *cycleStats) any { return c.webSessionsDeleted }},
	{"span_ledger_deleted", func(c *cycleStats) any { return c.spanLedgerDeleted }},
	{"project_traces_evicted", func(c *cycleStats) any { return c.projectTracesEvicted }},
	{"project_logs_deleted", func(c *cycleStats) any { return c.projectLogsDeleted }},
	{"backlog_remains", func(c *cycleStats) any { return c.backlogRemains }},
}

func (c *cycleStats) attributes() []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(cycleCounters))
	for _, k := range cycleCounters {
		switch v := k.value(c).(type) {
		case int64:
			out = append(out, attribute.Int64(k.name, v))
		case int:
			out = append(out, attribute.Int(k.name, v))
		case bool:
			out = append(out, attribute.Bool(k.name, v))
		}
	}
	return out
}

func (c *cycleStats) logArgs() []any {
	out := make([]any, 0, 2*len(cycleCounters))
	for _, k := range cycleCounters {
		out = append(out, k.name, k.value(c))
	}
	return out
}
