package retention

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

var tracer = otel.Tracer("spanbarn/retention")

const (
	defaultBatchSize = 5000
	// maxSpansPerCycle caps how many spans each RunOnce call will aggregate and
	// delete. Keeping cycles short prevents long write-lock holds that starve
	// the span-insert path. Any backlog beyond this cap is picked up on the
	// next tick.
	maxSpansPerCycle = 50_000
	// largeBacklogWarn is the span count above which we emit a warning so
	// operators know the table has grown unexpectedly large.
	largeBacklogWarn = 1_000_000
	// backlogCountBudget is how long the count behind that warning may run. It
	// blocks the WAL truncate while it does, and only a log line depends on it.
	backlogCountBudget = 10 * time.Second
	// maxPromptRowsPerCycle caps the prompt records one cycle deletes. The rows
	// are several KB each, and the first cycle after this window was introduced
	// faces weeks of backlog; draining that in one call would hold the cycle open
	// instead of letting it re-measure the disk and run the other deletes.
	maxPromptRowsPerCycle = 20_000
)

// RetentionWorker manages span lifecycle: copy error, slow and durable spans to
// error_samples, and delete data past its retention window. It never writes
// aggregates: a span was counted when it was ingested (#367).
type RetentionWorker struct {
	// repo is the full repository; phases holds the narrow view each phase calls
	// through, so a changed method signature fails to compile at the phase.
	repo   Repository
	phases repoPhases
	cfg    Config
	logger *slog.Logger

	// warnObsoleteFullHours keeps the retention_full_hours deprecation notice to
	// one line per process instead of one per cycle.
	warnObsoleteFullHours sync.Once
	// warnNoAutoVacuum likewise keeps the auto_vacuum=NONE warning to one line.
	warnNoAutoVacuum sync.Once

	// ballast is the reserved space surrendered during emergency eviction.
	ballast     *engine.Ballast
	ballastOnce sync.Once
	// passBudget overrides reclaimPassBudget; zero means the default.
	passBudget time.Duration

	// pressured is set when the last cycle found the volume critical, so Run
	// tightens its interval instead of waiting a full period to look again.
	pressured atomic.Bool

	// stats backs Stats(), which the storage self-metrics read.
	stats statsState

	// slow caps how many slow-only traces each operation copies per hour.
	slow slowSampler

	// stalls remembers which compaction tiers were last reported stalled.
	stalls stallState

	// afterBatch, set only by tests, runs after each drain batch.
	afterBatch func()
}

// NewRetentionWorker creates a new retention worker.
func NewRetentionWorker(repo Repository, cfg Config, logger *slog.Logger) *RetentionWorker {
	w := &RetentionWorker{
		cfg:    cfg.withDefaults(),
		logger: logger,
	}
	w.bind(repo)
	return w
}

// pressuredInterval is how often retention re-checks while the volume is
// critical. A five-minute wait is fine when there is room; when the disk is
// filling it is most of the margin.
const pressuredInterval = 30 * time.Second

// nextInterval returns how long to wait before the next cycle: the configured
// period normally, a much shorter one while the volume is under pressure.
func (w *RetentionWorker) nextInterval() time.Duration {
	if w.pressured.Load() && w.cfg.Interval > pressuredInterval {
		return pressuredInterval
	}
	return w.cfg.Interval
}

// Run starts the retention loop, ticking at cfg.Interval until ctx is cancelled.
// Under disk pressure it ticks considerably faster — see nextInterval.
func (w *RetentionWorker) Run(ctx context.Context) {
	timer := time.NewTimer(w.cfg.Interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			w.logger.Info("retention worker stopped")
			return
		case <-timer.C:
			w.runWithRetry(ctx, time.Sleep)
			timer.Reset(w.nextInterval())
		}
	}
}

// lockBatch runs fn then sleeps for yield, giving the write scheduler a window
// to drain high-priority writes between retention deletion batches.
func (w *RetentionWorker) lockBatch(ctx context.Context, yield time.Duration, fn func()) {
	fn()
	if w.afterBatch != nil {
		w.afterBatch()
	}
	if yield > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(yield):
		}
	}
}

// retentionAttempts is how many times one tick tries a failing cycle.
const retentionAttempts = 5

// runWithRetry runs a retention cycle, retrying a failure with a growing pause.
// A cycle that still fails after the last attempt deleted nothing it should
// have, so it is logged at error level and reaches BugBarn. A shutdown in the
// middle of a cycle is not a failure and logs nothing at that level.
func (w *RetentionWorker) runWithRetry(ctx context.Context, sleep func(time.Duration)) {
	var lastErr error
	for attempt := 1; attempt <= retentionAttempts; attempt++ {
		if lastErr = w.RunOnce(ctx); lastErr == nil {
			return
		}
		if ctx.Err() != nil {
			w.logger.Info("retention cycle stopped at shutdown", "attempt", attempt)
			return
		}
		w.logger.Warn("retention cycle attempt failed", "attempt", attempt, "error", lastErr)
		sleep(time.Duration(attempt*attempt) * time.Second)
	}
	w.logger.Error("retention cycle failed, will retry next tick", "error", lastErr)
}

