package retention

import (
	"context"
	"errors"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

const (
	// reclaimRounds bounds the emergency loop. Each round halves the window, so
	// 10 rounds takes a 48h window below 3 minutes — far past any sane floor.
	// A bound matters because the loop is driven by a measurement that a
	// concurrent writer keeps moving.
	reclaimRounds = 10
	// reclaimFloorMinutes is the shortest window the emergency loop will impose.
	// Below this we are deleting telemetry as fast as it arrives, which is a
	// capacity problem no amount of deleting will fix — better to stop, stay
	// loud, and let admission control shed instead.
	reclaimFloorMinutes = 15
	// reclaimPassBudget bounds one emergency pass. A pass that is still over
	// target when it runs out ends, and the next cycle, pressuredInterval
	// later, measures the volume again and carries on.
	reclaimPassBudget = time.Minute
)

// volumeUsed reads the volume now and returns its used share, counting pending
// bytes as free. Every destructive step of a pass asks again: a pass can wait
// many minutes behind other writes, and on 2026-12-24 one carried on from a
// reading taken before the volume was grown. An unmeasured volume reads 0, so
// nothing is deleted on it.
func (w *RetentionWorker) volumeUsed(ctx context.Context, cfg Config, reporter SpaceRepo, pending int64) (float64, error) {
	space, err := reporter.DBSpace(ctx, cfg.DBPath)
	if err != nil || space.VolumeBytes <= 0 {
		return 0, err
	}
	return space.UsedFraction() - float64(pending)/float64(space.VolumeBytes), nil
}

// passDeadline is ctx bounded by the budget of one emergency pass.
func (w *RetentionWorker) passDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	budget := w.passBudget
	if budget <= 0 {
		budget = reclaimPassBudget
	}
	return context.WithTimeout(ctx, budget)
}

// needsReclaim reports whether usage is past the point where shortened windows
// alone are enough and we must actively evict down to a target.
func needsReclaim(used float64, w Watermarks) bool {
	return TierFor(used, w) == TierCritical
}

// ballast returns the worker's reserved-space handle, creating it on first use.
func (w *RetentionWorker) ballastFor(cfg Config) *engine.Ballast {
	w.ballastOnce.Do(func() {
		w.ballast = engine.NewBallast(cfg.DBPath, cfg.BallastBytes)
	})
	return w.ballast
}

// reclaimToTarget drives the volume back under cfg.TargetFraction by evicting
// the oldest raw telemetry, halving the window each round until it fits.
//
// This is the part that actually bounds the database. The tiering in pressure.go
// shortens windows by a fixed factor, which is a guess: if ingest volume rises
// enough, even a quartered window does not fit, and we sail into SQLITE_FULL
// anyway. This loop instead measures, evicts, and measures again — so the cap
// is a size, not a duration.
//
// It releases the ballast first. On a volume at 100% every DELETE fails, since
// committing one is itself a write; handing back the reserve is a metadata
// operation that succeeds regardless and buys exactly the room needed to dig
// out. The ballast is restored once we are back under target.
func (w *RetentionWorker) reclaimToTarget(ctx context.Context, cfg Config) error {
	now, err := w.volumeUsed(ctx, cfg, w.phases.space, 0)
	if err != nil {
		return err
	}
	if !needsReclaim(now, cfg.Watermarks) {
		return nil
	}
	ballast := w.ballastFor(cfg)
	w.releaseBallast(ballast)

	pass, cancel := w.passDeadline(ctx)
	defer cancel()

	target := reclaimTarget(cfg)
	used, pending := w.retireShardsForReclaim(pass, cfg, target)
	res, err := w.evictUntilUnderTarget(pass, cfg, w.phases.space, used, target, pending)
	// The budget running out ends the pass; only a cancelled ctx is a failure.
	res.paused = errors.Is(pass.Err(), context.DeadlineExceeded) && ctx.Err() == nil
	if err != nil && !res.paused {
		return err
	}
	w.reportReclaim(res, target)

	// Restore the reserve so the next emergency has a way out too — but only
	// once we are actually back under target, retiring shards deleted. Re-taking
	// it while still full would just re-create the condition we escaped.
	if !res.paused && res.used <= target && pending == 0 {
		if err := ballast.Ensure(); err != nil {
			w.logger.Warn("retention: could not restore ballast", "error", err)
		}
	}
	return nil
}

// reclaimResult is the outcome of an emergency eviction pass.
type reclaimResult struct {
	used          float64
	rounds        int
	evicted       int64
	windowMinutes int
	paused        bool
}

// reclaimTarget is the volume-used level to evict back down to.
func reclaimTarget(cfg Config) float64 {
	if cfg.TargetFraction <= 0 || cfg.TargetFraction >= 1 {
		return 0.70
	}
	return cfg.TargetFraction
}

// startWindowMinutes is the window the emergency loop starts halving from.
func startWindowMinutes(cfg Config) int {
	if cfg.InterestingRetentionHours <= 0 {
		cfg.InterestingRetentionHours = winInteresting.def
	}
	return int(winInteresting.span(cfg) / time.Minute)
}

