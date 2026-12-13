package config

import "strings"

// RetentionConfig groups the data-retention windows.
type RetentionConfig struct {
	// FullHours is retained only to detect SPANBARN_RETENTION_FULL_HOURS still
	// being set: the window it named is now the boring-span classifier
	// (BoringMinutes). Nothing reads it for behaviour — see
	// ObsoleteRetentionFullHoursSet.
	FullHours          int // SPANBARN_RETENTION_FULL_HOURS (obsolete, ignored)
	AggregatedDays     int // SPANBARN_RETENTION_AGGREGATED_DAYS
	ErrorDays          int // SPANBARN_RETENTION_ERROR_DAYS
	ErrorExemplarDays  int // SPANBARN_RETENTION_ERROR_EXEMPLAR_DAYS — how long to keep one error trace per (service, operation, day) (default 30)
	SlowSampleTraces   int // SPANBARN_RETENTION_SLOW_SAMPLE_TRACES — traces per (project, service, operation) and hour copied to error samples for being slow alone (default 10)
	InterestingHours   int // SPANBARN_RETENTION_INTERESTING_HOURS
	BoringMinutes      int // SPANBARN_BORING_RETENTION_MINUTES — short retention for sampled boring spans
	MetricsDays        int // SPANBARN_METRICS_RETENTION_DAYS — how long to keep raw metric data points
	LogHours           int // SPANBARN_LOG_RETENTION_HOURS — how long to keep log records (default 24)
	ErrorLogDays       int // SPANBARN_ERROR_LOG_RETENTION_DAYS — how long to keep logs for error traces (default 30)
	PromptDays         int // SPANBARN_PROMPT_RETENTION_DAYS — how long to keep LLM prompt records (default 30)
	DeleteBatchYieldMS int // SPANBARN_RETENTION_DELETE_BATCH_YIELD_MS — pause between batched retention deletes so the WAL checkpoint and reads aren't starved (default 200)
	// Rollup tier windows. Metric rollups are compacted 5m → 1h → 1d → 1w → 1mo
	// by internal/metricrollup, and each tier keeps its own window. Storage is bounded
	// by resolution rather than by a single cutoff: a year of history costs a
	// few thousand monthly rows, while the 5-minute tier — which is where
	// cardinality actually bites — is held to days. A tier is only ever deleted
	// up to the point it has been compacted into the tier above it.
	RollupDays        int // SPANBARN_METRIC_ROLLUP_RETENTION_DAYS — 5-minute tier (default 2)
	RollupHourlyDays  int // SPANBARN_METRIC_ROLLUP_HOURLY_DAYS (default 30)
	RollupDailyDays   int // SPANBARN_METRIC_ROLLUP_DAILY_DAYS (default 365)
	RollupWeeklyDays  int // SPANBARN_METRIC_ROLLUP_WEEKLY_DAYS (default 730)
	RollupMonthlyDays int // SPANBARN_METRIC_ROLLUP_MONTHLY_DAYS (default 0 = keep indefinitely)
	// Span rollup tier windows (span_rollups, compacted 5m → 1h → 1d by
	// internal/spanrollup), deleted only as far as they were compacted.
	SpanRollup5mHours    int // SPANBARN_SPAN_ROLLUP_5M_HOURS (default 72)
	SpanRollupHourlyDays int // SPANBARN_SPAN_ROLLUP_HOURLY_DAYS (default 30)
	SpanRollupDailyDays  int // SPANBARN_SPAN_ROLLUP_DAILY_DAYS (default 400)
	// CompactBucketsPerPass bounds how many target buckets each tier compacts in
	// one pass, keeping a single write-lock hold short. The compactor paces
	// itself: it runs every few seconds while there is backlog and falls back to
	// its idle interval once the ladder is current.
	CompactBucketsPerPass int // SPANBARN_ROLLUP_COMPACT_BUCKETS_PER_PASS (default 12)
	// CompactEnabled turns rollup compaction off without a rollback. Compaction
	// writes the coarse tiers and moves the watermark retention deletes up to,
	// so turning it off stops both: the tiers stop growing and nothing is
	// dropped. That is the right trade when compaction itself is misbehaving on
	// a database whose shape only production has.
	CompactEnabled bool // SPANBARN_ROLLUP_COMPACT_ENABLED (default 1)
	// DiskElevatedPct / DiskCriticalPct are the percentages of the database
	// volume in use at which retention starts shortening its raw-telemetry
	// windows. Time-based retention alone cannot bound the database — when
	// ingest volume rises, a fixed window stops fitting on the disk — and a
	// volume that reaches 100% cannot recover in place, because freeing rows
	// itself needs space to commit. These make retention react to size.
	DiskElevatedPct int // SPANBARN_RETENTION_DISK_ELEVATED_PCT (default 75)
	DiskCriticalPct int // SPANBARN_RETENTION_DISK_CRITICAL_PCT (default 90)
	// DiskTargetPct is the volume-used level the emergency loop evicts back
	// down to once the critical watermark is crossed. Shortened windows are a
	// multiplier on a duration; this is what actually bounds the database by
	// size — evict oldest raw telemetry until the volume fits.
	DiskTargetPct int // SPANBARN_RETENTION_DISK_TARGET_PCT (default 70)
	// BallastMB is reserved disk space held purely so it can be surrendered.
	// A volume at 100% cannot delete its way out, because committing a DELETE
	// is itself a write; releasing this file is a metadata operation that
	// always succeeds and buys the room to recover. 0 disables the reserve.
	BallastMB int // SPANBARN_DB_BALLAST_MB (default 256)
}

