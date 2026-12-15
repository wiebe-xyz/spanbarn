package config

import (
	"slices"
	"testing"
)

func TestPostLogoutRedirectURIDefault(t *testing.T) {
	t.Setenv("SPANBARN_OIDC_REDIRECT_URL", "https://spanbarn.example.com/api/v1/oidc/callback")
	cfg := Load()
	want := "https://spanbarn.example.com/api/v1/oidc/logout-complete"
	if cfg.OIDC.PostLogoutRedirectURI != want {
		t.Fatalf("derived post-logout uri = %q, want %q", cfg.OIDC.PostLogoutRedirectURI, want)
	}
}

func TestPostLogoutRedirectURIExplicitWins(t *testing.T) {
	t.Setenv("SPANBARN_OIDC_REDIRECT_URL", "https://spanbarn.example.com/api/v1/oidc/callback")
	t.Setenv("SPANBARN_OIDC_POST_LOGOUT_REDIRECT_URI", "https://spanbarn.example.com/bye")
	cfg := Load()
	if cfg.OIDC.PostLogoutRedirectURI != "https://spanbarn.example.com/bye" {
		t.Fatalf("explicit post-logout uri not honoured: %q", cfg.OIDC.PostLogoutRedirectURI)
	}
}

func TestIsDevEnvironment(t *testing.T) {
	dev := []string{"", "development", "DEV", "Local", "  dev  "}
	for _, e := range dev {
		if !(Config{Server: ServerConfig{Environment: e}}).IsDevEnvironment() {
			t.Errorf("IsDevEnvironment(%q) = false, want true", e)
		}
	}
	nonDev := []string{"production", "staging", "testing"}
	for _, e := range nonDev {
		if (Config{Server: ServerConfig{Environment: e}}).IsDevEnvironment() {
			t.Errorf("IsDevEnvironment(%q) = true, want false", e)
		}
	}
}

func TestRetentionInterestingHoursDefault(t *testing.T) {
	if got := Load().Retention.InterestingHours; got != 48 {
		t.Fatalf("default Retention.InterestingHours = %d, want 48", got)
	}
}

func TestRetentionInterestingHoursEnvOverride(t *testing.T) {
	t.Setenv("SPANBARN_RETENTION_INTERESTING_HOURS", "12")
	if got := Load().Retention.InterestingHours; got != 12 {
		t.Fatalf("Retention.InterestingHours = %d, want 12", got)
	}
}

func TestMetricsRetentionDaysDefault(t *testing.T) {
	if got := Load().Retention.MetricsDays; got != 7 {
		t.Fatalf("default Retention.MetricsDays = %d, want 7", got)
	}
}

func TestMetricsRetentionDaysEnvOverride(t *testing.T) {
	t.Setenv("SPANBARN_METRICS_RETENTION_DAYS", "30")
	if got := Load().Retention.MetricsDays; got != 30 {
		t.Fatalf("Retention.MetricsDays = %d, want 30", got)
	}
}

func TestRollupCompactionEnabledByDefault(t *testing.T) {
	if !Load().Retention.CompactEnabled {
		t.Fatal("rollup compaction should be on by default")
	}
}

// TestRollupCompactionDisabledByEnv guards the off position of the switch. It
// was first wired through getenvInt, which only accepts values above zero and so
// read "0" as unset and handed back the default. The flag was set to 0 on
// production and compaction carried on regardless.
func TestRollupCompactionDisabledByEnv(t *testing.T) {
	for _, off := range []string{"0", "false", "no"} {
		t.Run(off, func(t *testing.T) {
			t.Setenv("SPANBARN_ROLLUP_COMPACT_ENABLED", off)
			if Load().Retention.CompactEnabled {
				t.Errorf("SPANBARN_ROLLUP_COMPACT_ENABLED=%s must disable compaction", off)
			}
		})
	}
}

func TestTraceBufferLimitsDefault(t *testing.T) {
	cfg := Load()
	if cfg.TraceBuffer.MaxSpans != 50000 {
		t.Errorf("TraceBufferMaxSpans = %d, want 50000", cfg.TraceBuffer.MaxSpans)
	}
	if cfg.TraceBuffer.TTLSeconds != 600 {
		t.Errorf("TraceBufferTTLSeconds = %d, want 600", cfg.TraceBuffer.TTLSeconds)
	}
	if cfg.TraceBuffer.RootGraceSeconds != 30 {
		t.Errorf("TraceBufferRootGraceSeconds = %d, want 30", cfg.TraceBuffer.RootGraceSeconds)
	}
}

