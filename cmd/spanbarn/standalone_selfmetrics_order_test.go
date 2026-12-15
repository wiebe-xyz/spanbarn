package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/model"
)

// Standalone mode starts the metric accumulator's Run in startIngest. The persist
// callback that feeds the self-metrics recorder must already be set by then (H60):
// SetOnPersist is documented as call-before-Run, and it used to be set later, in
// startSelfMetrics. The test runs the real startup steps up to and including
// startIngest and counts a rollup persisted by the running accumulator.
func TestStandaloneCountsRollupsFromTheFirstFlush(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{Storage: config.StorageConfig{
		DBPath:        filepath.Join(dir, "spanbarn.db"),
		SpoolDir:      filepath.Join(dir, "spool"),
		MaxSpoolBytes: 1 << 20,
	}}
	s := &standaloneMode{cfg: cfg, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	t.Cleanup(func() {
		s.cleanup.run()
		s.wg.Wait()
	})

	if err := s.openDatabases(); err != nil {
		t.Fatal(err)
	}
	if err := s.openIngest(); err != nil {
		t.Fatal(err)
	}
	s.startIngest() // starts metricAccumulator.Run

	if s.selfRec == nil {
		t.Fatal("no self-metrics recorder exists once the accumulator runs")
	}
	old := time.Now().Add(-time.Hour)
	s.metricAccumulator.AddMetric(model.MetricRecord{
		ProjectID: 1, Name: "test.gauge", Type: model.MetricTypeGauge,
		TimeUnixNano: uint64(old.UnixNano()), Value: 1, Attributes: []byte(`{}`),
	})
	if err := s.metricAccumulator.Flush(context.Background()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if got := s.selfRec.Rollups(); got < 1 {
		t.Fatalf("self-metrics rollups = %d after a flush with a persisted rollup, want at least 1", got)
	}
}
