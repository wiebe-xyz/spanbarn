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
	Server  ServerConfig
	Storage StorageConfig
	Auth    AuthConfig
	Tuning  TuningConfig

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
// defaults. Each nested group loads itself.
func Load() Config {
	cfg := Config{
		Server:      loadServer(),
		Storage:     loadStorage(),
		Auth:        loadAuth(),
		Tuning:      loadTuning(),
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
	return cfg
}

// IsDevEnvironment reports whether the configured environment is a local/dev
// one where relaxed security defaults (e.g. an empty session secret) are
// tolerated. Every named deployment environment (testing, staging, production)
// is treated as non-dev.
func (c Config) IsDevEnvironment() bool {
	return c.Server.IsDevEnvironment()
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