// releaseBallast hands the reserve back to the filesystem so the DELETEs below
// have room to commit even on a volume at 100%.
func (w *RetentionWorker) releaseBallast(ballast *engine.Ballast) {
	freed, err := ballast.Release()
	if err != nil {
		w.logger.Warn("retention: could not release ballast", "error", err)
		return
	}
	if freed > 0 {
		w.logger.Warn("retention: released ballast to make room for eviction",
			"freed_bytes", freed, "path", ballast.Path())
	}
}

// evictUntilUnderTarget halves the retention window and evicts, re-measuring
// each round, until the volume is under target or the floor is reached. Each
// measurement counts the pending bytes of retiring shards as free: their
// files go within minutes.
func (w *RetentionWorker) evictUntilUnderTarget(
	ctx context.Context, cfg Config, reporter SpaceRepo, used, target float64, pending int64,
) (reclaimResult, error) {
	res := reclaimResult{used: used, windowMinutes: startWindowMinutes(cfg)}

	configured := res.windowMinutes
	stillShort := func() (bool, error) {
		used, err := w.volumeUsed(ctx, cfg, reporter, pending)
		return used > target, err
	}

	for res.rounds = 0; res.rounds < reclaimRounds && res.used > target && ctx.Err() == nil; res.rounds++ {
		res.windowMinutes = max(res.windowMinutes/2, reclaimFloorMinutes)
		cutoff := time.Now().UTC().Add(-time.Duration(res.windowMinutes) * time.Minute)
		if res.windowMinutes < configured {
			// Error level, so it reaches BugBarn before anything is deleted.
			w.logger.Error("retention: emergency eviction deletes spans younger than the configured retention",
				"configured_minutes", configured,
				"window_minutes", res.windowMinutes,
				"volume_used_pct", int(res.used*100))
		}

		n, err := w.evictOlderThan(ctx, cfg, cutoff, stillShort)
		res.evicted += n
		if err != nil {
			return res, err
		}

		if res.used, err = w.volumeUsed(ctx, cfg, reporter, pending); err != nil {
			return res, err
		}
		w.logger.Warn("retention: emergency eviction round",
			"round", res.rounds+1,
			"window_minutes", res.windowMinutes,
			"rows_evicted", n,
			"volume_used_pct", int(res.used*100),
			"target_pct", int(target*100))

		if res.windowMinutes <= reclaimFloorMinutes {
			break
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
	}
	return res, nil
}

// reportReclaim states the outcome. Reaching the floor while still over target
// means ingest is outrunning eviction — a capacity problem, not a retention
// one — so it is an error rather than a warning.
func (w *RetentionWorker) reportReclaim(res reclaimResult, target float64) {
	fields := []any{
		"volume_used_pct", int(res.used * 100),
		"target_pct", int(target * 100),
		"rounds", res.rounds,
		"rows_evicted", res.evicted,
		"window_minutes", res.windowMinutes,
	}
	if res.paused {
		w.logger.Warn("retention: eviction pass used its budget, the next cycle carries on", fields...)
		return
	}
	if res.used > target {
		w.logger.Error("retention: could not reclaim to target — ingest is outrunning eviction", fields...)
		return
	}
	w.logger.Warn("retention: reclaimed to target", fields...)
}

// evictOlderThan deletes raw telemetry older than cutoff across every table
// that grows with traffic. Errors, aggregates and error logs are left alone for
// the same reason the tiering leaves them alone: they are the evidence an
// operator needs about the incident that caused the pressure.
//
// more is asked before each table, and false ends the eviction there.
func (w *RetentionWorker) evictOlderThan(
	ctx context.Context, cfg Config, cutoff time.Time, more func() (bool, error),
) (int64, error) {
	var total int64
	for _, step := range w.evictionSteps(ctx, cfg, cutoff) {
		short, err := more()
		if err != nil || !short {
			return total, err
		}
		n, err := step()
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// evictionSteps are the deletes of one eviction round, in the order they run.
func (w *RetentionWorker) evictionSteps(ctx context.Context, cfg Config, cutoff time.Time) []func() (int64, error) {
	now := time.Now().UTC()
	return []func() (int64, error){
		func() (int64, error) { return w.phases.spans.DeleteSpansOlderThan(ctx, cutoff) },
		func() (int64, error) { return w.phases.signals.DeleteMetricsOlderThan(ctx, cutoff) },
		func() (int64, error) {
			return w.phases.signals.DeleteLogsOlderThan(ctx, cutoff, winErrorLogs.cutoff(now, cfg))
		},
		func() (int64, error) {
			return w.phases.spans.DeleteTraceSummariesOlderThan(ctx, cutoff, winErrors.cutoff(now, cfg))
		},
		// The 5-minute rollup tier is raw telemetry too, and on a full volume it
		// is usually the largest thing that may legally go — leaving it out is
		// what let this loop grind the span window down to its floor while
		// reporting that ingest was outrunning eviction. Deletion still stops at
		// the compaction watermark, so nothing that has not been summarised is
		// lost, and the coarse tiers are never touched: they are the history the
		// ladder exists to keep.
		func() (int64, error) {
			n, _, err := w.deleteRollupTiers(ctx, TierCritical.Apply(cfg), now, maxRollupRowsPerRound)
			return n, err
		},
		func() (int64, error) {
			n, _, err := w.deleteSpanRollupTiers(ctx, TierCritical.Apply(cfg), now, maxRollupRowsPerRound)
			return n, err
		},
	}
}
