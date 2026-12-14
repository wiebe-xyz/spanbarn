package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// clearSpanbarnEnv blanks every SPANBARN_* variable for the test. The getters
// read an empty value as unset, so the defaults apply whatever the host sets.
func clearSpanbarnEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		if key, _, _ := strings.Cut(kv, "="); strings.HasPrefix(key, "SPANBARN_") {
			t.Setenv(key, "")
		}
	}
}

// TestLoadDefaultsPinned compares the whole default Config with a literal that
// is written out by hand, so a default that moves or a field that lands in the
// wrong group fails here. It is the contract the per-group loaders keep.
func TestLoadDefaultsPinned(t *testing.T) {
	clearSpanbarnEnv(t)
	want := Config{
		Addr:                         ":8080",
		DBPath:                       ".data/spanbarn.db",
		SpoolDir:                     ".data/spool",
		SessionTTLSeconds:            43200,
		MaxBodyBytes:                 DefaultMaxBodyBytes,
		IngestRejectDiskPct:          95,
		SpanLedgerRecheckMinutes:     15,
		CompactMainMaxLiveMB:         1024,
		SlowThresholdMS:              500,
		AggregationInterval:          "1m",
		MetricRepeatHeartbeatSeconds: 300,
		Environment:                  "development",
		QueryTimeoutSeconds:          30,
		ReadBudgetSeconds:            10,
		CacheTTLSeconds:              30,
		Mode:                         "standalone",
		GRPCAddr:                     ":4317",
		TrustProxy:                   false,
		Retention: RetentionConfig{
			AggregatedDays: 30, ErrorDays: 90, ErrorExemplarDays: 30, SlowSampleTraces: 10,
			InterestingHours: 48, BoringMinutes: 30, MetricsDays: 7, LogHours: 24,
			ErrorLogDays: 30, PromptDays: 30, DeleteBatchYieldMS: 200,
			RollupDays: 2, RollupHourlyDays: 30, RollupDailyDays: 365, RollupWeeklyDays: 730,
			SpanRollup5mHours: 72, SpanRollupHourlyDays: 30, SpanRollupDailyDays: 400,
			CompactBucketsPerPass: 12, CompactEnabled: true,
			DiskElevatedPct: 75, DiskCriticalPct: 90, DiskTargetPct: 70, BallastMB: 256,
		},
		OIDC:        OIDCConfig{RefreshGraceSeconds: 3600},
		Self:        SelfConfig{MetricsIntervalSec: 30},
		FunnelBarn:  FunnelBarnConfig{Project: "spanbarn"},
		BrandTrace:  BrandTraceConfig{SDKURL: DefaultBrandTraceSDKURL},
		TraceBuffer: TraceBufferConfig{WindowSeconds: 90, MaxSpans: 50000, TTLSeconds: 600, RootGraceSeconds: 30, MinPerHour: 1, StagingMaxAgeSeconds: 900},
		SQLite:      SQLiteConfig{CacheMB: 256, MmapMB: 2048, ROCacheMB: 32, ROMmapMB: 1024},
		SpanRollup:  SpanRollupConfig{Enabled: true, MaxNames: 300, MaxServices: 200, EdgeMaxTargets: 200, HTTPStatus: true, Reads: true},
		Queue:       QueueConfig{StallMS: 5000, StallTimeoutsPerHour: 10},
		RateLimit:   RateLimitConfig{LoginPerMinute: 10, IngestPerMinute: 1000, APIPerMinute: 300},
	}
	if got := Load(); !reflect.DeepEqual(got, want) {
		t.Errorf("defaults differ\n got: %+v\nwant: %+v", got, want)
	}
}

