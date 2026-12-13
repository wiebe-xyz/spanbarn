package config

import (
	"os"
	"strings"
)

// DefaultMaxBodyBytes is the default SPANBARN_MAX_BODY_BYTES: 4 MiB, applied to
// the wire and the decompressed size of an ingest request on both OTLP
// transports. The OTLP spec recommends 64 MiB, but a request this size holds
// about 34 MiB of live heap and allocates ~110 MiB while it is processed
// (BenchmarkOTLPIngestMemory), against a 448 MiB GOMEMLIMIT on the ingest pod.
const DefaultMaxBodyBytes = 4 << 20

// Config holds all SPANBARN_* environment variables with sensible defaults.
// Related settings sit in nested groups (groups.go); each group has its own
// loader in load.go and Load only assembles them.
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
	SlowThresholdMS      int
	AggregationInterval  string
	// MetricRepeatHeartbeatSeconds is how often a cumulative metric stream
	// that has not changed still writes a raw point. Repeats in between are
	// not stored (aggregation.MetricRepeatFilter). 0 stores every point.
	MetricRepeatHeartbeatSeconds int // SPANBARN_METRIC_REPEAT_HEARTBEAT_SECONDS (default 300)
	AllowedOrigins               []string
	Environment                  string
	MetricsToken                 string
	QueryTimeoutSeconds          int
	ReadBudgetSeconds            int // SPANBARN_READ_BUDGET_SECONDS — bound on every API GET; 0 = off
	RedisURL                     string
	CacheTTLSeconds              int
	Mode                         string // "standalone" (default), "reader", "writer", or "ingest" (legacy)
	WriterURL                    string // URL of writer pod, used when Mode=ingest (legacy)
	GRPCAddr                     string // SPANBARN_GRPC_ADDR — gRPC listener for OTLP; empty = disabled
	TrustProxy                   bool   // SPANBARN_TRUST_PROXY — trust X-Forwarded-For/X-Real-IP for client IP (rate limiting); defaults to true outside dev
	// E2EEnabled explicitly opens the /api/v1/e2e/session endpoint (Playwright
	// login bypass). Default false; production additionally hard-blocks it
	// regardless of this flag. SPANBARN_E2E_ENABLED.
	E2EEnabled bool
	// TrustedProxies lists CIDRs (or bare IPs) whose X-Forwarded-Proto header
	// is honoured when deciding whether the original request used HTTPS
	// (Secure cookie flag + HSTS). When unset outside dev, requests are
	// assumed HTTPS-terminated upstream (Secure defaults to on).
	// SPANBARN_TRUSTED_PROXIES, comma-separated.
	TrustedProxies []string

	Retention   RetentionConfig
	OIDC        OIDCConfig
	Self        SelfConfig
	BugBarn     BugBarnConfig
	FunnelBarn  FunnelBarnConfig
	BrandTrace  BrandTraceConfig
	TraceBuffer TraceBufferConfig
	SQLite      SQLiteConfig
	SpanRollup  SpanRollupConfig
	Queue       QueueConfig
	RateLimit   RateLimitConfig
}

// Load reads configuration from SPANBARN_* environment variables with
// defaults. Each nested group loads itself; the flat fields are filled by the
// loadServer, loadStorage, loadAuth and loadTuning steps in load.go.
func Load() Config {
	cfg := Config{
		Retention:   loadRetention(),
		OIDC:        loadOIDC(),
		Self:        loadSelf(),
		BugBarn:     loadBugBarn(),
		FunnelBarn:  loadFunnelBarn(),
		BrandTrace:  loadBrandTrace(),
		TraceBuffer: loadTraceBuffer(),
		SQLite:      loadSQLite(),
		SpanRollup:  loadSpanRollup(),
		Queue:       loadQueue(),
		RateLimit:   loadRateLimit(),
	}
	loadServer(&cfg)
	loadStorage(&cfg)
	loadAuth(&cfg)
	loadTuning(&cfg)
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

// getenvList reads a comma separated list, trimming blanks and dropping empty
// items. An unset or all-blank variable gives nil.
func getenvList(key string) []string {
	var out []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
