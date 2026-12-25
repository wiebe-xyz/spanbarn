package worker

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/observability"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/sampling"
)

// StagingReader is the flusher's READ access. It MUST be backed by the
// read-only DB connection: ReadyStagingTraceIDs runs a GROUP-BY scan over
// spans_staging that is slow and I/O-bound, and if it ran on the single write
// connection it would hold that connection and block every write — the exact
// self-inflicted "wedge" the goroutine dump revealed.
type StagingReader interface {
	ReadyStagingTraceIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error)
	ReadyNewestStagingTraceIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error)
	GetStagingSpansByTraceIDs(ctx context.Context, traceIDs []string) ([]repository.Span, error)
	CountStagingRows(ctx context.Context) (int64, error)
	// OldestStagingIngestedAt is the ingest time of the oldest staged row, zero
	// when staging is empty. It reads one row from the head of the table.
	OldestStagingIngestedAt(ctx context.Context) (time.Time, error)
	// NewestSummaryIngestedAt is the ingest time of the newest trace in trace
	// search, zero when there is none.
	NewestSummaryIngestedAt(ctx context.Context) (time.Time, error)
}

// StagingRepository is the flusher's WRITE access (routes through the write
// scheduler / single writer connection).
type StagingRepository interface {
	CommitStagingFlush(ctx context.Context, traceIDs []string, interesting []repository.Span) error
	CommitStagingTracePart(ctx context.Context, key repository.TraceKey, stagedIDs []int64, interesting []repository.Span, refresh bool) error
	DeleteStagingOlderThan(ctx context.Context, cutoff time.Time) (map[int64]int64, error)
	InsertPromptRecords(records []repository.PromptRecord) error
}

// StagingFlusherConfig tunes the flush and GC loops.
type StagingFlusherConfig struct {
	Window        time.Duration // a trace is flushed once its oldest staged span is this old
	FlushInterval time.Duration // how often to look for ready traces
	GCInterval    time.Duration // how often the hard-age backstop runs
	MaxAge        time.Duration // staging rows older than this may be dropped, once the volume is at DropAtDiskUsed
	// DiskUsed reads how full the volume is, 0 to 1. Nil means the age backstop
	// always runs. Unprocessed rows are spans nobody has stored yet, so a
	// volume with room keeps them for the flush to catch up on.
	DiskUsed func(ctx context.Context) (float64, bool)
	// WALBytes reads the size of the write-ahead log files. At PauseAtWALBytes
	// the flush waits for a checkpoint to truncate them. Nil disables the gate.
	WALBytes        func(ctx context.Context) (int64, bool)
	PauseAtWALBytes int64         // default DefaultPauseAtWALBytes
	MaxWALPause     time.Duration // default DefaultMaxWALPause
	DropAtDiskUsed  float64       // volume fraction at which rows past MaxAge are dropped (default 0.90)
	BatchTraces     int           // max ready traces processed per flush transaction
	SlowThresholdUs int64         // classification: spans slower than this make a trace interesting
	BoringRetention time.Duration // sampled-boring spans are stamped expires_at = ingested + this
}

// StagingFlusher moves complete traces out of spans_staging: it feeds every span
// to the accumulator, classifies whole traces, stores only the interesting ones
// in the indexed spans table, and deletes the processed rows — with a hard-age GC
// backstop so staging can never grow without bound.
type StagingFlusher struct {
	reader       StagingReader     // reads on the read-only connection
	repo         StagingRepository // writes through the write scheduler
	accumulator  SpanAccumulator
	boringPolicy BoringPolicyReader
	floor        *sampling.MinuteFloor
	hourFloor    *sampling.MinuteFloor
	cfg          StagingFlusherConfig
	logger       *slog.Logger

	flushedRows    atomic.Int64 // staged rows moved out of staging, cumulative
	storedRows     atomic.Int64 // of those, spans stored in the indexed table
	lastRate       time.Time    // when the flush rate was last logged
	lastFlushed    int64
	lastStored     int64
	oldestAgeSec   atomic.Int64 // age of the oldest staged row at the last GC pass
	lastBacklog    time.Time    // when the backlog alert last logged
	lastWALPause   time.Time    // when the WAL pause last logged
	walPausedSince time.Time    // when the log first read over the limit, zero under it
}

