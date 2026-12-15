package config

import (
	"reflect"
	"testing"
)

// The three comma separated settings trim each entry and drop empty ones, so a
// trailing comma or a space after one is harmless.
func TestListSettingsTrimAndDropEmptyEntries(t *testing.T) {
	cases := []struct {
		key  string
		read func(Config) []string
	}{
		{"SPANBARN_TRUSTED_PROXIES", func(c Config) []string { return c.Server.TrustedProxies }},
		{"SPANBARN_ALLOWED_ORIGINS", func(c Config) []string { return c.Server.AllowedOrigins }},
		{"SPANBARN_OIDC_RESOURCE_AUDIENCES", func(c Config) []string { return c.OIDC.ResourceAudiences }},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			t.Setenv(tc.key, "")
			if got := tc.read(Load()); len(got) != 0 {
				t.Fatalf("unset: got %v, want none", got)
			}
			t.Setenv(tc.key, " a , b,,c, ")
			want := []string{"a", "b", "c"}
			if got := tc.read(Load()); !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestGetenvFallsBackOnlyWhenEmpty(t *testing.T) {
	const key = "SPANBARN_TEST_STRING"
	t.Setenv(key, "")
	if got := getenv(key, "dflt"); got != "dflt" {
		t.Errorf("unset: got %q, want the fallback", got)
	}
	t.Setenv(key, "set")
	if got := getenv(key, "dflt"); got != "set" {
		t.Errorf("set: got %q, want set", got)
	}
}