// cycleCutoffs holds the age cutoffs of one retention cycle.
type cycleCutoffs struct {
	now         time.Time
	interesting time.Time
	errors      time.Time
	exemplars   time.Time
	aggregates  time.Time
	metrics     time.Time
	logs        time.Time
	errorLogs   time.Time
	prompts     time.Time
}

func newCycleCutoffs(now time.Time, cfg Config) cycleCutoffs {
	return cycleCutoffs{
		now:         now,
		interesting: winInteresting.cutoff(now, cfg),
		errors:      winErrors.cutoff(now, cfg),
		exemplars:   winExemplars.cutoff(now, cfg),
		aggregates:  winAggregates.cutoff(now, cfg),
		metrics:     winMetrics.cutoff(now, cfg),
		logs:        winLogs.cutoff(now, cfg),
		errorLogs:   winErrorLogs.cutoff(now, cfg),
		prompts:     winPrompts.cutoff(now, cfg),
	}
}

// RunOnce executes a single retention cycle:
//  1. Fetch spans older than full_retention_hours in batches, sample errors, delete
//  2. Delete old error_samples and aggregates
//
// Each cycle is capped at maxSpansPerCycle deletions to keep write-lock hold
// times short. If the cap is reached, backlog_remains is logged so operators
// know the next tick will continue draining.
func (w *RetentionWorker) RunOnce(ctx context.Context) error {
	ctx, span := tracer.Start(ctx, "retention.cycle")
	defer span.End()
	ctx, calls := engine.WithStatementCounts(ctx)

	now := time.Now().UTC()
	cfg := w.applyDiskPressure(ctx, w.effectiveConfig())
	c := newCycle(cfg, now, span)

	w.reportRollupStalls(ctx, now)

	w.warnOnLargeBacklog(ctx, c.cut.interesting)
	err := ctx.Err()
	if err == nil {
		err = w.runPhases(ctx, c)
	}
	if err != nil {
		if stopped(err) {
			span.SetAttributes(cancelledAttr)
		}
		return err
	}

	span.SetAttributes(c.stats.attributes()...)
	span.SetAttributes(calls.Attributes()...)
	w.logger.Info("retention cycle complete", c.stats.logArgs()...)
	w.recordCycle(&c.stats)
	return nil
}

// warnOnLargeBacklog counts spans pending deletion and warns if the backlog is
// unexpectedly large. The count stops just past largeBacklogWarn.
func (w *RetentionWorker) warnOnLargeBacklog(ctx context.Context, cutoff time.Time) {
	ctx, cancel := context.WithTimeout(ctx, backlogCountBudget)
	defer cancel()
	pending, err := w.phases.spans.CountSpansOlderThan(ctx, cutoff, largeBacklogWarn+1)
	if err != nil {
		w.logger.Warn("retention: count pending spans failed", "error", err)
		return
	}
	w.logger.Info("retention: pending spans", "count", pending)
	if pending > largeBacklogWarn {
		w.logger.Warn("retention: large backlog detected, drain will span multiple cycles",
			"pending_spans", pending, "per_cycle_cap", maxSpansPerCycle)
	}
}

// drainOldSpans samples and deletes all old spans (error/slow included),
// capped at maxSpansPerCycle total to bound write-lock hold time. The write
// mutex is held only for the duration of one batch, then released for
// cfg.BatchYield so the span-insert worker can drain the Redis queue.
func (w *RetentionWorker) drainOldSpans(ctx context.Context, c *cycle) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		batch, err := w.phases.spans.GetSpansForAggregation(c.cut.interesting, defaultBatchSize)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}

		var batchErr error
		w.lockBatch(ctx, c.cfg.BatchYield, func() {
			batchErr = w.sampleAndDeleteInParts(ctx, c, batch)
		})
		if batchErr != nil {
			markOutcome(c.span, batchErr)
			return batchErr
		}
		if len(batch) < defaultBatchSize {
			return nil
		}
		if c.stats.spansDeleted >= maxSpansPerCycle {
			c.stats.backlogRemains = true
			return nil
		}
	}
}

