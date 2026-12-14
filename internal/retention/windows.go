package retention

import "time"

// window is one retention window: the one place its settings key, unit,
// fallback default, disk-pressure floor and Config field are named. withDefaults
// fills it, effectiveConfig overrides it from the settings table, Tier.Apply
// shortens it, and every age cutoff and tier duration is read through it, so a
// window cannot be wired into one of those and missed in another.
type window struct {
	setting string             // settings-table key that overrides the configured value
	unit    time.Duration      // what one count of the window is: a minute, an hour or a day
	def     int                // fallback when the count is zero or less; 0 means the window has none
	floor   int                // the smallest count disk pressure shortens it to; 0 means pressure leaves it alone
	field   func(*Config) *int // the Config field holding the count
}

// The windows. Raw telemetry carries a floor and shortens under disk pressure;
// derived data (aggregates, error samples, error logs, the coarse rollup tiers)
// does not, because it is what an operator needs after the incident that caused
// the pressure.
var (
	winInteresting = window{"retention_interesting_hours", time.Hour, 48, 1, func(c *Config) *int { return &c.InterestingRetentionHours }}
	winBoring      = window{"boring_retention_minutes", time.Minute, 30, 5, func(c *Config) *int { return &c.BoringRetentionMinutes }}
	winErrors      = window{"retention_error_days", day, 90, 0, func(c *Config) *int { return &c.ErrorRetentionDays }}
	winExemplars   = window{"retention_error_exemplar_days", day, 30, 0, func(c *Config) *int { return &c.ErrorExemplarDays }}
	winAggregates  = window{"retention_aggregated_days", day, 30, 0, func(c *Config) *int { return &c.AggregateRetentionDays }}
	winMetrics     = window{"metrics_retention_days", day, 7, 1, func(c *Config) *int { return &c.MetricsRetentionDays }}
	winLogs        = window{"log_retention_hours", time.Hour, 24, 1, func(c *Config) *int { return &c.LogRetentionHours }}
	winErrorLogs   = window{"error_log_retention_days", day, 30, 0, func(c *Config) *int { return &c.ErrorLogRetentionDays }}
	winPrompts     = window{"prompt_retention_days", day, 30, 1, func(c *Config) *int { return &c.PromptRetentionDays }}

	winMetric5m      = window{"metric_rollup_retention_days", day, 2, 1, func(c *Config) *int { return &c.MetricRollupRetentionDays }}
	winMetricHourly  = window{"metric_rollup_hourly_days", day, 30, 0, func(c *Config) *int { return &c.HourlyRollupDays }}
	winMetricDaily   = window{"metric_rollup_daily_days", day, 365, 0, func(c *Config) *int { return &c.DailyRollupDays }}
	winMetricWeekly  = window{"metric_rollup_weekly_days", day, 730, 0, func(c *Config) *int { return &c.WeeklyRollupDays }}
	winMetricMonthly = window{"metric_rollup_monthly_days", day, 0, 0, func(c *Config) *int { return &c.MonthlyRollupDays }}

	winSpan5m     = window{"span_rollup_5m_hours", time.Hour, 72, 6, func(c *Config) *int { return &c.SpanRollup5mHours }}
	winSpanHourly = window{"span_rollup_hourly_days", day, 30, 0, func(c *Config) *int { return &c.SpanRollupHourlyDays }}
	winSpanDaily  = window{"span_rollup_daily_days", day, 400, 0, func(c *Config) *int { return &c.SpanRollupDailyDays }}

	winSlowSamples = window{"retention_slow_sample_traces", 0, 10, 0, func(c *Config) *int { return &c.SlowSampleTraces }}
)

const day = 24 * time.Hour

// windows lists every window once. A new window that is not in this list gets no
// default, no settings override and no disk-pressure floor; the test that
// compares it with Config's int fields fails when one is missing.
//
// MonthlyRollupDays has no default on purpose: 0 means keep indefinitely, which
// is the point of a monthly tier (about a megabyte a year at ~1,500 series a
// month). retention_slow_sample_traces is a count of traces with no unit; it
// rides the table for its default and settings override and has no cutoff.
var windows = []window{
	winInteresting, winBoring, winErrors, winExemplars, winAggregates, winMetrics,
	winLogs, winErrorLogs, winPrompts,
	winMetric5m, winMetricHourly, winMetricDaily, winMetricWeekly, winMetricMonthly,
	winSpan5m, winSpanHourly, winSpanDaily,
	winSlowSamples,
}

// span is how long the window keeps data under cfg.
func (w window) span(cfg Config) time.Duration {
	return time.Duration(*w.field(&cfg)) * w.unit
}

// cutoff is the oldest instant the window keeps, counted back from now.
func (w window) cutoff(now time.Time, cfg Config) time.Time {
	return now.Add(-w.span(cfg))
}

// WindowSettingKeys lists the settings-table key of every retention window. The
// settings API keeps its own allow-list of writable keys (internal/api cannot
// import this package), and a test there holds that list to this one: a key the
// worker reads but the API refuses is a window nobody can change at runtime.
func WindowSettingKeys() []string {
	keys := make([]string, 0, len(windows))
	for _, win := range windows {
		keys = append(keys, win.setting)
	}
	return keys
}
