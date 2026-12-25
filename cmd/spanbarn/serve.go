package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/api"
	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/forward"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
	"github.com/wiebe-xyz/spanbarn/internal/writescheduler"
)

// spoolShutdownTimeout bounds forwardSpoolOnShutdown. The reader's grace
// period is 30s, and shutdownHTTP can take 10s of it.
const spoolShutdownTimeout = 10 * time.Second

// newHTTPServer builds the http.Server every serving mode uses.
func newHTTPServer(cfg config.Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:         cfg.Server.Addr,
		Handler:      handler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
}

// listenAsync starts httpServer in the background and returns the channel that
// receives its terminal error.
func listenAsync(httpServer *http.Server, logger *slog.Logger, msg string) chan error {
	errCh := make(chan error, 1)
	go func() {
		logger.Info(msg, "addr", httpServer.Addr)
		errCh <- httpServer.ListenAndServe()
	}()
	return errCh
}

// waitForShutdown blocks until ctx is cancelled (done=false, graceful path) or
// the server stops on its own (done=true, with err unless it was a clean close).
func waitForShutdown(ctx context.Context, errCh <-chan error, logger *slog.Logger, msg string) (done bool, err error) {
	select {
	case <-ctx.Done():
		logger.Info(msg)
		return false, nil
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return true, err
		}
		return true, nil
	}
}

// shutdownHTTP gracefully stops httpServer within 10 seconds.
func shutdownHTTP(httpServer *http.Server, logger *slog.Logger, errMsg string) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error(errMsg, "error", err)
	}
}

// stoppedWhileWaiting reports whether err only says that the process was told
// to stop (SIGTERM, interrupt) while it waited for the write queue. That is the
// orchestrator ending the pod during a rollout, not a failure: the caller
// returns nil, so the exit code is 0 and no "fatal" error is reported.
func stoppedWhileWaiting(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() != nil && errors.Is(err, context.Canceled)
}

// startGRPC serves the gRPC ingest endpoint when cfg.GRPCAddr is set.
func startGRPC(ctx context.Context, cfg config.Config, wg *sync.WaitGroup, apiServer *api.Server, logger *slog.Logger) {
	if cfg.Server.GRPCAddr == "" {
		return
	}
	grpcSrv := api.NewGRPCServer(apiServer, logger)
	safeGo("grpc", wg, func() {
		if err := grpcSrv.ListenAndServe(ctx, cfg.Server.GRPCAddr); err != nil {
			logger.Error("grpc error", "error", err)
		}
	})
}

// drainTraceBuffer forwards sampled traces from the buffer into the ingest
// handler until closeTraceBuffer closes the buffer. The returned channel
// closes once the last of them is in the handler.
func drainTraceBuffer(wg *sync.WaitGroup, buf *tracebuffer.TraceBuffer, handler *ingest.Handler) <-chan struct{} {
	drained := make(chan struct{})
	safeGo("trace-buffer-drain", wg, func() {
		defer close(drained)
		for spans := range buf.Out {
			for _, rec := range spans {
				handler.Enqueue(rec)
			}
		}
	})
	return drained
}

// traceDrainSlack is how long past the root grace closeTraceBuffer lets the
// buffer drain in order before it decides the rest at once.
const traceDrainSlack = 5 * time.Second

// closeTraceBuffer decides every trace still in the buffer and waits until the
// kept ones are in the ingest handler. The traces go in the order they come
// due, over at most the root grace, so a rollout shows no burst (#451). Call
// it after the servers stop taking spans and before handler.Stop, which writes
// the handler's queue to the spool.
func closeTraceBuffer(buf *tracebuffer.TraceBuffer, drained <-chan struct{}, logger *slog.Logger) {
	res := buf.Drain(time.Now().Add(buf.RootGrace() + traceDrainSlack))
	<-drained
	logger.Info("trace buffer flushed on shutdown",
		"traces", res.Traces, "spans", res.Spans, "kept_spans", res.Kept)
}

// forwardSpoolOnShutdown publishes what the reader's spool still holds. Run
// has stopped by now, and the spool goes with the pod.
func forwardSpoolOnShutdown(fwd *forward.RedisForwarder, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), spoolShutdownTimeout)
	defer cancel()
	n, err := fwd.Drain(ctx)
	if err != nil {
		logger.Warn("spool not fully forwarded on shutdown, the rest is lost with the pod",
			"forwarded_spans", n, "error", err)
		return
	}
	logger.Info("spool forwarded on shutdown", "spans", n)
}

