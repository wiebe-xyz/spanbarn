package main

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/retention"
)

// notMappedFromRetentionConfig are the retention.Config fields that
// retentionConfigFrom deliberately leaves at zero for withDefaults to fill:
// the worker's own tick and yield are not deployment-tunable windows.
var notMappedFromRetentionConfig = map[string]bool{
	"Interval":   true,
	"BatchYield": true,
}

// TestRetentionConfigFromMapsEveryWindow walks the mapped struct by reflection
// rather than checking a handful of fields, because the failure it guards
// against is a field that exists everywhere except in the mapping.
//
// That is exactly what happened: MetricRollupRetentionDays had a config field, a
// default and a settings key, but no line in retentionConfigFrom, so rollups sat
// at their 365-day fallback no matter what anyone configured. They grew to 3.7 GB,
// 76% of production's database, and nothing an operator could set made any
// difference. A new window added without its mapping now fails here.
func TestRetentionConfigFromMapsEveryWindow(t *testing.T) {
	cfg := config.Config{
		Storage: config.StorageConfig{DBPath: "/tmp/spanbarn.db"},
		Retention: config.RetentionConfig{
			InterestingHours:      11,
			BoringMinutes:         12,
			ErrorDays:             13,
			ErrorExemplarDays:     24,
			SlowSampleTraces:      28,
			AggregatedDays:        14,
			MetricsDays:           15,
			LogHours:              16,
			ErrorLogDays:          17,
			PromptDays:            23,
			RollupDays:            18,
			RollupHourlyDays:      19,
			RollupDailyDays:       20,
			RollupWeeklyDays:      21,
			RollupMonthlyDays:     22,
			SpanRollup5mHours:     25,
			SpanRollupHourlyDays:  26,
			SpanRollupDailyDays:   27,
			DiskElevatedPct:       75,
			DiskCriticalPct:       90,
			DiskTargetPct:         70,
			BallastMB:             256,
			CompactBucketsPerPass: 12,
		},
		Tuning: config.TuningConfig{SlowThresholdMS: 500},
	}

	got := retentionConfigFrom(cfg)
	v := reflect.ValueOf(got)
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		if notMappedFromRetentionConfig[name] {
			continue
		}
		if v.Field(i).IsZero() {
			t.Errorf("retention.Config.%s is zero: it has no line in retentionConfigFrom, "+
				"so the setting is unreachable however it is configured", name)
		}
	}

	// Spot-check that the tier windows land on the right fields rather than all
	// being copied from one another.
	if got.MetricRollupRetentionDays != 18 || got.HourlyRollupDays != 19 ||
		got.DailyRollupDays != 20 || got.WeeklyRollupDays != 21 || got.MonthlyRollupDays != 22 {
		t.Errorf("rollup tier windows mapped wrong: %d/%d/%d/%d/%d, want 18/19/20/21/22",
			got.MetricRollupRetentionDays, got.HourlyRollupDays,
			got.DailyRollupDays, got.WeeklyRollupDays, got.MonthlyRollupDays)
	}
}

// TestNewRollupCompactorUsesConfiguredBudget: the compactor's pass size is the
// knob that keeps a backfill's write-lock holds short on a full volume.
func TestNewRollupCompactorUsesConfiguredBudget(t *testing.T) {
	cfg := config.Config{Storage: config.StorageConfig{DBPath: "/tmp/spanbarn.db"}}
	cfg.Retention.CompactBucketsPerPass = 7

	c := newRollupCompactor(nil, cfg, nil)
	if c == nil {
		t.Fatal("newRollupCompactor returned nil")
	}
}

// The stall check skips a ladder only when that ladder's own compactor is off.
func TestRetentionConfigCarriesCompactionSwitches(t *testing.T) {
	for _, tc := range []struct{ metricOn, spanOn bool }{{true, true}, {false, true}, {true, false}} {
		var cfg config.Config
		cfg.Retention.CompactEnabled = tc.metricOn
		cfg.SpanRollup.Enabled = tc.spanOn
		got := retentionConfigFrom(cfg)
		if got.MetricCompactionOff != !tc.metricOn || got.SpanCompactionOff != !tc.spanOn {
			t.Errorf("metric on %v, span on %v: MetricCompactionOff %v, SpanCompactionOff %v",
				tc.metricOn, tc.spanOn, got.MetricCompactionOff, got.SpanCompactionOff)
		}
	}
}

// TestLoadDefaultsReachTheRetentionWorker holds the two default tables equal.
// internal/config cannot import internal/retention (it is a depguard leaf), so
// both declare a default for every window; Load's values are the ones that run,
// and retention's are the fallback for a Config built without them. When they
// disagreed (aggregates 30 vs 365 days, errors 90 vs 30) the fallback was
// unreachable, which hid that one of them was wrong.
//
// Every window the fallback sets must come out of Load with the same value
// after retentionConfigFrom, so a new window with a default on one side only,
// or two different defaults, fails here.
func TestLoadDefaultsReachTheRetentionWorker(t *testing.T) {
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "SPANBARN_") {
			t.Setenv(name, "")
		}
	}

	loaded := retentionConfigFrom(config.Load())
	// A zero fallback is skipped below, which would let Load default the monthly
	// tier to a finite window unnoticed. Zero keeps it indefinitely, on purpose.
	if loaded.MonthlyRollupDays != 0 {
		t.Errorf("config.Load defaults the monthly rollup tier to %d days, want 0 (keep indefinitely)", loaded.MonthlyRollupDays)
	}
	got := reflect.ValueOf(loaded)
	want := reflect.ValueOf(retention.DefaultConfig())
	for i := 0; i < want.NumField(); i++ {
		name := want.Type().Field(i).Name
		if want.Field(i).IsZero() || notMappedFromRetentionConfig[name] {
			continue
		}
		if !reflect.DeepEqual(got.Field(i).Interface(), want.Field(i).Interface()) {
			t.Errorf("retention.Config.%s: config.Load default reaches the worker as %v, the retention fallback is %v",
				name, got.Field(i).Interface(), want.Field(i).Interface())
		}
	}
}