// NewStagingFlusher creates a flusher. reader MUST be the read-only connection so
// its staging scans never contend with the single writer connection; repo is the
// writer used for the atomic move+delete and GC.
func NewStagingFlusher(reader StagingReader, repo StagingRepository, cfg StagingFlusherConfig, logger *slog.Logger) *StagingFlusher {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Window <= 0 {
		cfg.Window = 90 * time.Second
	}
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = 10 * time.Second
	}
	if cfg.GCInterval <= 0 {
		cfg.GCInterval = time.Minute
	}
	if cfg.MaxAge <= 0 {
		cfg.MaxAge = 15 * time.Minute
	}
	if cfg.DropAtDiskUsed <= 0 {
		cfg.DropAtDiskUsed = 0.90
	}
	if cfg.PauseAtWALBytes <= 0 {
		cfg.PauseAtWALBytes = DefaultPauseAtWALBytes
	}
	if cfg.MaxWALPause <= 0 {
		cfg.MaxWALPause = DefaultMaxWALPause
	}
	if cfg.BatchTraces <= 0 {
		cfg.BatchTraces = 200
	}
	return &StagingFlusher{reader: reader, repo: repo, cfg: cfg, logger: logger}
}

// maxFlushIterationsPerTick caps how many BatchTraces batches a single flush tick
// processes before yielding, so the flush loop always returns to let the GC and
// the span-staging inserts get the single connection.
const maxFlushIterationsPerTick = 8

func (f *StagingFlusher) SetAccumulator(a SpanAccumulator)        { f.accumulator = a }
func (f *StagingFlusher) SetBoringPolicy(p BoringPolicyReader)    { f.boringPolicy = p }
func (f *StagingFlusher) SetMinuteFloor(fl *sampling.MinuteFloor) { f.floor = fl }

// SetHourFloor wires in the hourly rarity floor. Nil disables the tier.
func (f *StagingFlusher) SetHourFloor(fl *sampling.MinuteFloor) { f.hourFloor = fl }

// Run flushes ready traces and GCs the staging table until ctx is cancelled. The
// GC runs in its own goroutine so a busy flush loop can never starve it — that is
// what guarantees spans_staging stays bounded even under sustained overload.
func (f *StagingFlusher) Run(ctx context.Context) {
	observability.SafeGo("staging-gc", nil, func() { f.gcLoop(ctx) })
	f.flushLoop(ctx)
}

func (f *StagingFlusher) flushLoop(ctx context.Context) {
	t := time.NewTicker(f.cfg.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if !f.flushTick(ctx) {
				return
			}
		}
	}
}

func (f *StagingFlusher) gcLoop(ctx context.Context) {
	t := time.NewTicker(f.cfg.GCInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.gcOnce(ctx)
		}
	}
}

// flushOnce processes up to BatchTraces ready traces and returns how many it
// handled (0 means nothing was ready).
func (f *StagingFlusher) flushOnce(ctx context.Context) (int, error) {
	return f.flushFrom(ctx, f.reader.ReadyStagingTraceIDs)
}

// flushFrom is flushOnce over the ready traces that pick returns.
func (f *StagingFlusher) flushFrom(ctx context.Context, pick func(context.Context, time.Time, int) ([]string, error)) (int, error) {
	cutoff := time.Now().Add(-f.cfg.Window)
	traceIDs, err := pick(ctx, cutoff, f.cfg.BatchTraces)
	if err != nil {
		return 0, err
	}
	if len(traceIDs) == 0 {
		return 0, nil
	}

	spans, err := f.reader.GetStagingSpansByTraceIDs(ctx, traceIDs)
	if err != nil {
		return 0, err
	}

	// A reclaimed queue batch can stage the same spans twice. Only one copy is
	// classified, stored and counted; every staged row still leaves staging.
	spans, replayed := dropReplayedSpans(spans)

	interesting := classifySpansForStorage(spans, f.cfg.SlowThresholdUs, f.cfg.BoringRetention, f.boringPolicy, f.floor, f.hourFloor)

	// Move the traces in chunks of whole traces, one job each, so no job holds
	// the spans writer for the whole batch. Every span (boring included) still
	// reaches the accumulator, chunk by chunk as each one commits.
	for _, c := range stagingChunks(traceIDs, spans, interesting, stagingChunkRows) {
		c.addReplayedRows(replayed)
		if err := f.commitChunk(ctx, c); err != nil {
			return 0, err
		}
	}
	f.logger.Debug("staging flush", "traces", len(traceIDs), "spans", len(spans), "stored", len(interesting))
	return len(traceIDs), nil
}

