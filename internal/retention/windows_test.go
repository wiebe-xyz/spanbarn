package retention

import (
	"reflect"
	"testing"
	"time"
)

// Every int field of Config is a window, so a field added without a row in
// windows gets no default, no settings override and no disk-pressure floor.
// That is how the metric rollup window once sat at its hardcoded value for a year.
func TestWindowsListEveryConfigIntField(t *testing.T) {
	var zero Config
	listed := map[uintptr]string{}
	settings := map[string]bool{}
	for _, win := range windows {
		p := uintptr(reflect.ValueOf(win.field(&zero)).Pointer())
		if prev, dup := listed[p]; dup {
			t.Errorf("windows %q and %q name the same Config field", prev, win.setting)
		}
		listed[p] = win.setting
		if settings[win.setting] {
			t.Errorf("setting %q is listed twice", win.setting)
		}
		settings[win.setting] = true
	}

	v := reflect.ValueOf(&zero).Elem()
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).Kind() != reflect.Int {
			continue
		}
		if _, ok := listed[v.Field(i).Addr().Pointer()]; !ok {
			t.Errorf("Config.%s is an int field with no row in windows", v.Type().Field(i).Name)
		}
	}
}

func TestWindowDefaultsAndMonthlyKeepForever(t *testing.T) {
	got := DefaultConfig()
	for _, win := range windows {
		if n := *win.field(&got); n != win.def {
			t.Errorf("%s defaults to %d, the table says %d", win.setting, n, win.def)
		}
	}
	if got.MonthlyRollupDays != 0 {
		t.Errorf("monthly rollups default to %d days, want 0 (keep indefinitely)", got.MonthlyRollupDays)
	}
}

func TestWindowSpanAndCutoffUseTheUnit(t *testing.T) {
	cfg := Config{InterestingRetentionHours: 3, ErrorRetentionDays: 2, BoringRetentionMinutes: 7}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		win  window
		want time.Duration
	}{
		{"hours", winInteresting, 3 * time.Hour},
		{"days", winErrors, 48 * time.Hour},
		{"minutes", winBoring, 7 * time.Minute},
	} {
		if got := tc.win.span(cfg); got != tc.want {
			t.Errorf("%s: span %v, want %v", tc.name, got, tc.want)
		}
		if got := tc.win.cutoff(now, cfg); !got.Equal(now.Add(-tc.want)) {
			t.Errorf("%s: cutoff %v, want %v", tc.name, got, now.Add(-tc.want))
		}
	}
}

// A setting row overrides the configured value for every window in the table,
// so the settings API and the worker cannot disagree about a key.
func TestEffectiveConfigAppliesEverySettingKey(t *testing.T) {
	worker, repo := setupTestWorker(t, Config{})
	for _, win := range windows {
		if err := repo.SetSetting(win.setting, "77"); err != nil {
			t.Fatalf("SetSetting %s: %v", win.setting, err)
		}
	}
	got := worker.effectiveConfig()
	for _, win := range windows {
		if n := *win.field(&got); n != 77 {
			t.Errorf("setting %s reaches the worker as %d, want 77", win.setting, n)
		}
	}
}

// Disk pressure shortens exactly the windows that carry a floor and never goes
// below it.
func TestPressureShortensOnlyWindowsWithAFloor(t *testing.T) {
	cfg := DefaultConfig()
	got := TierCritical.Apply(cfg)
	for _, win := range windows {
		before, after := *win.field(&cfg), *win.field(&got)
		switch {
		case win.floor == 0 && after != before:
			t.Errorf("%s has no floor but pressure changed it from %d to %d", win.setting, before, after)
		case win.floor > 0 && (after >= before || after < win.floor):
			t.Errorf("%s: %d before, %d after, floor %d", win.setting, before, after, win.floor)
		}
	}
}
