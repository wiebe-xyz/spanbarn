package config

import (
	"net/url"
	"os"
)

// The loaders below read one group each. Defaults live here and nowhere else.

func loadRetention() RetentionConfig {
	r := RetentionConfig{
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
	}
	r.loadRollupTiers()
	r.loadDisk()
	return r
}

// loadRollupTiers reads the metric and span rollup tier windows and the
// compactor pacing.
func (r *RetentionConfig) loadRollupTiers() {
	r.RollupDays = getenvInt("SPANBARN_METRIC_ROLLUP_RETENTION_DAYS", 2)
	r.RollupHourlyDays = getenvInt("SPANBARN_METRIC_ROLLUP_HOURLY_DAYS", 30)
	r.RollupDailyDays = getenvInt("SPANBARN_METRIC_ROLLUP_DAILY_DAYS", 365)
	r.RollupWeeklyDays = getenvInt("SPANBARN_METRIC_ROLLUP_WEEKLY_DAYS", 730)
	r.RollupMonthlyDays = getenvInt("SPANBARN_METRIC_ROLLUP_MONTHLY_DAYS", 0)
	r.CompactBucketsPerPass = getenvInt("SPANBARN_ROLLUP_COMPACT_BUCKETS_PER_PASS", 12)
	r.SpanRollup5mHours = getenvInt("SPANBARN_SPAN_ROLLUP_5M_HOURS", 72)
	r.SpanRollupHourlyDays = getenvInt("SPANBARN_SPAN_ROLLUP_HOURLY_DAYS", 30)
	r.SpanRollupDailyDays = getenvInt("SPANBARN_SPAN_ROLLUP_DAILY_DAYS", 400)
	// getenvBool, not getenvInt: getenvInt only accepts values > 0, so it
	// reads "0" as unset and hands back the default. A switch whose off
	// position is silently ignored is worse than no switch, and this one
	// was found the only way such a thing ever is — on production, with
	// the env var set to 0 and compaction still running.
	r.CompactEnabled = getenvBool("SPANBARN_ROLLUP_COMPACT_ENABLED", true)
}

// loadDisk reads the volume watermarks and the ballast reserve.
func (r *RetentionConfig) loadDisk() {
	r.DiskElevatedPct = getenvInt("SPANBARN_RETENTION_DISK_ELEVATED_PCT", 75)
	r.DiskCriticalPct = getenvInt("SPANBARN_RETENTION_DISK_CRITICAL_PCT", 90)
	r.DiskTargetPct = getenvInt("SPANBARN_RETENTION_DISK_TARGET_PCT", 70)
	r.BallastMB = getenvIntAllowZero("SPANBARN_DB_BALLAST_MB", 256)
}

func loadOIDC() OIDCConfig {
	o := OIDCConfig{
		Issuer:                os.Getenv("SPANBARN_OIDC_ISSUER"),
		ClientID:              os.Getenv("SPANBARN_OIDC_CLIENT_ID"),
		ClientSecret:          os.Getenv("SPANBARN_OIDC_CLIENT_SECRET"),
		RedirectURL:           os.Getenv("SPANBARN_OIDC_REDIRECT_URL"),
		OrganizationID:        os.Getenv("SPANBARN_OIDC_ORGANIZATION_ID"),
		ExtraOrganizationIDs:  getenvList("SPANBARN_OIDC_EXTRA_ORGANIZATION_IDS"),
		ResourceAudiences:     getenvList("SPANBARN_OIDC_RESOURCE_AUDIENCES"),
		CLIClientID:           os.Getenv("SPANBARN_OIDC_CLI_CLIENT_ID"),
		PostLogoutRedirectURI: os.Getenv("SPANBARN_OIDC_POST_LOGOUT_REDIRECT_URI"),
		RefreshGraceSeconds:   getenvInt("SPANBARN_OIDC_REFRESH_GRACE_SECONDS", 3600),
	}
	if o.PostLogoutRedirectURI == "" {
		o.PostLogoutRedirectURI = defaultPostLogoutRedirect(o.RedirectURL)
	}
	return o
}

