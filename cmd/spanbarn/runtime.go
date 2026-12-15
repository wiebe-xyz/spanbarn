package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/aggregation"
	"github.com/wiebe-xyz/spanbarn/internal/api"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/metricrollup"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/retention"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
	"github.com/wiebe-xyz/spanbarn/internal/spanrollup"
)

// serverConfigFrom builds the api.ServerConfig fields shared by every mode.
// MetricsToken is deliberately left unset: the standalone and writer modes opt
// into token-gated /metrics by setting it on the returned value, while reader
// and ingest historically leave it open — so callers set it explicitly rather
// than have this helper change that behaviour.
func serverConfigFrom(cfg config.Config) api.ServerConfig {
	return api.ServerConfig{
		APIKey:             cfg.Auth.APIKey,
		MaxBodyBytes:       cfg.Storage.MaxBodyBytes,
		AllowedOrigins:     cfg.Server.AllowedOrigins,
		Version:            Version,
		Commit:             Commit,
		BuildTime:          BuildTime,
		Environment:        cfg.Server.Environment,
		LoginRate:          cfg.RateLimit.LoginPerMinute,
		IngestRate:         cfg.RateLimit.IngestPerMinute,
		APIRate:            cfg.RateLimit.APIPerMinute,
		PublicURL:          cfg.Server.PublicURL,
		FunnelBarnEndpoint: cfg.FunnelBarn.Endpoint,
		FunnelBarnAPIKey:   cfg.FunnelBarn.APIKey,
		FunnelBarnProject:  cfg.FunnelBarn.Project,
		BrandTraceSiteKey:  cfg.BrandTrace.SiteKey,
		BrandTraceSDKURL:   cfg.BrandTrace.SDKURL,
		E2EEnabled:         cfg.Auth.E2EEnabled,
		ReadBudget:         time.Duration(cfg.Tuning.ReadBudgetSeconds) * time.Second,
	}
}

// newSessionService builds the token-bound web-session service over the given
// repository. Returns nil when this mode has no database access at all, in
// which case no session-authenticated route works (matching the old
// behaviour of a nil session manager). On read-only repositories (reader /
// ingest pods) the service validates sessions but never runs the refresh
// grant — rotations happen on the writer via POST /api/v1/session/refresh.
func newSessionService(repo *repository.Repository, cfg config.Config, logger *slog.Logger) *session.Service {
	if repo == nil {
		return nil
	}
	return session.NewService(repo, cfg.Auth.SessionTTLSeconds, cfg.OIDC.RefreshGraceSeconds, logger)
}

// warnObsoleteRetentionEnv reports SPANBARN_RETENTION_FULL_HOURS still being set.
// It named a window that no longer exists — uninteresting spans now expire via
// SPANBARN_BORING_RETENTION_MINUTES, and the span window is
// SPANBARN_RETENTION_INTERESTING_HOURS. It was silently ignored, which let an
// operator believe span retention was capped when it was not; that is how
// production's disk filled.
func warnObsoleteRetentionEnv(cfg config.Config, logger *slog.Logger) {
	if cfg.Retention.FullHours <= 0 {
		return
	}
	logger.Warn("SPANBARN_RETENTION_FULL_HOURS is obsolete and ignored — "+
		"span retention is SPANBARN_RETENTION_INTERESTING_HOURS; uninteresting spans expire via "+
		"SPANBARN_BORING_RETENTION_MINUTES. Unset it.",
		"ignored_value", cfg.Retention.FullHours,
		"retention_interesting_hours", cfg.Retention.InterestingHours,
		"boring_retention_minutes", cfg.Retention.BoringMinutes)
}

// consumeErrorBackoff is how long a queue consumer waits after a failed read
// before trying again.
const consumeErrorBackoff = time.Second