// TestLoadReadsEveryVariable sets each variable to a value no default uses and
// compares the whole Config, so a variable that no loader reads, or one read
// into the wrong field, shows up as a difference.
func TestLoadReadsEveryVariable(t *testing.T) {
	clearSpanbarnEnv(t)
	env := map[string]string{
		"SPANBARN_ADDR": ":9", "SPANBARN_PUBLIC_URL": "https://pub", "SPANBARN_DB_PATH": "/d/db", "SPANBARN_SPOOL_DIR": "/d/sp",
		"SPANBARN_API_KEY": "k", "SPANBARN_API_KEY_SHA256": "h", "SPANBARN_SEED_KEYS": "[]",
		"SPANBARN_ADMIN_USERNAME": "adm", "SPANBARN_ADMIN_PASSWORD": "pw", "SPANBARN_ADMIN_PASSWORD_BCRYPT": "bc",
		"SPANBARN_SESSION_TTL_SECONDS": "11", "SPANBARN_MAX_BODY_BYTES": "12", "SPANBARN_MAX_SPOOL_BYTES": "13",
		"SPANBARN_INGEST_REJECT_DISK_PCT": "14", "SPANBARN_SPAN_LEDGER_RECHECK_MINUTES": "15",
		"SPANBARN_SHARDS": "1", "SPANBARN_COMPACT_MAIN_ON_START": "true", "SPANBARN_COMPACT_MAIN_MAX_LIVE_MB": "16",
		"SPANBARN_SLOW_THRESHOLD_MS": "17", "SPANBARN_AGGREGATION_INTERVAL": "5m", "SPANBARN_METRIC_REPEAT_HEARTBEAT_SECONDS": "18",
		"SPANBARN_ALLOWED_ORIGINS": "https://a, https://b", "SPANBARN_TRUSTED_PROXIES": "10.0.0.0/8",
		"SPANBARN_ENVIRONMENT": "staging", "SPANBARN_METRICS_TOKEN": "mt", "SPANBARN_QUERY_TIMEOUT_SECONDS": "19",
		"SPANBARN_READ_BUDGET_SECONDS": "20", "SPANBARN_REDIS_URL": "redis://c", "SPANBARN_CACHE_TTL_SECONDS": "21",
		"SPANBARN_MODE": "reader", "SPANBARN_WRITER_URL": "http://w", "SPANBARN_GRPC_ADDR": ":9999",
		"SPANBARN_TRUST_PROXY": "0", "SPANBARN_E2E_ENABLED": "yes",
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	got := Load()
	flat := Config{
		Addr: ":9", PublicURL: "https://pub", DBPath: "/d/db", SpoolDir: "/d/sp", APIKey: "k", APIKeySHA256: "h", SeedKeys: "[]",
		AdminUsername: "adm", AdminPassword: "pw", AdminPasswordBcrypt: "bc", SessionTTLSeconds: 11, MaxBodyBytes: 12, MaxSpoolBytes: 13,
		IngestRejectDiskPct: 14, SpanLedgerRecheckMinutes: 15, Shards: true, CompactMainOnStart: true, CompactMainMaxLiveMB: 16,
		SlowThresholdMS: 17, AggregationInterval: "5m", MetricRepeatHeartbeatSeconds: 18,
		AllowedOrigins: []string{"https://a", "https://b"}, TrustedProxies: []string{"10.0.0.0/8"},
		Environment: "staging", MetricsToken: "mt", QueryTimeoutSeconds: 19, ReadBudgetSeconds: 20, RedisURL: "redis://c",
		CacheTTLSeconds: 21, Mode: "reader", WriterURL: "http://w", GRPCAddr: ":9999", TrustProxy: false, E2EEnabled: true,
	}
	flat.Retention, flat.OIDC, flat.Self, flat.BugBarn, flat.FunnelBarn, flat.BrandTrace = got.Retention, got.OIDC, got.Self, got.BugBarn, got.FunnelBarn, got.BrandTrace
	flat.TraceBuffer, flat.SQLite, flat.SpanRollup, flat.Queue, flat.RateLimit = got.TraceBuffer, got.SQLite, got.SpanRollup, got.Queue, got.RateLimit
	if !reflect.DeepEqual(got, flat) {
		t.Errorf("flat fields differ\n got: %+v\nwant: %+v", got, flat)
	}
}

func TestLoadRetentionReadsEveryWindow(t *testing.T) {
	clearSpanbarnEnv(t)
	for k, v := range map[string]string{
		"SPANBARN_RETENTION_FULL_HOURS": "1", "SPANBARN_RETENTION_AGGREGATED_DAYS": "2", "SPANBARN_RETENTION_ERROR_DAYS": "3",
		"SPANBARN_RETENTION_ERROR_EXEMPLAR_DAYS": "4", "SPANBARN_RETENTION_SLOW_SAMPLE_TRACES": "5",
		"SPANBARN_RETENTION_INTERESTING_HOURS": "6", "SPANBARN_BORING_RETENTION_MINUTES": "7", "SPANBARN_METRICS_RETENTION_DAYS": "8",
		"SPANBARN_LOG_RETENTION_HOURS": "9", "SPANBARN_ERROR_LOG_RETENTION_DAYS": "10", "SPANBARN_PROMPT_RETENTION_DAYS": "11",
		"SPANBARN_RETENTION_DELETE_BATCH_YIELD_MS": "12", "SPANBARN_METRIC_ROLLUP_RETENTION_DAYS": "13",
		"SPANBARN_METRIC_ROLLUP_HOURLY_DAYS": "14", "SPANBARN_METRIC_ROLLUP_DAILY_DAYS": "15", "SPANBARN_METRIC_ROLLUP_WEEKLY_DAYS": "16",
		"SPANBARN_METRIC_ROLLUP_MONTHLY_DAYS": "17", "SPANBARN_ROLLUP_COMPACT_BUCKETS_PER_PASS": "18",
		"SPANBARN_SPAN_ROLLUP_5M_HOURS": "19", "SPANBARN_SPAN_ROLLUP_HOURLY_DAYS": "20", "SPANBARN_SPAN_ROLLUP_DAILY_DAYS": "21",
		"SPANBARN_ROLLUP_COMPACT_ENABLED": "0", "SPANBARN_RETENTION_DISK_ELEVATED_PCT": "22",
		"SPANBARN_RETENTION_DISK_CRITICAL_PCT": "23", "SPANBARN_RETENTION_DISK_TARGET_PCT": "24", "SPANBARN_DB_BALLAST_MB": "25",
	} {
		t.Setenv(k, v)
	}
	want := RetentionConfig{
		FullHours: 1, AggregatedDays: 2, ErrorDays: 3, ErrorExemplarDays: 4, SlowSampleTraces: 5, InterestingHours: 6,
		BoringMinutes: 7, MetricsDays: 8, LogHours: 9, ErrorLogDays: 10, PromptDays: 11, DeleteBatchYieldMS: 12,
		RollupDays: 13, RollupHourlyDays: 14, RollupDailyDays: 15, RollupWeeklyDays: 16, RollupMonthlyDays: 17,
		CompactBucketsPerPass: 18, SpanRollup5mHours: 19, SpanRollupHourlyDays: 20, SpanRollupDailyDays: 21,
		CompactEnabled: false, DiskElevatedPct: 22, DiskCriticalPct: 23, DiskTargetPct: 24, BallastMB: 25,
	}
	if got := loadRetention(); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadNestedGroupsReadTheirVariables(t *testing.T) {
	clearSpanbarnEnv(t)
	for k, v := range map[string]string{
		"SPANBARN_OIDC_ISSUER": "iss", "SPANBARN_OIDC_CLIENT_ID": "cid", "SPANBARN_OIDC_CLIENT_SECRET": "sec",
		"SPANBARN_OIDC_REDIRECT_URL": "https://app.example/cb", "SPANBARN_OIDC_ORGANIZATION_ID": "o1",
		"SPANBARN_OIDC_EXTRA_ORGANIZATION_IDS": "o2,o3", "SPANBARN_OIDC_RESOURCE_AUDIENCES": "a1,a2",
		"SPANBARN_OIDC_CLI_CLIENT_ID": "cli", "SPANBARN_OIDC_POST_LOGOUT_REDIRECT_URI": "https://app.example/bye",
		"SPANBARN_OIDC_REFRESH_GRACE_SECONDS": "77",
		"SPANBARN_SELF_ENDPOINT":              "se", "SPANBARN_SELF_API_KEY": "sk", "SPANBARN_SELF_METRICS_INTERVAL_SECONDS": "5", "SPANBARN_SELF_METRICS_DISABLED": "1",
		"SPANBARN_BUGBARN_ENDPOINT": "be", "SPANBARN_BUGBARN_API_KEY": "bk",
		"SPANBARN_FUNNELBARN_ENDPOINT": "fe", "SPANBARN_FUNNELBARN_API_KEY": "fk", "SPANBARN_FUNNELBARN_PROJECT": "fp",
		"SPANBARN_BRANDTRACE_SITE_KEY": "bt", "SPANBARN_BRANDTRACE_SDK_URL": "https://sdk",
		"SPANBARN_TRACE_BUFFER_WINDOW_SECONDS": "1", "SPANBARN_TRACE_BUFFER_MAX_SPANS": "2", "SPANBARN_TRACE_BUFFER_TTL_SECONDS": "3",
		"SPANBARN_TRACE_BUFFER_ROOT_GRACE_SECONDS": "4", "SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR": "5",
		"SPANBARN_SPAN_STAGING_ENABLED": "1", "SPANBARN_STAGING_MAX_AGE_SECONDS": "6",
		"SPANBARN_SQLITE_CACHE_MB": "7", "SPANBARN_SQLITE_MMAP_MB": "8", "SPANBARN_SQLITE_RO_CACHE_MB": "9", "SPANBARN_SQLITE_RO_MMAP_MB": "10",
		"SPANBARN_SPAN_ROLLUPS": "off", "SPANBARN_SPAN_ROLLUP_MAX_NAMES": "11", "SPANBARN_SPAN_ROLLUP_MAX_SERVICES": "12",
		"SPANBARN_SPAN_EDGE_MAX_TARGETS": "13", "SPANBARN_SPAN_ROLLUP_HTTP_STATUS": "no", "SPANBARN_SPAN_ROLLUP_READS": "false",
		"SPANBARN_REDIS_QUEUE_URL": "redis://q", "SPANBARN_QUEUE_STALL_MS": "14", "SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR": "15",
		"SPANBARN_LOGIN_RATE_PER_MINUTE": "16", "SPANBARN_INGEST_RATE_PER_MINUTE": "17", "SPANBARN_API_RATE_PER_MINUTE": "18",
	} {
		t.Setenv(k, v)
	}
	cfg := Load()
	checks := []struct {
		name      string
		got, want any
	}{
		{"OIDC", cfg.OIDC, OIDCConfig{Issuer: "iss", ClientID: "cid", ClientSecret: "sec", RedirectURL: "https://app.example/cb",
			OrganizationID: "o1", ExtraOrganizationIDs: []string{"o2", "o3"}, ResourceAudiences: []string{"a1", "a2"}, CLIClientID: "cli",
			PostLogoutRedirectURI: "https://app.example/bye", RefreshGraceSeconds: 77}},
		{"Self", cfg.Self, SelfConfig{Endpoint: "se", APIKey: "sk", MetricsIntervalSec: 5, MetricsDisabled: true}},
		{"BugBarn", cfg.BugBarn, BugBarnConfig{Endpoint: "be", APIKey: "bk"}},
		{"FunnelBarn", cfg.FunnelBarn, FunnelBarnConfig{Endpoint: "fe", APIKey: "fk", Project: "fp"}},
		{"BrandTrace", cfg.BrandTrace, BrandTraceConfig{SiteKey: "bt", SDKURL: "https://sdk"}},
		{"TraceBuffer", cfg.TraceBuffer, TraceBufferConfig{WindowSeconds: 1, MaxSpans: 2, TTLSeconds: 3, RootGraceSeconds: 4, MinPerHour: 5, StagingEnabled: true, StagingMaxAgeSeconds: 6}},
		{"SQLite", cfg.SQLite, SQLiteConfig{CacheMB: 7, MmapMB: 8, ROCacheMB: 9, ROMmapMB: 10}},
		{"SpanRollup", cfg.SpanRollup, SpanRollupConfig{Enabled: false, MaxNames: 11, MaxServices: 12, EdgeMaxTargets: 13, HTTPStatus: false, Reads: false}},
		{"Queue", cfg.Queue, QueueConfig{URL: "redis://q", StallMS: 14, StallTimeoutsPerHour: 15}},
		{"RateLimit", cfg.RateLimit, RateLimitConfig{LoginPerMinute: 16, IngestPerMinute: 17, APIPerMinute: 18}},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, c.got, c.want)
		}
	}
}