// defaultPostLogoutRedirect is this app's own logout-complete landing (which
// clears the local session) on the same origin as the OIDC callback, so
// RP-initiated logout works with zero extra config and no hard-coded host. It
// is empty when there is no usable redirect URL.
func defaultPostLogoutRedirect(redirectURL string) string {
	if redirectURL == "" {
		return ""
	}
	u, err := url.Parse(redirectURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/api/v1/oidc/logout-complete"
}

func loadSelf() SelfConfig {
	return SelfConfig{
		Endpoint:           os.Getenv("SPANBARN_SELF_ENDPOINT"),
		APIKey:             os.Getenv("SPANBARN_SELF_API_KEY"),
		MetricsIntervalSec: getenvInt("SPANBARN_SELF_METRICS_INTERVAL_SECONDS", 30),
		MetricsDisabled:    getenvBool("SPANBARN_SELF_METRICS_DISABLED", false),
	}
}

func loadBugBarn() BugBarnConfig {
	return BugBarnConfig{
		Endpoint: os.Getenv("SPANBARN_BUGBARN_ENDPOINT"),
		APIKey:   os.Getenv("SPANBARN_BUGBARN_API_KEY"),
	}
}

func loadFunnelBarn() FunnelBarnConfig {
	return FunnelBarnConfig{
		Endpoint: os.Getenv("SPANBARN_FUNNELBARN_ENDPOINT"),
		APIKey:   os.Getenv("SPANBARN_FUNNELBARN_API_KEY"),
		Project:  getenv("SPANBARN_FUNNELBARN_PROJECT", "spanbarn"),
	}
}

func loadBrandTrace() BrandTraceConfig {
	return BrandTraceConfig{
		SiteKey: os.Getenv("SPANBARN_BRANDTRACE_SITE_KEY"),
		SDKURL:  getenv("SPANBARN_BRANDTRACE_SDK_URL", DefaultBrandTraceSDKURL),
	}
}

func loadTraceBuffer() TraceBufferConfig {
	return TraceBufferConfig{
		WindowSeconds:        getenvInt("SPANBARN_TRACE_BUFFER_WINDOW_SECONDS", 90),
		MaxSpans:             getenvIntAllowZero("SPANBARN_TRACE_BUFFER_MAX_SPANS", 50000),
		MaxTraceSpans:        getenvIntAllowZero("SPANBARN_TRACE_BUFFER_MAX_TRACE_SPANS", 5000),
		TTLSeconds:           getenvInt("SPANBARN_TRACE_BUFFER_TTL_SECONDS", 600),
		RootGraceSeconds:     getenvIntAllowZero("SPANBARN_TRACE_BUFFER_ROOT_GRACE_SECONDS", 30),
		MinPerHour:           getenvIntAllowZero("SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR", 1),
		StagingEnabled:       getenvBool("SPANBARN_SPAN_STAGING_ENABLED", false),
		StagingMaxAgeSeconds: getenvInt("SPANBARN_STAGING_MAX_AGE_SECONDS", 900),
		SpanAttrIndex:        os.Getenv("SPANBARN_SPAN_ATTR_INDEX"),
	}
}

func loadSQLite() SQLiteConfig {
	return SQLiteConfig{
		CacheMB:   getenvInt("SPANBARN_SQLITE_CACHE_MB", 256),
		MmapMB:    getenvIntAllowZero("SPANBARN_SQLITE_MMAP_MB", 2048),
		ROCacheMB: getenvInt("SPANBARN_SQLITE_RO_CACHE_MB", 32),
		ROMmapMB:  getenvIntAllowZero("SPANBARN_SQLITE_RO_MMAP_MB", 1024),
	}
}

func loadSpanRollup() SpanRollupConfig {
	return SpanRollupConfig{
		Enabled:        getenvBool("SPANBARN_SPAN_ROLLUPS", true),
		MaxNames:       getenvInt("SPANBARN_SPAN_ROLLUP_MAX_NAMES", 300),
		MaxServices:    getenvInt("SPANBARN_SPAN_ROLLUP_MAX_SERVICES", 200),
		EdgeMaxTargets: getenvInt("SPANBARN_SPAN_EDGE_MAX_TARGETS", 200),
		HTTPStatus:     getenvBool("SPANBARN_SPAN_ROLLUP_HTTP_STATUS", true),
		Reads:          getenvBool("SPANBARN_SPAN_ROLLUP_READS", true),
	}
}

func loadQueue() QueueConfig {
	return QueueConfig{
		URL:                  os.Getenv("SPANBARN_REDIS_QUEUE_URL"),
		StallMS:              getenvInt("SPANBARN_QUEUE_STALL_MS", 30000),
		StallTimeoutsPerHour: getenvInt("SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR", 10),
	}
}

func loadRateLimit() RateLimitConfig {
	return RateLimitConfig{
		LoginPerMinute:  getenvInt("SPANBARN_LOGIN_RATE_PER_MINUTE", 10),
		IngestPerMinute: getenvInt("SPANBARN_INGEST_RATE_PER_MINUTE", 1000),
		APIPerMinute:    getenvInt("SPANBARN_API_RATE_PER_MINUTE", 300),
	}
}

// loadServer reads what names the process: listeners, mode, environment and
// the proxy trust that follows from the environment.
func loadServer() ServerConfig {
	s := ServerConfig{
		Addr:           getenv("SPANBARN_ADDR", ":8080"),
		PublicURL:      os.Getenv("SPANBARN_PUBLIC_URL"),
		GRPCAddr:       getenv("SPANBARN_GRPC_ADDR", ":4317"),
		PprofAddr:      os.Getenv("SPANBARN_PPROF_ADDR"),
		Mode:           getenv("SPANBARN_MODE", "standalone"),
		WriterURL:      os.Getenv("SPANBARN_WRITER_URL"),
		Environment:    getenv("SPANBARN_ENVIRONMENT", "development"),
		AllowedOrigins: getenvList("SPANBARN_ALLOWED_ORIGINS"),
		TrustedProxies: getenvList("SPANBARN_TRUSTED_PROXIES"),
	}
	// Trust proxy headers for client-IP determination by default in every named
	// deployment (which always sits behind Caddy/Nginx), but not in dev where the
	// app is reached directly and headers would be client-spoofable. Explicit
	// SPANBARN_TRUST_PROXY overrides either way.
	s.TrustProxy = getenvBool("SPANBARN_TRUST_PROXY", !s.IsDevEnvironment())
	return s
}

// loadStorage reads where data lives and how it is shed or compacted.
func loadStorage() StorageConfig {
	return StorageConfig{
		DBPath:                   getenv("SPANBARN_DB_PATH", ".data/spanbarn.db"),
		SpoolDir:                 getenv("SPANBARN_SPOOL_DIR", ".data/spool"),
		MaxBodyBytes:             getenvInt64("SPANBARN_MAX_BODY_BYTES", DefaultMaxBodyBytes),
		MaxSpoolBytes:            getenvInt64("SPANBARN_MAX_SPOOL_BYTES", 0),
		IngestRejectDiskPct:      getenvIntAllowZero("SPANBARN_INGEST_REJECT_DISK_PCT", 95),
		SpanLedgerRecheckMinutes: getenvIntAllowZero("SPANBARN_SPAN_LEDGER_RECHECK_MINUTES", 15),
		Shards:                   getenvBool("SPANBARN_SHARDS", false),
		CompactMainOnStart:       getenvBool("SPANBARN_COMPACT_MAIN_ON_START", false),
		CompactMainMaxLiveMB:     getenvInt("SPANBARN_COMPACT_MAIN_MAX_LIVE_MB", 1024),
	}
}

// loadAuth reads the credentials and session settings.
func loadAuth() AuthConfig {
	return AuthConfig{
		APIKey:       os.Getenv("SPANBARN_API_KEY"),
		APIKeySHA256: os.Getenv("SPANBARN_API_KEY_SHA256"),
		// SPANBARN_SEED_KEYS: JSON array of projects + API key hashes to
		// register on boot. Hashes, not keys: see internal/seed.
		SeedKeys:            os.Getenv("SPANBARN_SEED_KEYS"),
		AdminUsername:       os.Getenv("SPANBARN_ADMIN_USERNAME"),
		AdminPassword:       os.Getenv("SPANBARN_ADMIN_PASSWORD"),
		AdminPasswordBcrypt: os.Getenv("SPANBARN_ADMIN_PASSWORD_BCRYPT"),
		SessionTTLSeconds:   getenvInt("SPANBARN_SESSION_TTL_SECONDS", 43200),
		MetricsToken:        os.Getenv("SPANBARN_METRICS_TOKEN"),
		E2EEnabled:          getenvBool("SPANBARN_E2E_ENABLED", false),
	}
}

// loadTuning reads timeouts, caches and aggregation cadence.
func loadTuning() TuningConfig {
	return TuningConfig{
		SlowThresholdMS:              getenvInt("SPANBARN_SLOW_THRESHOLD_MS", 500),
		AggregationInterval:          getenv("SPANBARN_AGGREGATION_INTERVAL", "1m"),
		MetricRepeatHeartbeatSeconds: getenvIntAllowZero("SPANBARN_METRIC_REPEAT_HEARTBEAT_SECONDS", 300),
		QueryTimeoutSeconds:          getenvInt("SPANBARN_QUERY_TIMEOUT_SECONDS", 30),
		ReadBudgetSeconds:            getenvIntAllowZero("SPANBARN_READ_BUDGET_SECONDS", 10),
		RedisURL:                     os.Getenv("SPANBARN_REDIS_URL"),
		CacheTTLSeconds:              getenvInt("SPANBARN_CACHE_TTL_SECONDS", 30),
	}
}