// backoffAfterConsumeError handles a failed queue consume. It returns false
// when the context is done and the caller should stop looping.
//
// It fixes two things the metrics and logs consumers got wrong. They logged at
// ERROR and `continue`d immediately, so a Redis outage became a hot loop:
// hammering the queue, burning CPU, and emitting one error per iteration — each
// captured to BugBarn, meaning the service amplified its own outage. That is
// the shape that buried the July outage under 1.8M events. They also had no
// context check, so a cancelled context on graceful shutdown surfaced as an
// ERROR and filed an issue for a clean stop.
//
// A dropped Redis connection is transient and self-healing, so it warns rather
// than errors: ERROR is for something that was lost and needs a human.
func backoffAfterConsumeError(ctx context.Context, logger *slog.Logger, what string, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	logger.Warn(what+" consumer: consume failed, retrying", "error", err)
	select {
	case <-ctx.Done():
		return false
	case <-time.After(consumeErrorBackoff):
	}
	return true
}

// newAdmission builds the disk-pressure admission controller for the pods that
// receive telemetry. It is the last rung of the ladder that starts in the
// retention worker (shorten windows at 75%, harder at 90%): if the volume still
// climbs to the reject threshold, refuse telemetry outright so that
// control-plane writes — above all the session insert that login depends on —
// keep working. Returns nil when there is no database to measure, which leaves
// admission disabled rather than guessing.
func newAdmission(repo *repository.Repository, cfg config.Config, logger *slog.Logger) *api.Admission {
	if repo == nil || cfg.Storage.DBPath == "" {
		return nil
	}
	probe := func(ctx context.Context) (float64, bool) {
		space, err := repo.DBSpace(ctx, cfg.Storage.DBPath)
		if err != nil || !space.Measured() {
			return 0, false
		}
		return space.UsedFraction(), true
	}
	a := api.NewAdmission(probe, float64(cfg.Storage.IngestRejectDiskPct)/100)
	if a.Enabled() {
		logger.Info("telemetry admission control enabled",
			"reject_at_disk_pct", cfg.Storage.IngestRejectDiskPct, "db_path", cfg.Storage.DBPath)
	}
	return a
}

// retentionConfigFrom maps the app config's retention windows onto the retention
// worker's config. wireRetention is its only caller since both modes share that
// step; it stays a function of its own because the mapping reads three groups
// (Retention, SpanRollup.Enabled and the flat SlowThresholdMS and DBPath) and
// the tests in rollup_config_test.go call it directly to pin every window.
func retentionConfigFrom(cfg config.Config) retention.Config {
	return retention.Config{
		InterestingRetentionHours: cfg.Retention.InterestingHours,
		BoringRetentionMinutes:    cfg.Retention.BoringMinutes,
		ErrorRetentionDays:        cfg.Retention.ErrorDays,
		ErrorExemplarDays:         cfg.Retention.ErrorExemplarDays,
		SlowSampleTraces:          cfg.Retention.SlowSampleTraces,
		AggregateRetentionDays:    cfg.Retention.AggregatedDays,
		MetricsRetentionDays:      cfg.Retention.MetricsDays,
		LogRetentionHours:         cfg.Retention.LogHours,
		ErrorLogRetentionDays:     cfg.Retention.ErrorLogDays,
		PromptRetentionDays:       cfg.Retention.PromptDays,
		// Every rollup tier is mapped here. The tier that filled production's
		// disk had a config field and a default but no line in this function, so
		// it sat at 365 days no matter what anyone set; TestRetentionConfigFrom
		// now covers every window for that reason.
		MetricRollupRetentionDays: cfg.Retention.RollupDays,
		HourlyRollupDays:          cfg.Retention.RollupHourlyDays,
		DailyRollupDays:           cfg.Retention.RollupDailyDays,
		WeeklyRollupDays:          cfg.Retention.RollupWeeklyDays,
		MonthlyRollupDays:         cfg.Retention.RollupMonthlyDays,
		SpanRollup5mHours:         cfg.Retention.SpanRollup5mHours,
		SpanRollupHourlyDays:      cfg.Retention.SpanRollupHourlyDays,
		MetricCompactionOff:       !cfg.Retention.CompactEnabled,
		SpanCompactionOff:         !cfg.SpanRollup.Enabled,
		SpanRollupDailyDays:       cfg.Retention.SpanRollupDailyDays,
		SlowThresholdUS:           int64(cfg.Tuning.SlowThresholdMS) * 1000,
		DBPath:                    cfg.Storage.DBPath,
		Watermarks: retention.Watermarks{
			Elevated: float64(cfg.Retention.DiskElevatedPct) / 100,
			Critical: float64(cfg.Retention.DiskCriticalPct) / 100,
		},
		TargetFraction: float64(cfg.Retention.DiskTargetPct) / 100,
		BallastBytes:   int64(cfg.Retention.BallastMB) << 20,
	}
}