// OIDCConfig groups the IamBarn OIDC integration settings. When Issuer,
// ClientID, ClientSecret and RedirectURL are all set, OIDC login is offered
// alongside local auth.
type OIDCConfig struct {
	Issuer               string   // SPANBARN_OIDC_ISSUER
	ClientID             string   // SPANBARN_OIDC_CLIENT_ID
	ClientSecret         string   // SPANBARN_OIDC_CLIENT_SECRET
	RedirectURL          string   // SPANBARN_OIDC_REDIRECT_URL
	OrganizationID       string   // SPANBARN_OIDC_ORGANIZATION_ID — unset refuses every OIDC sign-in
	ExtraOrganizationIDs string   // SPANBARN_OIDC_EXTRA_ORGANIZATION_IDS — more organization ids, comma separated (the e2e organization)
	ResourceAudiences    []string // SPANBARN_OIDC_RESOURCE_AUDIENCES — CSV of audiences accepted on IamBarn access tokens (sb CLI)
	CLIClientID          string   // SPANBARN_OIDC_CLI_CLIENT_ID — public IamBarn client the sb device-code flow uses
	// PostLogoutRedirectURI is where IamBarn sends the browser back after an
	// RP-initiated /oauth2/end-session logout. It must be registered on the
	// client's post-logout allowlist. SPANBARN_OIDC_POST_LOGOUT_REDIRECT_URI;
	// defaults to the RedirectURL origin + /api/v1/oidc/logout-complete.
	PostLogoutRedirectURI string
	// RefreshGraceSeconds bounds how long an OIDC session keeps being served
	// with a stale access token while the IdP refresh fails TRANSIENTLY
	// (network error / 5xx). invalid_grant never gets grace — it kills the
	// session immediately. SPANBARN_OIDC_REFRESH_GRACE_SECONDS, default 3600.
	RefreshGraceSeconds int
}

// AllowedOrganizations is the comma separated list of organizations that may
// sign in: the owner's organization plus the extra ones. Empty when neither is set.
func (o OIDCConfig) AllowedOrganizations() string {
	var ids []string
	for _, v := range []string{o.OrganizationID, o.ExtraOrganizationIDs} {
		if v = strings.TrimSpace(v); v != "" {
			ids = append(ids, v)
		}
	}
	return strings.Join(ids, ",")
}

// SelfConfig groups self-instrumentation (SpanBarn reporting to itself/BugBarn).
type SelfConfig struct {
	Endpoint           string // SPANBARN_SELF_ENDPOINT
	APIKey             string // SPANBARN_SELF_API_KEY
	MetricsIntervalSec int    // SPANBARN_SELF_METRICS_INTERVAL_SECONDS — self-metrics export cadence (default 30)
	MetricsDisabled    bool   // SPANBARN_SELF_METRICS_DISABLED — disable self-metrics export
}

// BugBarnConfig groups error self-reporting to BugBarn.
type BugBarnConfig struct {
	Endpoint string // SPANBARN_BUGBARN_ENDPOINT
	APIKey   string // SPANBARN_BUGBARN_API_KEY
}

// FunnelBarnConfig groups analytics self-reporting to FunnelBarn.
type FunnelBarnConfig struct {
	Endpoint string // SPANBARN_FUNNELBARN_ENDPOINT
	APIKey   string // SPANBARN_FUNNELBARN_API_KEY
	Project  string // SPANBARN_FUNNELBARN_PROJECT
}

// BrandTraceConfig groups the public site key of the BrandTrace page tracker.
// The key is public (allow-listed per origin); an empty key leaves the tracker
// off.
type BrandTraceConfig struct {
	SiteKey string // SPANBARN_BRANDTRACE_SITE_KEY
	SDKURL  string // SPANBARN_BRANDTRACE_SDK_URL
}

// DefaultBrandTraceSDKURL is where the hosted BrandTrace SDK is served.
const DefaultBrandTraceSDKURL = "https://brandtrace.net/sdk.js"