func TestDefaultPostLogoutRedirect(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"https://app.example/api/v1/oidc/callback?x=1", "https://app.example/api/v1/oidc/logout-complete"},
		{"http://localhost:8080/cb", "http://localhost:8080/api/v1/oidc/logout-complete"},
		{"/relative/only", ""},
		{"://bad", ""},
	}
	for _, tc := range cases {
		if got := defaultPostLogoutRedirect(tc.in); got != tc.want {
			t.Errorf("defaultPostLogoutRedirect(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	clearSpanbarnEnv(t)
	t.Setenv("SPANBARN_OIDC_REDIRECT_URL", "https://app.example/cb")
	if got := loadOIDC().PostLogoutRedirectURI; got != "https://app.example/api/v1/oidc/logout-complete" {
		t.Errorf("derived default = %q", got)
	}
	t.Setenv("SPANBARN_OIDC_POST_LOGOUT_REDIRECT_URI", "https://app.example/own")
	if got := loadOIDC().PostLogoutRedirectURI; got != "https://app.example/own" {
		t.Errorf("explicit value = %q, want it kept", got)
	}
}

func TestTrustProxyFollowsTheEnvironmentUnlessSet(t *testing.T) {
	clearSpanbarnEnv(t)
	if Load().TrustProxy {
		t.Error("development: TrustProxy on, want off")
	}
	t.Setenv("SPANBARN_ENVIRONMENT", "production")
	if !Load().TrustProxy {
		t.Error("production: TrustProxy off, want on")
	}
	t.Setenv("SPANBARN_TRUST_PROXY", "false")
	if Load().TrustProxy {
		t.Error("production with SPANBARN_TRUST_PROXY=false: TrustProxy on, want off")
	}
}

// TestSelfMetricsDisabledAndStagingReadEveryBooleanSpelling pins the two
// switches that used to read their variable as an integer: "true" parsed as 0
// and silently left the feature as it was.
func TestSelfMetricsDisabledAndStagingReadEveryBooleanSpelling(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{"", false}, {"1", true}, {"true", true}, {"TRUE", true}, {"yes", true}, {"on", true},
		{"0", false}, {"false", false}, {"no", false}, {"off", false},
	}
	for _, c := range cases {
		clearSpanbarnEnv(t)
		t.Setenv("SPANBARN_SELF_METRICS_DISABLED", c.value)
		t.Setenv("SPANBARN_SPAN_STAGING_ENABLED", c.value)
		got := Load()
		if got.Self.MetricsDisabled != c.want {
			t.Errorf("SPANBARN_SELF_METRICS_DISABLED=%q: MetricsDisabled = %v, want %v", c.value, got.Self.MetricsDisabled, c.want)
		}
		if got.TraceBuffer.StagingEnabled != c.want {
			t.Errorf("SPANBARN_SPAN_STAGING_ENABLED=%q: StagingEnabled = %v, want %v", c.value, got.TraceBuffer.StagingEnabled, c.want)
		}
	}
}