// sampleAndDelete copies the error, slow and durable spans of one batch to
// error_samples (slow ones up to the cap in slow_samples.go) and deletes the
// batch. A durable span is one the ingest floor kept as an operation's clean
// example; copying it keeps that trace readable until the error cutoff, matching
// its trace summary. A span that is both error/slow and durable is copied once.
func (w *RetentionWorker) sampleAndDelete(ctx context.Context, c *cycle, batch []repository.Span) error {
	st := &c.stats
	samples, skipped := w.samplesOf(c.cfg, batch)
	st.slowSamplesSkipped += skipped
	if len(samples) > 0 {
		if err := w.phases.spans.InsertErrorSamples(samples); err != nil {
			return err
		}
		st.errorsSampled += int64(len(samples))
	}

	maxID := batch[0].ID
	for _, s := range batch[1:] {
		if s.ID > maxID {
			maxID = s.ID
		}
	}
	deleted, err := w.phases.spans.DeleteSpansByMaxIDRefreshing(ctx, maxID)
	if err != nil {
		return err
	}
	st.spansDeleted += deleted
	w.logger.Info("retention: batch deleted", "deleted", deleted, "cycle_total", st.spansDeleted)
	return nil
}

// purgeSpanDerived deletes the data derived from spans once it ages out:
// boring spans, trace summaries, error samples, aggregates, metrics and rollups.
func (w *RetentionWorker) purgeSpanDerived(ctx context.Context, c *cycle) error {
	var err error
	cut, st := c.cut, &c.stats

	// Fast boring-span cleanup: delete sampled-boring spans whose stamped
	// expires_at has passed. Classification writes expires_at (= ingested_at +
	// boring retention) at storage time, so this is a bounded seek of the partial
	// idx_spans_expires index — it no longer scans the table classifying by
	// status/duration_us (which had wedged the writer for 30s+).
	if st.boringDeleted, err = w.phases.spans.DeleteExpiredBoringSpans(ctx, cut.now); err != nil {
		return err
	}

	// Release the error exemplars whose window has ended first, so the deletes
	// below take their summaries and error samples in this same cycle.
	if st.exemplarsPruned, err = w.phases.spans.PruneErrorExemplars(ctx, cut.exemplars); err != nil {
		return err
	}

	// Clean up trace_summaries in lockstep with the spans they describe: early
	// for boring-sampled traces (stamped expires_at), then non-error at the
	// interesting cutoff, and error or durable traces at the error cutoff
	// (matching error_samples, which holds their spans), so the trace list drops
	// rows exactly when its spans go. Error exemplars stay until pruned.
	if _, err := w.phases.spans.DeleteExpiredTraceSummaries(ctx, cut.now); err != nil {
		return err
	}
	if _, err := w.phases.spans.DeleteTraceSummariesOlderThan(ctx, cut.interesting, cut.errors); err != nil {
		return err
	}

	w.backfillTraceStructure(ctx)

	if st.errorSamplesDeleted, err = w.phases.spans.DeleteErrorSamplesOlderThan(ctx, cut.errors); err != nil {
		return err
	}
	if st.aggregatesDeleted, err = w.phases.spans.DeleteAggregatesOlderThan(ctx, cut.aggregates); err != nil {
		return err
	}
	if st.metricsDeleted, err = w.phases.signals.DeleteMetricsOlderThan(ctx, cut.metrics); err != nil {
		return err
	}
	return w.deleteAllRollupTiers(ctx, c, maxRollupRowsPerCycle)
}

// purgeHousekeeping deletes aged logs, prompt records, E2E users and web
// sessions, then enforces the per-project retention caps.
func (w *RetentionWorker) purgeHousekeeping(ctx context.Context, c *cycle) error {
	var err error
	cut, st := c.cut, &c.stats
	if st.logsDeleted, err = w.phases.signals.DeleteLogsOlderThan(ctx, cut.logs, cut.errorLogs); err != nil {
		return err
	}
	if st.promptsDeleted, st.promptBacklogRemains, err = w.phases.signals.DeletePromptRecordsOlderThanLimited(ctx, cut.prompts, maxPromptRowsPerCycle); err != nil {
		return err
	}
	if err := w.expireShards(ctx, c); err != nil {
		return err
	}
	if st.e2eUsersDeleted, err = w.phases.expired.DeleteExpiredE2EUsers(cut.now); err != nil {
		return err
	}
	// Web sessions past their absolute cap are already unusable (the session
	// middleware enforces absolute_expires_at); this prunes the rows.
	if st.webSessionsDeleted, err = w.phases.expired.DeleteExpiredWebSessions(cut.now); err != nil {
		return err
	}
	if st.spanLedgerDeleted, err = w.phases.expired.DeleteExpiredSpanLedger(cut.now); err != nil {
		return err
	}

	// Enforce per-project retention caps (max age in hours and/or max non-error
	// trace count). Only shortens retention; never touches errors, pinned traces,
	// or metrics.
	if st.projectTracesEvicted, err = w.evictPerProjectCaps(ctx, cut.now); err != nil {
		return err
	}
	st.projectLogsDeleted, err = w.evictProjectLogs(ctx, cut.now)
	return err
}

// Per-project retention caps live in project_caps.go; disk-pressure tiering
// lives in pressure.go.