// TraceBufferConfig groups the in-memory tail-sampling trace buffer and the
// spans_staging table the redis worker can append to ahead of it.
type TraceBufferConfig struct {
	// WindowSeconds is how long a trace's spans buffer in spans_staging before
	// the flusher treats the trace as complete.
	WindowSeconds int // SPANBARN_TRACE_BUFFER_WINDOW_SECONDS (default 90)
	// MaxSpans caps how many spans the buffer holds across all in-flight
	// traces. Above it the buffer sheds traces sampling was going to discard
	// anyway; a deployment whose span rate outgrows the default needs this
	// raised rather than silently losing telemetry. 0 disables the cap
	// (unbounded memory, dev only).
	MaxSpans int // SPANBARN_TRACE_BUFFER_MAX_SPANS (default 50000)
	// TTLSeconds is how long the buffer holds a trace before making its
	// sampling decision. Longer catches later error spans; shorter holds fewer
	// spans for the same ingest rate.
	TTLSeconds int // SPANBARN_TRACE_BUFFER_TTL_SECONDS (default 600)
	// RootGraceSeconds is how long after its root span arrives a trace is
	// decided. Only traces whose root never arrives wait the TTL. 0 makes every
	// trace wait the TTL.
	RootGraceSeconds int // SPANBARN_TRACE_BUFFER_ROOT_GRACE_SECONDS (default 30)
	// MinPerHour is how many traces per (project, root op) per hour the buffer
	// keeps regardless of the sample ratio; 0 disables.
	MinPerHour int // SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR (default 1)
	// StagingEnabled makes the redis worker append consumed spans to
	// spans_staging (cheap) while a background flusher does accumulation,
	// classification and indexed storage per complete trace off the hot path.
	StagingEnabled bool // SPANBARN_SPAN_STAGING_ENABLED (default false)
	// StagingMaxAgeSeconds is the hard backstop: spans_staging rows older than
	// this are dropped unconditionally so the table cannot grow without bound.
	StagingMaxAgeSeconds int // SPANBARN_STAGING_MAX_AGE_SECONDS (default 900)
}

// SQLiteConfig groups the page cache and mmap sizes of the SQLite connections.
// Defaults match internal/engine.DefaultWriterCacheMB and its siblings, kept as
// literals because config has no dependency on internal/repository.
type SQLiteConfig struct {
	CacheMB   int // SPANBARN_SQLITE_CACHE_MB — writer connection page cache in MiB (default 256, the historical production tuning); shrink for memory-constrained pods
	MmapMB    int // SPANBARN_SQLITE_MMAP_MB — writer connection mmap window in MiB (default 2048, 0 = no mmap)
	ROCacheMB int // SPANBARN_SQLITE_RO_CACHE_MB — read-only connection page cache in MiB (default 32)
	ROMmapMB  int // SPANBARN_SQLITE_RO_MMAP_MB — read-only connection mmap window in MiB (default 1024, 0 = no mmap)
}

// SpanRollupConfig groups the span_rollups projection switches and caps.
type SpanRollupConfig struct {
	// Enabled turns the projection on: the accumulator folds every span into
	// 5-minute rows and the span rollup compactor builds the hourly and daily
	// tiers. Off stops both writers.
	Enabled bool // SPANBARN_SPAN_ROLLUPS (default 1)
	// MaxNames is the span names per (project, service) per hour before the
	// rest fold into ~other.
	MaxNames int // SPANBARN_SPAN_ROLLUP_MAX_NAMES (default 300)
	// MaxServices is the services per project per hour before the rest fold
	// into ~other.
	MaxServices int // SPANBARN_SPAN_ROLLUP_MAX_SERVICES (default 200)
	// EdgeMaxTargets is the call targets per (project, source service) per hour
	// in span_edges before the rest fold into ~other.
	EdgeMaxTargets int // SPANBARN_SPAN_EDGE_MAX_TARGETS (default 200)
	// HTTPStatus splits root span rows by response code; off writes 0.
	HTTPStatus bool // SPANBARN_SPAN_ROLLUP_HTTP_STATUS (default 1)
	// Reads serves dashboard cards and trace groups from span_rollups where
	// they cover the range; off, 0, false or no reads raw spans.
	Reads bool // SPANBARN_SPAN_ROLLUP_READS (default 1)
}

// QueueConfig groups the write queue Redis (separate from the cache Redis) and
// the stall alert thresholds.
type QueueConfig struct {
	URL                  string // SPANBARN_REDIS_QUEUE_URL
	StallMS              int    // SPANBARN_QUEUE_STALL_MS — a queue round trip slower than this within an hour files one ERROR (default 5000)
	StallTimeoutsPerHour int    // SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR — more queue timeouts than this within an hour files one ERROR (default 10)
}

// RateLimitConfig groups the per-minute request limits.
type RateLimitConfig struct {
	LoginPerMinute  int // SPANBARN_LOGIN_RATE_PER_MINUTE (default 10)
	IngestPerMinute int // SPANBARN_INGEST_RATE_PER_MINUTE (default 1000)
	APIPerMinute    int // SPANBARN_API_RATE_PER_MINUTE (default 300)
}