// newQueryCache builds the dashboard query cache backed by Redis when
// configured and reachable, otherwise in memory. verbose adds the success logs
// standalone mode emits.
func newQueryCache(cfg config.Config, logger *slog.Logger, verbose bool) *cache.Cache {
	ttl := time.Duration(cfg.Tuning.CacheTTLSeconds) * time.Second
	var store cache.Store
	if cfg.Tuning.RedisURL != "" {
		rs, cacheErr := cache.NewRedisStore(cfg.Tuning.RedisURL)
		if cacheErr != nil {
			logger.Info("redis cache unavailable, using in-memory cache", "error", cacheErr)
			store = cache.NewMemoryStore()
		} else {
			store = rs
			if verbose {
				logger.Info("redis cache enabled", "ttl", ttl)
			}
		}
	} else {
		store = cache.NewMemoryStore()
		if verbose {
			logger.Info("in-memory cache enabled", "ttl", ttl)
		}
	}
	return cache.New(store, ttl)
}

// staticKeyHash returns the SHA-256 of the configured static API key.
func staticKeyHash(cfg config.Config) string {
	if cfg.Auth.APIKeySHA256 == "" && cfg.Auth.APIKey != "" {
		return auth.HashKey(cfg.Auth.APIKey)
	}
	return cfg.Auth.APIKeySHA256
}

// applyQueryTimeout sets the configured per-query timeout on repo.
func applyQueryTimeout(repo *repository.Repository, cfg config.Config) {
	if cfg.Tuning.QueryTimeoutSeconds > 0 {
		repo.SetQueryTimeout(time.Duration(cfg.Tuning.QueryTimeoutSeconds) * time.Second)
	}
}