// TestTraceBufferLimitsEnvOverride pins that the trace buffer's ceiling is
// tunable at all. The defaults imply a fixed ingest ceiling across every
// project; a deployment that outgrows it needs to raise the cap without waiting
// for a release, which is how a month of cron traces went missing.
func TestTraceBufferLimitsEnvOverride(t *testing.T) {
	t.Setenv("SPANBARN_TRACE_BUFFER_MAX_SPANS", "250000")
	t.Setenv("SPANBARN_TRACE_BUFFER_TTL_SECONDS", "120")
	cfg := Load()
	if cfg.TraceBuffer.MaxSpans != 250000 {
		t.Errorf("TraceBufferMaxSpans = %d, want 250000", cfg.TraceBuffer.MaxSpans)
	}
	if cfg.TraceBuffer.TTLSeconds != 120 {
		t.Errorf("TraceBufferTTLSeconds = %d, want 120", cfg.TraceBuffer.TTLSeconds)
	}
}

func TestMaxBodyBytesDefault(t *testing.T) {
	if got := Load().Storage.MaxBodyBytes; got != 4<<20 {
		t.Fatalf("default MaxBodyBytes = %d, want %d (4 MiB)", got, 4<<20)
	}
}

func TestMaxBodyBytesEnvOverride(t *testing.T) {
	t.Setenv("SPANBARN_MAX_BODY_BYTES", "8388608")
	if got := Load().Storage.MaxBodyBytes; got != 8<<20 {
		t.Fatalf("MaxBodyBytes = %d, want %d", got, 8<<20)
	}
}

func TestTraceBufferMinPerHour(t *testing.T) {
	const key = "SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR"
	for raw, want := range map[string]int{"": 1, "0": 0, "3": 3, "-2": 1, "x": 1} {
		t.Setenv(key, raw)
		if got := getenvIntAllowZero(key, 1); got != want {
			t.Errorf("%q: got %d, want %d", raw, got, want)
		}
	}
}

func TestOIDCAllowedOrganizations(t *testing.T) {
	cases := []struct {
		name  string
		home  string
		extra []string
		want  []string
	}{
		{"neither", "", nil, nil},
		{"home only", "org_a", nil, []string{"org_a"}},
		{"extra only", "", []string{"org_b"}, []string{"org_b"}},
		{"both", "org_a", []string{"org_b", "org_c"}, []string{"org_a", "org_b", "org_c"}},
		{"spaces", " org_a ", []string{" org_b "}, []string{"org_a", "org_b"}},
		{"blank extra", "org_a", []string{"", "  "}, []string{"org_a"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := OIDCConfig{OrganizationID: tc.home, ExtraOrganizationIDs: tc.extra}.AllowedOrganizations()
			if !slices.Equal(got, tc.want) {
				t.Fatalf("AllowedOrganizations = %q, want %q", got, tc.want)
			}
		})
	}
}

// The environment variable stays a comma separated list; Load splits it once.
func TestLoadSplitsTheOrganizationEnvironment(t *testing.T) {
	t.Setenv("SPANBARN_OIDC_ORGANIZATION_ID", "org_a")
	t.Setenv("SPANBARN_OIDC_EXTRA_ORGANIZATION_IDS", " org_b , org_c,")
	got := Load().OIDC.AllowedOrganizations()
	if want := []string{"org_a", "org_b", "org_c"}; !slices.Equal(got, want) {
		t.Fatalf("AllowedOrganizations = %q, want %q", got, want)
	}
}

// 0 turns mmap off. Read as "unset", it would silently keep a window of
// gigabytes, which filled the production writer to its memory limit (#641).
func TestMmapSizesAcceptZero(t *testing.T) {
	if c := Load(); c.SQLite.MmapMB != 2048 || c.SQLite.ROMmapMB != 1024 {
		t.Fatalf("defaults = %d, %d, want 2048, 1024", c.SQLite.MmapMB, c.SQLite.ROMmapMB)
	}
	t.Setenv("SPANBARN_SQLITE_MMAP_MB", "0")
	t.Setenv("SPANBARN_SQLITE_RO_MMAP_MB", "0")
	if c := Load(); c.SQLite.MmapMB != 0 || c.SQLite.ROMmapMB != 0 {
		t.Fatalf("mmap sizes = %d, %d, want 0, 0", c.SQLite.MmapMB, c.SQLite.ROMmapMB)
	}
}
