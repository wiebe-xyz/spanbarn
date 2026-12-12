package config

import (
	"net/url"
	"os"
	"strconv"
	"strings"
)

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

// DefaultMaxBodyBytes is the default SPANBARN_MAX_BODY_BYTES: 4 MiB, applied to
// the wire and the decompressed size of an ingest request on both OTLP
// transports. The OTLP spec recommends 64 MiB, but a request this size holds
// about 34 MiB of live heap and allocates ~110 MiB while it is processed
// (BenchmarkOTLPIngestMemory), against a 448 MiB GOMEMLIMIT on the ingest pod.
const DefaultMaxBodyBytes = 4 << 20

// Config holds all SPANBARN_* environment variables with sensible defaults.
type Config struct {
	Addr                string
	PublicURL           string
	DBPath              string
	SpoolDir            string
	APIKey              string
	APIKeySHA256        string
	SeedKeys            string
	AdminUsername       string
	AdminPassword       string
	AdminPasswordBcrypt string
	SessionTTLSeconds   int
	MaxBodyBytes        int64
	MaxSpoolBytes       int64
	// IngestRejectDiskPct is the percentage of the database volume in use at
	// which telemetry ingest starts returning 503. Set above the retention
	// disk watermarks so retention gets a chance to reclaim first; 0 or 100
	// disables shedding.
	IngestRejectDiskPct int // SPANBARN_INGEST_REJECT_DISK_PCT
	// SpanLedgerRecheckMinutes is how long the span ledger watch waits after it
	// first sees a bucket with loss before it reads the bucket again. Only loss
	// still there at the second read is logged at error level; 0 logs at the
	// first read.
	SpanLedgerRecheckMinutes int // SPANBARN_SPAN_LEDGER_RECHECK_MINUTES (default 15)
	Retention                RetentionConfig
	// Shards writes logs, metrics and prompt records to time-shard files under
	// $SPANBARN_DB_PATH.d instead of main (specs/002-temporal-sharding). Off
	// until reads and expiry cover the shards: with it on and neither in place,
	// new rows are invisible to the dashboard and never expire.
	Shards bool // SPANBARN_SHARDS (default false)
	// CompactMainOnStart rewrites main once in auto_vacuum=INCREMENTAL mode
	// when the writer opens it, so space freed by retention goes back to the
	// volume (deploy/docs/compact-main.md). Skipped when main holds more live
	// data than CompactMainMaxLiveMB.
	CompactMainOnStart   bool // SPANBARN_COMPACT_MAIN_ON_START (default false)
	CompactMainMaxLiveMB int  // SPANBARN_COMPACT_MAIN_MAX_LIVE_MB (default 1024)
	// SpanRollups turns the span_rollups projection on: the accumulator folds
	// every span into 5-minute rows and the span rollup compactor builds the
	// hourly and daily tiers. Off stops both writers.
	SpanRollups              bool // SPANBARN_SPAN_ROLLUPS (default 1)
	SpanRollupMaxNames       int  // SPANBARN_SPAN_ROLLUP_MAX_NAMES — span names per (project, service) per hour before the rest fold into ~other (default 300)
	SpanRollupMaxServices    int  // SPANBARN_SPAN_ROLLUP_MAX_SERVICES — services per project per hour before the rest fold into ~other (default 200)
	SpanEdgeMaxTargets       int  // SPANBARN_SPAN_EDGE_MAX_TARGETS — call targets per (project, source service) per hour in span_edges before the rest fold into ~other (default 200)
	SpanRollupHTTPStatus     bool // SPANBARN_SPAN_ROLLUP_HTTP_STATUS — split root span rows by response code; off writes 0 (default 1)
	SpanRollupReads          bool // SPANBARN_SPAN_ROLLUP_READS — auto (default) reads dashboard cards and trace groups from span_rollups where they cover the range; off, 0, false or no reads raw spans
	SpanStagingEnabled       bool // SPANBARN_SPAN_STAGING_ENABLED — when true, the redis worker appends consumed spans to spans_staging (cheap) and a background flusher does accumulation+classification+indexed storage per complete trace off the hot path (default false)
	TraceBufferWindowSeconds int  // SPANBARN_TRACE_BUFFER_WINDOW_SECONDS — how long a trace's spans buffer in spans_staging before the flusher treats the trace as complete (default 90)
	StagingMaxAgeSeconds     int  // SPANBARN_STAGING_MAX_AGE_SECONDS — hard backstop: spans_staging rows older than this are dropped unconditionally so the table can never grow without bound (default 900)
	TraceBufferMinPerHour    int  // SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR — traces per (project, root op) per hour the trace buffer keeps regardless of the sample ratio (default 1, 0 disables)
	SlowThresholdMS          int
	AggregationInterval      string
	// MetricRepeatHeartbeatSeconds is how often a cumulative metric stream
	// that has not changed still writes a raw point. Repeats in between are
	// not stored (aggregation.MetricRepeatFilter). 0 stores every point.
	MetricRepeatHeartbeatSeconds int // SPANBARN_METRIC_REPEAT_HEARTBEAT_SECONDS (default 300)
	AllowedOrigins               []string
	Self                         SelfConfig
	BugBarn                      BugBarnConfig
	FunnelBarn                   FunnelBarnConfig
	BrandTrace                   BrandTraceConfig
	Environment                  string
	LoginRatePerMinute           int
	IngestRatePerMinute          int
	APIRatePerMinute             int
	MetricsToken                 string
	QueryTimeoutSeconds          int
	ReadBudgetSeconds            int // SPANBARN_READ_BUDGET_SECONDS — bound on every API GET; 0 = off
	RedisURL                     string
	RedisQueueURL                string // SPANBARN_REDIS_QUEUE_URL — write queue Redis (separate from cache)
	QueueStallMS                 int    // SPANBARN_QUEUE_STALL_MS — a queue round trip slower than this within an hour files one ERROR
	QueueStallTimeoutsPerHour    int    // SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR — more queue timeouts than this within an hour files one ERROR
	CacheTTLSeconds              int
	Mode                         string // "standalone" (default), "reader", "writer", or "ingest" (legacy)
	WriterURL                    string // URL of writer pod, used when Mode=ingest (legacy)
	OIDC                         OIDCConfig
	GRPCAddr                     string // SPANBARN_GRPC_ADDR — gRPC listener for OTLP; empty = disabled
	TrustProxy                   bool   // SPANBARN_TRUST_PROXY — trust X-Forwarded-For/X-Real-IP for client IP (rate limiting); defaults to true outside dev
	// TraceBufferMaxSpans caps how many spans the in-memory tail-sampling trace
	// buffer holds across all in-flight traces. Above it the buffer sheds
	// traces sampling was going to discard anyway; a deployment whose span rate
	// outgrows the default needs this raised rather than silently losing
	// telemetry. 0 disables the cap (unbounded memory — dev only).
	TraceBufferMaxSpans int // SPANBARN_TRACE_BUFFER_MAX_SPANS (default 50000)
	// TraceBufferTTLSeconds is how long the trace buffer holds a trace before
	// making its sampling decision. Longer catches later error spans; shorter
	// holds fewer spans for the same ingest rate.
	TraceBufferTTLSeconds int // SPANBARN_TRACE_BUFFER_TTL_SECONDS (default 600)
	// TraceBufferRootGraceSeconds is how long after its root span arrives a
	// trace is decided. Only traces whose root never arrives wait the TTL.
	// 0 makes every trace wait the TTL.
	TraceBufferRootGraceSeconds int // SPANBARN_TRACE_BUFFER_ROOT_GRACE_SECONDS (default 30)
	// E2EEnabled explicitly opens the /api/v1/e2e/session endpoint (Playwright
	// login bypass). Default false; production additionally hard-blocks it
	// regardless of this flag. SPANBARN_E2E_ENABLED.
	E2EEnabled bool
	// TrustedProxies lists CIDRs (or bare IPs) whose X-Forwarded-Proto header
	// is honoured when deciding whether the original request used HTTPS
	// (Secure cookie flag + HSTS). When unset outside dev, requests are
	// assumed HTTPS-terminated upstream (Secure defaults to on).
	// SPANBARN_TRUSTED_PROXIES, comma-separated.
	TrustedProxies  []string
	SQLiteCacheMB   int // SPANBARN_SQLITE_CACHE_MB — writer connection page cache size in MiB (default 256, matches historical production tuning); shrink for memory-constrained pods
	SQLiteMmapMB    int // SPANBARN_SQLITE_MMAP_MB — writer connection mmap window in MiB (default 2048, 0 = no mmap)
	SQLiteROCacheMB int // SPANBARN_SQLITE_RO_CACHE_MB — read-only connection page cache size in MiB (default 32)
	SQLiteROMmapMB  int // SPANBARN_SQLITE_RO_MMAP_MB — read-only connection mmap window in MiB (default 1024, 0 = no mmap)
}