// openWriteRepo opens the write handles (one single-connection handle per
// file), runs migrations and returns the repository on top of them.
func openWriteRepo(cfg config.Config, logger *slog.Logger) (*engine.Storage, *repository.Repository, error) {
	store, err := engine.OpenStorage(context.Background(), cfg.Storage.DBPath, engine.StorageOptions{
		CacheMB:       cfg.SQLite.CacheMB,
		MmapMB:        cfg.SQLite.MmapMB,
		AttachCacheMB: cfg.SQLite.ROCacheMB,
		AttachMmapMB:  cfg.SQLite.ROMmapMB,
		CutOver:       true,
		Shards:        shardRetention(cfg),
		Logger:        logger,

		CompactMain:             cfg.Storage.CompactMainOnStart,
		CompactMainMaxLiveBytes: int64(cfg.Storage.CompactMainMaxLiveMB) << 20,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}
	logger.Info("storage", "path", cfg.Storage.DBPath, "spans_file", store.Split(),
		"mmap_mb", cfg.SQLite.MmapMB, "attach_mmap_mb", cfg.SQLite.ROMmapMB)
	repo := repository.ForStorage(store)
	applyQueryTimeout(repo, cfg)
	applySpanAttrIndex(repo, cfg, logger)
	return store, repo, nil
}

// shardRetention returns the retention window of each family the writer
// shards, or nil when SPANBARN_SHARDS is off.
func shardRetention(cfg config.Config) engine.ShardRetention {
	if !cfg.Storage.Shards {
		return nil
	}
	return engine.ShardRetention{
		engine.FamilyLogs:    time.Duration(cfg.Retention.LogHours) * time.Hour,
		engine.FamilyMetrics: time.Duration(cfg.Retention.MetricsDays) * 24 * time.Hour,
		engine.FamilyPrompts: time.Duration(cfg.Retention.PromptDays) * 24 * time.Hour,
	}
}

// checkpointInterval is the time between two WAL checkpoints of one file.
const checkpointInterval = 30 * time.Second

// startCheckpoints runs a WAL checkpoint loop for every file of store. The
// shard manager checkpoints its own files, next to creating them.
//
// The loops tick at evenly spaced offsets. All files share one disk, and with
// every loop on the same tick their fsyncs queue behind each other: 61% of the
// production writer's slow writes over 30 hours on 2026-10-29 and 10-30 started
// in the same 3s of the 30s period, whatever their op or row count (#431, #370).
func startCheckpoints(ctx context.Context, wg *sync.WaitGroup, store *engine.Storage, logger *slog.Logger) {
	handles := store.Handles()
	loops := len(handles)
	if store.Shards != nil {
		loops++
	}
	for i, h := range handles {
		safeGo("wal-checkpoint", wg, func() {
			if waitOffset(ctx, checkpointOffset(i, loops)) {
				h.RunPeriodicCheckpoint(ctx, checkpointInterval, logger)
			}
		})
	}
	if store.Shards != nil {
		safeGo("shard-manager", wg, func() {
			if waitOffset(ctx, checkpointOffset(loops-1, loops)) {
				store.Shards.Run(ctx, checkpointInterval)
			}
		})
	}
}

// checkpointOffset is how long loop i of loops waits before its first interval
// starts.
func checkpointOffset(i, loops int) time.Duration {
	return checkpointInterval * time.Duration(i) / time.Duration(loops)
}

// waitOffset waits for offset and reports whether the loop should run: false
// when ctx ended first.
func waitOffset(ctx context.Context, offset time.Duration) bool {
	if offset <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(offset)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// startWriteSchedulers gives every file of store its own write scheduler:
// writes to different files do not wait on each other.
func startWriteSchedulers(ctx context.Context, wg *sync.WaitGroup, store *engine.Storage, repo *repository.Repository, logger *slog.Logger) {
	main := writescheduler.New()
	main.SetLogger(logger)
	repo.SetWriteScheduler(main)
	safeGo("write-scheduler", wg, func() { main.Run(ctx) })
	if store.Spans != nil {
		spans := writescheduler.New()
		spans.SetLogger(logger)
		repo.SetFamilyWriter(engine.FamilySpans, store.Spans.DB, spans)
		safeGo("write-scheduler-spans", wg, func() { spans.Run(ctx) })
	}
	if store.Shards != nil {
		for _, f := range store.Shards.Families() {
			s := writescheduler.New()
			s.SetLogger(logger)
			store.Shards.SetScheduler(f, s)
			safeGo("write-scheduler-"+f.String(), wg, func() { s.Run(ctx) })
		}
	}
}

// openReadDB opens the read-only handle dashboard reads use.
func openReadDB(cfg config.Config) (*engine.DB, error) {
	return engine.OpenReadDB(cfg.Storage.DBPath, cfg.SQLite.ROCacheMB, cfg.SQLite.ROMmapMB)
}

// openQueryRepo opens the read-only DB used for dashboard reads.
func openQueryRepo(cfg config.Config) (*engine.DB, *repository.Repository, error) {
	roDB, err := openReadDB(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("open read-only database: %w", err)
	}
	queryRepo := repository.NewRepository(roDB.DB)
	applyQueryTimeout(queryRepo, cfg)
	return roDB, queryRepo, nil
}

// startShardReaders gives repo a read pool per time-sharded family, refreshed
// from the shards table so new shards show up within the interval. A family
// without shards keeps reading through db. Close the result after the
// goroutines in wg have stopped.
func startShardReaders(ctx context.Context, wg *sync.WaitGroup, cfg config.Config, db *engine.DB, repo *repository.Repository, logger *slog.Logger) *engine.ShardReaders {
	rs := engine.NewShardReaders(db.DB, cfg.Storage.DBPath, cfg.SQLite.ROCacheMB, cfg.SQLite.ROMmapMB, logger)
	repo.SetShardReaders(rs)
	safeGo("shard-readers", wg, func() { rs.Run(ctx, 30*time.Second) })
	return rs
}

// registerQueueDepthGauges exposes the write queue depths as self-metrics.
func registerQueueDepthGauges(ctx context.Context, rec *selfmetrics.Recorder, q *queue.RedisQueue) {
	for _, lbl := range []string{"spans", "metrics", "logs"} {
		lbl := lbl
		rec.RegisterGauge("spanbarn.queue.depth", map[string]string{"queue": lbl}, func() float64 {
			return float64(q.Depths(ctx)[lbl])
		})
	}
	// A queue Redis at its maxmemory refuses every claim, so the backlog stops
	// draining. The percentage lets a board or alert rule fire well before that.
	rec.RegisterGauge("spanbarn.queue.memory_used_bytes", nil, func() float64 {
		used, _, _ := q.MemoryUse(ctx)
		return float64(used)
	})
	rec.RegisterGauge("spanbarn.queue.memory_max_bytes", nil, func() float64 {
		_, max, _ := q.MemoryUse(ctx)
		return float64(max)
	})
	rec.RegisterGauge("spanbarn.queue.memory_used_pct", nil, func() float64 {
		used, max, ok := q.MemoryUse(ctx)
		if !ok || max <= 0 {
			return 0
		}
		return 100 * float64(used) / float64(max)
	})
}