// gcOnce reports staging depth and age, and drops rows older than MaxAge when
// the volume is nearly full. Rows past MaxAge are unprocessed spans; with room
// on the volume they stay for the flush to catch up, and the log says how old
// the oldest is. At DropAtDiskUsed they go, oldest first in small batches, and
// the log names how many spans of each project were lost.
func (f *StagingFlusher) gcOnce(ctx context.Context) {
	if f.dropAllowed(ctx) {
		perProject, err := f.repo.DeleteStagingOlderThan(ctx, time.Now().Add(-f.cfg.MaxAge))
		if err != nil {
			if ctx.Err() == nil {
				f.logger.Error("staging gc error", "error", err)
			}
			return
		}
		if len(perProject) > 0 {
			f.logger.Error("staging gc dropped unprocessed spans older than max age, the volume is nearly full",
				"spans_by_project", perProject, "max_age", f.cfg.MaxAge.String(), "disk_drop_fraction", f.cfg.DropAtDiskUsed)
		}
	}
	n, err := f.reader.CountStagingRows(ctx)
	if err != nil {
		return
	}
	attrs := []any{"rows", n}
	if oldest, err := f.reader.OldestStagingIngestedAt(ctx); err == nil {
		age := time.Duration(0)
		if !oldest.IsZero() {
			age = time.Since(oldest)
		}
		f.oldestAgeSec.Store(int64(age.Seconds()))
		attrs = append(attrs, "oldest_age_s", int64(age.Seconds()))
		f.alertBacklog(ctx, age, n)
	}
	attrs = append(attrs, f.flushRate()...)
	f.logger.Info("staging depth", attrs...)
}

// OldestStagingAgeSeconds is how long the oldest staged span has waited at the
// last GC pass, 0 when staging was empty. A span is visible in trace search
// only after the flush moved it out of staging, so this is how stale search can
// be.
func (f *StagingFlusher) OldestStagingAgeSeconds() float64 { return float64(f.oldestAgeSec.Load()) }

// BacklogAlertAfter is how long the oldest staged span may wait before the
// flusher logs an ERROR (which reaches BugBarn), and the interval it repeats at.
const (
	BacklogAlertAfter    = 30 * time.Minute
	backlogAlertInterval = 10 * time.Minute
)

// alertBacklog logs an ERROR when the oldest staged span has waited longer than
// BacklogAlertAfter: its spans are missing from trace search. The line says how
// old the newest searchable trace is and how many rows wait, because the flush
// also takes the newest rows, so search can be current while old spans wait. On
// 2026-12-23 search showed nothing newer than 15:48 UTC for six hours and
// nothing said so.
func (f *StagingFlusher) alertBacklog(ctx context.Context, age time.Duration, rows int64) {
	if age < BacklogAlertAfter || time.Since(f.lastBacklog) < backlogAlertInterval {
		return
	}
	f.lastBacklog = time.Now()
	attrs := []any{"rows_waiting", rows, "oldest_waiting_min", int(age.Minutes()),
		"limit_min", int(BacklogAlertAfter.Minutes())}
	if newest, err := f.reader.NewestSummaryIngestedAt(ctx); err == nil && !newest.IsZero() {
		attrs = append(attrs, "newest_searchable_age_min", int(time.Since(newest).Minutes()))
	}
	f.logger.Error("staging backlog: spans older than the alert limit are not in trace search yet", attrs...)
}

// FlushedRows is the staged rows the flush has moved out of staging since start.
func (f *StagingFlusher) FlushedRows() float64 { return float64(f.flushedRows.Load()) }

// StoredRows is the spans the flush has stored in the indexed table since start.
func (f *StagingFlusher) StoredRows() float64 { return float64(f.storedRows.Load()) }

// flushRate returns log attributes with the rows moved and stored per second
// since the last call, so a log line says whether the flush keeps up with the
// rows arriving (compare with the depth in the same line). The first call has
// no interval to measure and returns nothing.
func (f *StagingFlusher) flushRate() []any {
	now, flushed, stored := time.Now(), f.flushedRows.Load(), f.storedRows.Load()
	prev, prevFlushed, prevStored := f.lastRate, f.lastFlushed, f.lastStored
	f.lastRate, f.lastFlushed, f.lastStored = now, flushed, stored
	secs := now.Sub(prev).Seconds()
	if prev.IsZero() || secs <= 0 {
		return nil
	}
	return []any{
		"flushed_rows_per_s", float64(flushed-prevFlushed) / secs,
		"stored_rows_per_s", float64(stored-prevStored) / secs,
	}
}

// dropAllowed reports whether rows past MaxAge may be dropped now: always when
// no disk reading is wired in, otherwise only at DropAtDiskUsed. A reading that
// cannot be taken keeps the rows.
func (f *StagingFlusher) dropAllowed(ctx context.Context) bool {
	if f.cfg.DiskUsed == nil {
		return true
	}
	used, ok := f.cfg.DiskUsed(ctx)
	return ok && used >= f.cfg.DropAtDiskUsed
}