// wireRetention starts what both the standalone and the writer bootstrap run to
// keep the database inside its windows: the retention worker on retentionRepo,
// and the metric and span rollup compactors on compactRepo, all on ctx. It
// returns the worker for its storage stats. The two repositories differ per
// mode (the writer gives retention a longer query timeout), so the caller
// builds them.
func wireRetention(ctx context.Context, wg *sync.WaitGroup, cfg config.Config, logger *slog.Logger, retentionRepo, compactRepo *repository.Repository) *retention.RetentionWorker {
	warnObsoleteRetentionEnv(cfg, logger)
	retentionWorker := retention.NewRetentionWorker(retentionRepo, retentionConfigFrom(cfg), logger)
	safeGo("retention", wg, func() { retentionWorker.Run(ctx) })
	compactor := newRollupCompactor(compactRepo, cfg, logger)
	safeGo("rollup-compactor", wg, func() { compactor.Run(ctx) })
	spanCompactor := newSpanRollupCompactor(compactRepo, cfg, logger)
	safeGo("span-rollup-compactor", wg, func() { spanCompactor.Run(ctx) })
	return retentionWorker
}

// newRollupCompactor builds the metric rollup compactor for the standalone and
// writer bootstraps.
//
// It belongs beside the retention worker because the two are one mechanism: this
// summarises each rollup tier into the coarser one, and retention may delete a
// tier only as far as this has got. Without it nothing above the 5-minute tier
// is ever written, and nothing below the coarsest is ever dropped.
func newRollupCompactor(repo metricrollup.Repository, cfg config.Config, logger *slog.Logger) *metricrollup.Compactor {
	return metricrollup.New(repo, metricrollup.Config{
		DBPath:         cfg.Storage.DBPath,
		BucketsPerPass: cfg.Retention.CompactBucketsPerPass,
		Disabled:       !cfg.Retention.CompactEnabled,
	}, logger)
}

// newSpanRollups builds the span_rollups writer for the writer and standalone
// bootstraps, or returns nil when SPANBARN_SPAN_ROLLUPS is off.
func newSpanRollups(w aggregation.SpanRollupWriter, cfg config.Config, logger *slog.Logger) *aggregation.SpanRollups {
	if !cfg.SpanRollup.Enabled {
		logger.Info("span rollups are off (SPANBARN_SPAN_ROLLUPS=0)")
		return nil
	}
	return aggregation.NewSpanRollups(w, aggregation.SpanRollupConfig{
		MaxNames:       cfg.SpanRollup.MaxNames,
		MaxServices:    cfg.SpanRollup.MaxServices,
		MaxEdgeTargets: cfg.SpanRollup.EdgeMaxTargets,
		HTTPStatus:     cfg.SpanRollup.HTTPStatus,
	}, logger)
}

// applySpanRollupReads lets q read span_rollups as the config says.
func applySpanRollupReads(q *service.QueryService, cfg config.Config) {
	q.SetSpanRollupReads(service.SpanRollupReads{Enabled: cfg.SpanRollup.Reads, HTTPStatus: cfg.SpanRollup.HTTPStatus})
}

// newSpanRollupCompactor builds the compactor that turns 5-minute span rollups
// into hours and days. Retention deletes a span rollup tier only as far as this
// has compacted it.
func newSpanRollupCompactor(repo spanrollup.Repository, cfg config.Config, logger *slog.Logger) *spanrollup.Compactor {
	return spanrollup.New(repo, spanrollup.Config{
		BucketsPerPass: cfg.Retention.CompactBucketsPerPass,
		Disabled:       !cfg.SpanRollup.Enabled,
	}, logger)
}

// flushSpanRollupsOnStop writes the span rollups and edges still in memory
// once the redis worker has stopped feeding them and before the schedulers
// stop.
func flushSpanRollupsOnStop(r *aggregation.SpanRollups, logger *slog.Logger) {
	if r == nil {
		return
	}
	if err := r.Flush(); err != nil {
		logger.Error("final span rollup flush failed", "error", err)
	}
}