// Load reads configuration from SPANBARN_* environment variables with defaults.
func Load() Config {
	cfg := Config{
		Addr:         getenv("SPANBARN_ADDR", ":8080"),
		PublicURL:    os.Getenv("SPANBARN_PUBLIC_URL"),
		DBPath:       getenv("SPANBARN_DB_PATH", ".data/spanbarn.db"),
		SpoolDir:     getenv("SPANBARN_SPOOL_DIR", ".data/spool"),
		APIKey:       os.Getenv("SPANBARN_API_KEY"),
		APIKeySHA256: os.Getenv("SPANBARN_API_KEY_SHA256"),
		// SPANBARN_SEED_KEYS: JSON array of projects + API key hashes to
		// register on boot. Hashes, not keys — see internal/seed.
		SeedKeys:                 os.Getenv("SPANBARN_SEED_KEYS"),
		AdminUsername:            os.Getenv("SPANBARN_ADMIN_USERNAME"),
		AdminPassword:            os.Getenv("SPANBARN_ADMIN_PASSWORD"),
		AdminPasswordBcrypt:      os.Getenv("SPANBARN_ADMIN_PASSWORD_BCRYPT"),
		SessionTTLSeconds:        getenvInt("SPANBARN_SESSION_TTL_SECONDS", 43200),
		MaxBodyBytes:             getenvInt64("SPANBARN_MAX_BODY_BYTES", DefaultMaxBodyBytes),
		MaxSpoolBytes:            getenvInt64("SPANBARN_MAX_SPOOL_BYTES", 0),
		IngestRejectDiskPct:      getenvIntAllowZero("SPANBARN_INGEST_REJECT_DISK_PCT", 95),
		SpanLedgerRecheckMinutes: getenvIntAllowZero("SPANBARN_SPAN_LEDGER_RECHECK_MINUTES", 15),
		Retention: RetentionConfig{
			FullHours:          getenvInt("SPANBARN_RETENTION_FULL_HOURS", 0),
			AggregatedDays:     getenvInt("SPANBARN_RETENTION_AGGREGATED_DAYS", 30),
			ErrorDays:          getenvInt("SPANBARN_RETENTION_ERROR_DAYS", 90),
			ErrorExemplarDays:  getenvInt("SPANBARN_RETENTION_ERROR_EXEMPLAR_DAYS", 30),
			SlowSampleTraces:   getenvInt("SPANBARN_RETENTION_SLOW_SAMPLE_TRACES", 10),
			InterestingHours:   getenvInt("SPANBARN_RETENTION_INTERESTING_HOURS", 48),
			BoringMinutes:      getenvInt("SPANBARN_BORING_RETENTION_MINUTES", 30),
			MetricsDays:        getenvInt("SPANBARN_METRICS_RETENTION_DAYS", 7),
			LogHours:           getenvInt("SPANBARN_LOG_RETENTION_HOURS", 24),
			ErrorLogDays:       getenvInt("SPANBARN_ERROR_LOG_RETENTION_DAYS", 30),
			PromptDays:         getenvInt("SPANBARN_PROMPT_RETENTION_DAYS", 30),
			DeleteBatchYieldMS: getenvInt("SPANBARN_RETENTION_DELETE_BATCH_YIELD_MS", 200),
			DiskElevatedPct:    getenvInt("SPANBARN_RETENTION_DISK_ELEVATED_PCT", 75),
			DiskCriticalPct:    getenvInt("SPANBARN_RETENTION_DISK_CRITICAL_PCT", 90),
			DiskTargetPct:      getenvInt("SPANBARN_RETENTION_DISK_TARGET_PCT", 70),
			BallastMB:          getenvIntAllowZero("SPANBARN_DB_BALLAST_MB", 256),

			RollupDays:            getenvInt("SPANBARN_METRIC_ROLLUP_RETENTION_DAYS", 2),
			RollupHourlyDays:      getenvInt("SPANBARN_METRIC_ROLLUP_HOURLY_DAYS", 30),
			RollupDailyDays:       getenvInt("SPANBARN_METRIC_ROLLUP_DAILY_DAYS", 365),
			RollupWeeklyDays:      getenvInt("SPANBARN_METRIC_ROLLUP_WEEKLY_DAYS", 730),
			RollupMonthlyDays:     getenvInt("SPANBARN_METRIC_ROLLUP_MONTHLY_DAYS", 0),
			CompactBucketsPerPass: getenvInt("SPANBARN_ROLLUP_COMPACT_BUCKETS_PER_PASS", 12),
			SpanRollup5mHours:     getenvInt("SPANBARN_SPAN_ROLLUP_5M_HOURS", 72),
			SpanRollupHourlyDays:  getenvInt("SPANBARN_SPAN_ROLLUP_HOURLY_DAYS", 30),
			SpanRollupDailyDays:   getenvInt("SPANBARN_SPAN_ROLLUP_DAILY_DAYS", 400),
			// getenvBool, not getenvInt: getenvInt only accepts values > 0, so it
			// reads "0" as unset and hands back the default. A switch whose off
			// position is silently ignored is worse than no switch, and this one
			// was found the only way such a thing ever is — on production, with
			// the env var set to 0 and compaction still running.
			CompactEnabled: getenvBool("SPANBARN_ROLLUP_COMPACT_ENABLED", true),
		},
		Shards:                       getenvBool("SPANBARN_SHARDS", false),
		CompactMainOnStart:           getenvBool("SPANBARN_COMPACT_MAIN_ON_START", false),
		CompactMainMaxLiveMB:         getenvInt("SPANBARN_COMPACT_MAIN_MAX_LIVE_MB", 1024),
		SpanStagingEnabled:           getenvInt("SPANBARN_SPAN_STAGING_ENABLED", 0) != 0,
		SpanRollups:                  getenvBool("SPANBARN_SPAN_ROLLUPS", true),
		SpanRollupMaxNames:           getenvInt("SPANBARN_SPAN_ROLLUP_MAX_NAMES", 300),
		SpanRollupMaxServices:        getenvInt("SPANBARN_SPAN_ROLLUP_MAX_SERVICES", 200),
		SpanEdgeMaxTargets:           getenvInt("SPANBARN_SPAN_EDGE_MAX_TARGETS", 200),
		SpanRollupHTTPStatus:         getenvBool("SPANBARN_SPAN_ROLLUP_HTTP_STATUS", true),
		SpanRollupReads:              getenvBool("SPANBARN_SPAN_ROLLUP_READS", true),
		TraceBufferWindowSeconds:     getenvInt("SPANBARN_TRACE_BUFFER_WINDOW_SECONDS", 90),
		TraceBufferMaxSpans:          getenvIntAllowZero("SPANBARN_TRACE_BUFFER_MAX_SPANS", 50000),
		TraceBufferTTLSeconds:        getenvInt("SPANBARN_TRACE_BUFFER_TTL_SECONDS", 600),
		TraceBufferRootGraceSeconds:  getenvIntAllowZero("SPANBARN_TRACE_BUFFER_ROOT_GRACE_SECONDS", 30),
		StagingMaxAgeSeconds:         getenvInt("SPANBARN_STAGING_MAX_AGE_SECONDS", 900),
		TraceBufferMinPerHour:        getenvIntAllowZero("SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR", 1),
		SlowThresholdMS:              getenvInt("SPANBARN_SLOW_THRESHOLD_MS", 500),
		AggregationInterval:          getenv("SPANBARN_AGGREGATION_INTERVAL", "1m"),
		MetricRepeatHeartbeatSeconds: getenvIntAllowZero("SPANBARN_METRIC_REPEAT_HEARTBEAT_SECONDS", 300),
		Self: SelfConfig{
			Endpoint:           os.Getenv("SPANBARN_SELF_ENDPOINT"),
			APIKey:             os.Getenv("SPANBARN_SELF_API_KEY"),
			MetricsIntervalSec: getenvInt("SPANBARN_SELF_METRICS_INTERVAL_SECONDS", 30),
			MetricsDisabled:    getenvInt("SPANBARN_SELF_METRICS_DISABLED", 0) != 0,
		},
		BugBarn: BugBarnConfig{
			Endpoint: os.Getenv("SPANBARN_BUGBARN_ENDPOINT"),
			APIKey:   os.Getenv("SPANBARN_BUGBARN_API_KEY"),
		},
		FunnelBarn: FunnelBarnConfig{
			Endpoint: os.Getenv("SPANBARN_FUNNELBARN_ENDPOINT"),
			APIKey:   os.Getenv("SPANBARN_FUNNELBARN_API_KEY"),
			Project:  getenv("SPANBARN_FUNNELBARN_PROJECT", "spanbarn"),
		},
		BrandTrace: BrandTraceConfig{
			SiteKey: os.Getenv("SPANBARN_BRANDTRACE_SITE_KEY"),
			SDKURL:  getenv("SPANBARN_BRANDTRACE_SDK_URL", DefaultBrandTraceSDKURL),
		},
		Environment:               getenv("SPANBARN_ENVIRONMENT", "development"),
		LoginRatePerMinute:        getenvInt("SPANBARN_LOGIN_RATE_PER_MINUTE", 10),
		IngestRatePerMinute:       getenvInt("SPANBARN_INGEST_RATE_PER_MINUTE", 1000),
		APIRatePerMinute:          getenvInt("SPANBARN_API_RATE_PER_MINUTE", 300),
		MetricsToken:              os.Getenv("SPANBARN_METRICS_TOKEN"),
		QueryTimeoutSeconds:       getenvInt("SPANBARN_QUERY_TIMEOUT_SECONDS", 30),
		ReadBudgetSeconds:         getenvIntAllowZero("SPANBARN_READ_BUDGET_SECONDS", 10),
		RedisURL:                  os.Getenv("SPANBARN_REDIS_URL"),
		RedisQueueURL:             os.Getenv("SPANBARN_REDIS_QUEUE_URL"),
		QueueStallMS:              getenvInt("SPANBARN_QUEUE_STALL_MS", 5000),
		QueueStallTimeoutsPerHour: getenvInt("SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR", 10),
		CacheTTLSeconds:           getenvInt("SPANBARN_CACHE_TTL_SECONDS", 30),
		Mode:                      getenv("SPANBARN_MODE", "standalone"),
		WriterURL:                 os.Getenv("SPANBARN_WRITER_URL"),
		OIDC: OIDCConfig{
			Issuer:                os.Getenv("SPANBARN_OIDC_ISSUER"),
			ClientID:              os.Getenv("SPANBARN_OIDC_CLIENT_ID"),
			ClientSecret:          os.Getenv("SPANBARN_OIDC_CLIENT_SECRET"),
			RedirectURL:           os.Getenv("SPANBARN_OIDC_REDIRECT_URL"),
			OrganizationID:        os.Getenv("SPANBARN_OIDC_ORGANIZATION_ID"),
			ExtraOrganizationIDs:  os.Getenv("SPANBARN_OIDC_EXTRA_ORGANIZATION_IDS"),
			CLIClientID:           os.Getenv("SPANBARN_OIDC_CLI_CLIENT_ID"),
			PostLogoutRedirectURI: os.Getenv("SPANBARN_OIDC_POST_LOGOUT_REDIRECT_URI"),
			RefreshGraceSeconds:   getenvInt("SPANBARN_OIDC_REFRESH_GRACE_SECONDS", 3600),
		},
		GRPCAddr:   getenv("SPANBARN_GRPC_ADDR", ":4317"),
		E2EEnabled: getenvBool("SPANBARN_E2E_ENABLED", false),
		// Defaults match internal/engine.DefaultWriterCacheMB etc — kept as
		// literals here rather than importing internal/repository, which config
		// otherwise has zero dependencies on.
		SQLiteCacheMB:   getenvInt("SPANBARN_SQLITE_CACHE_MB", 256),
		SQLiteMmapMB:    getenvIntAllowZero("SPANBARN_SQLITE_MMAP_MB", 2048),
		SQLiteROCacheMB: getenvInt("SPANBARN_SQLITE_RO_CACHE_MB", 32),
		SQLiteROMmapMB:  getenvIntAllowZero("SPANBARN_SQLITE_RO_MMAP_MB", 1024),
	}

	if raw := os.Getenv("SPANBARN_TRUSTED_PROXIES"); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				cfg.TrustedProxies = append(cfg.TrustedProxies, trimmed)
			}
		}
	}

	if raw := os.Getenv("SPANBARN_ALLOWED_ORIGINS"); raw != "" {
		for _, o := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(o); trimmed != "" {
				cfg.AllowedOrigins = append(cfg.AllowedOrigins, trimmed)
			}
		}
	}

	if raw := os.Getenv("SPANBARN_OIDC_RESOURCE_AUDIENCES"); raw != "" {
		for _, a := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(a); trimmed != "" {
				cfg.OIDC.ResourceAudiences = append(cfg.OIDC.ResourceAudiences, trimmed)
			}
		}
	}

	// Trust proxy headers for client-IP determination by default in every named
	// deployment (which always sits behind Caddy/Nginx), but not in dev where the
	// app is reached directly and headers would be client-spoofable. Explicit
	// SPANBARN_TRUST_PROXY overrides either way.
	cfg.TrustProxy = getenvBool("SPANBARN_TRUST_PROXY", !cfg.IsDevEnvironment())

	// Default the post-logout redirect to this app's own logout-complete
	// landing (which clears the local session) on the same origin as the OIDC
	// callback, so RP-initiated logout works with zero extra config and no
	// hard-coded host.
	if cfg.OIDC.PostLogoutRedirectURI == "" && cfg.OIDC.RedirectURL != "" {
		if u, err := url.Parse(cfg.OIDC.RedirectURL); err == nil && u.Scheme != "" && u.Host != "" {
			cfg.OIDC.PostLogoutRedirectURI = u.Scheme + "://" + u.Host + "/api/v1/oidc/logout-complete"
		}
	}

	return cfg
}

// IsDevEnvironment reports whether the configured environment is a local/dev
// one where relaxed security defaults (e.g. an empty session secret) are
// tolerated. Every named deployment environment (testing, staging, production)
// is treated as non-dev.
func (c Config) IsDevEnvironment() bool {
	switch strings.ToLower(strings.TrimSpace(c.Environment)) {
	case "", "development", "dev", "local":
		return true
	default:
		return false
	}
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	if raw := os.Getenv(key); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

func getenvInt64(key string, fallback int64) int64 {
	if raw := os.Getenv(key); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

func getenvBool(key string, fallback bool) bool {
	if raw := os.Getenv(key); raw != "" {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return fallback
}

// getenvIntAllowZero is getenvInt for settings where 0 is a meaningful value
// (usually "off"). Negative and unparsable values fall back.
func getenvIntAllowZero(key string, fallback int) int {
	if raw := os.Getenv(key); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			return parsed
		}
	}
	return fallback
}
