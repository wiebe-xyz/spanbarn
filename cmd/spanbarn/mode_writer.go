package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/aggregation"
	"github.com/wiebe-xyz/spanbarn/internal/alert"
	"github.com/wiebe-xyz/spanbarn/internal/api"
	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/releasemark"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/sampling"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
	"github.com/wiebe-xyz/spanbarn/internal/worker"
)

// runWriterMode drains the Redis write queue, writes spans to SQLite, and runs
// background workers (aggregation, retention, alerts). It also serves the full
// mutation API (POST/PUT/DELETE) and login so that the Traefik ingress rule
// that routes writes to the spanbarn service continues to work.
//
// Startup order:
//  1. Health endpoint starts immediately (k8s probes pass during migrations);
//     /api/v1/ready answers 503 until step 4
//  2. DB open + migrations
//  3. Read-only DB for query service (reads don't block the write connection)
//  4. Full API server wired into the same mux (mutations + login now available)
//  5. Redis queue connect + workers
func runWriterMode(cfg config.Config, logger *slog.Logger) error {
	if cfg.Queue.URL == "" {
		return fmt.Errorf("SPANBARN_REDIS_QUEUE_URL is required in writer mode")
	}

	logger.Info("starting in writer mode", "redis_queue", cfg.Queue.URL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	w := &writerMode{cfg: cfg, logger: logger, ctx: ctx}
	// Cleanups run in reverse order of acquisition, as the defers they replace did.
	defer w.cleanup.run()
	w.cleanup.add(stop)

	w.startHealth()
	if err := w.openDatabases(); err != nil {
		return err
	}
	w.wireAPI()
	if err := w.connectQueue(); err != nil {
		if stoppedWhileWaiting(ctx, err) {
			// Readiness is already true from step 4. Nothing past the queue has
			// started, so there is nothing to drain: stop serving and leave.
			logger.Info("shutdown requested while waiting for the write queue")
			w.probes.SetReady(false)
			shutdownHTTP(w.httpServer, logger, "writer shutdown error")
			return nil
		}
		return err
	}
	w.startAggregation()
	w.startSchedulers()
	w.startQueueWorker()
	w.startConsumers()
	w.startRetention()
	w.startAlerts()

	w.querySvc.SetAccumulator(w.accumulator)
	api.WarmCaches(ctx, w.queryRepo, w.querySvc.Cache(), logger)

	if done, err := waitForShutdown(ctx, w.httpErrCh, logger, "shutting down writer"); done {
		return err
	}
	w.drain()
	return nil
}

// writerMode holds what the writer's startup steps hand to the next one and to
// the drain. The steps run in the order runWriterMode calls them.
type writerMode struct {
	cfg     config.Config
	logger  *slog.Logger
	ctx     context.Context
	cleanup closers
	wg      sync.WaitGroup

	probes     api.WriterProbes
	mux        *http.ServeMux
	httpServer *http.Server
	httpErrCh  chan error

	store     *engine.Storage
	repo      *repository.Repository
	roDB      *engine.DB
	queryRepo *repository.Repository

	authorizer *auth.Authorizer
	ratio      *tracebuffer.CachedRatioLookup
	querySvc   *service.QueryService
	apiServer  *api.Server
	selfRec    *selfmetrics.Recorder

	writeQueue        *queue.RedisQueue
	accumulator       *aggregation.Accumulator
	metricAccumulator *aggregation.MetricAccumulator
	spanRollups       *aggregation.SpanRollups
	bgRepo            *repository.Repository
	ledger            *writerSpanLedger

	workerCtx       context.Context
	workerCancel    context.CancelFunc
	schedCancel     context.CancelFunc
	schedWG         sync.WaitGroup
	retentionCancel context.CancelFunc
	alertCancel     context.CancelFunc
}

// startHealth is step 1: the health endpoint is up at once so startup probes
// pass during migrations. Readiness turns true once the API is wired (step 4).
// Startup can take minutes (migrations, the one-time spans cut-over), and a
// Ready pod before then would let a rollout finish while every API route still
// 404s. It turns false again when shutdown starts.
func (w *writerMode) startHealth() {
	w.mux = http.NewServeMux()
	w.probes.Register(w.mux)
	w.httpServer = newHTTPServer(w.cfg, w.mux)
	w.httpErrCh = listenAsync(w.httpServer, w.logger, "writer listening")
}

// openDatabases is steps 2 and 3: the write DB (MaxOpenConns(1), used by the
// worker, retention, aggregation and alerts) and the read-only DB for the query
// service, so reads don't compete with writes.
func (w *writerMode) openDatabases() error {
	store, repo, err := openWriteRepo(w.cfg, w.logger)
	if err != nil {
		return err
	}
	w.store, w.repo = store, repo
	w.cleanup.addClose(store)

	if err := applySeedKeys(repo, w.cfg, w.logger); err != nil {
		return err
	}
	if w.cfg.AdminUsername != "" && w.cfg.AdminPassword != "" {
		if err := bootstrapAdmin(repo, w.cfg, w.logger); err != nil {
			return err
		}
	}

	roDB, queryRepo, err := openQueryRepo(w.cfg)
	if err != nil {
		return err
	}
	w.roDB, w.queryRepo = roDB, queryRepo
	w.cleanup.addClose(roDB)
	return nil
}

// wireAPI is step 4: the full API server on the already-listening mux.
func (w *writerMode) wireAPI() {
	cfg, logger := w.cfg, w.logger
	w.authorizer = auth.NewAuthorizer(staticKeyHash(cfg), &keyLookupAdapter{repo: w.repo}, logger)
	userAuth := auth.NewUserAuthenticator(&userLookupAdapter{repo: w.repo}, logger)
	sessions := newSessionService(w.repo, cfg, logger)

	w.ratio = tracebuffer.NewCachedRatioLookup(w.queryRepo, time.Minute)
	w.querySvc = service.NewQueryService(w.queryRepo, logger, w.ratio)
	applySpanRollupReads(w.querySvc, cfg)
	queryCache := newQueryCache(cfg, logger, false)
	w.querySvc.SetCache(queryCache)
	w.cleanup.addClose(queryCache)

	serverCfg := serverConfigFrom(cfg)
	serverCfg.MetricsToken = cfg.MetricsToken
	// No ingest handler — OTLP goes to the reader pod per ingress rules.
	w.apiServer = api.NewServerWithQuery(serverCfg, nil, w.querySvc, sessions, logger,
		api.WithRepository(w.repo),
		api.WithLogin(userAuth, cfg.RateLimit.LoginPerMinute, cfg.RateLimit.IngestPerMinute, cfg.RateLimit.APIPerMinute),
		api.WithAuthorizer(w.authorizer),
		api.WithPaths(cfg.DBPath, cfg.SpoolDir),
		api.WithCache(w.querySvc.Cache()),
	)
	if oidcClient := buildOIDCClient(cfg, logger); oidcClient != nil {
		w.apiServer.SetOIDCClient(oidcClient)
	}
	w.mux.Handle("/", w.apiServer.Handler())
	w.probes.SetReady(true)
	logger.Info("writer API ready")

	// Self-metrics recorder wired to the API server now; gauges and reporter are
	// started after the write queue and metric accumulator are available (step 5).
	w.selfRec = selfmetrics.NewRecorder()
	w.apiServer.SetSelfMetricsRecorder(w.selfRec)
}

// connectQueue is the first part of step 5: the Redis write queue and the shard
// readers.
func (w *writerMode) connectQueue() error {
	w.logger.Info("connecting to write queue (retrying until ready)", "url", w.cfg.Queue.URL)
	writeQueue, err := queue.NewRedisQueueWithRetry(w.ctx, w.cfg.Queue.URL)
	if err != nil {
		return fmt.Errorf("connect to write queue: %w", err)
	}
	w.writeQueue = writeQueue
	w.cleanup.addClose(writeQueue)
	w.logger.Info("write queue connected")

	w.cleanup.add(startShardReaders(w.ctx, &w.wg, w.cfg, w.roDB, w.queryRepo, w.logger).Close)
	return nil
}

// startAggregation builds the span and metric accumulators and completes the
// self-metrics wiring: rollup callback, queue depth gauges and the reporter.
func (w *writerMode) startAggregation() {
	aggInterval := parseAggregationInterval(w.cfg.AggregationInterval)
	w.accumulator = aggregation.NewAccumulator(w.repo, aggInterval, 30*time.Second, w.logger)
	w.spanRollups = newSpanRollups(w.repo, w.cfg, w.logger)
	w.accumulator.SetSpanRollups(w.spanRollups)
	// The rollup flush reads its keys on the read-only pool before each write
	// slot, so a cold page cache costs the read and not the writer (#371).
	w.repo.SetRollupReads(w.roDB.DB)
	w.metricAccumulator = aggregation.NewMetricAccumulator(w.repo, aggInterval, 30*time.Second, w.logger)

	w.metricAccumulator.SetOnPersist(w.selfRec.AddRollups)
	registerQueueDepthGauges(w.ctx, w.selfRec, w.writeQueue)
	startQueueStallWatch(w.ctx, &w.wg, w.cfg, w.selfRec, w.writeQueue, w.logger)
	registerMemoryGauges(w.selfRec)
	startSelfMetrics(w.ctx, w.cfg, &w.wg, w.selfRec, w.logger)
}

// startSchedulers starts the write schedulers and the contexts the workers run
// on. The schedulers stop after every other worker: workers write on their way
// out (the metric accumulator flushes every open bucket), and a scheduler that
// stopped with them would leave those writes waiting until the kubelet kills
// the pod.
func (w *writerMode) startSchedulers() {
	var workerCtx context.Context
	workerCtx, w.workerCancel = context.WithCancel(w.ctx)
	w.workerCtx = workerCtx
	w.cleanup.add(w.workerCancel)
	var schedCtx context.Context
	schedCtx, w.schedCancel = context.WithCancel(context.Background())
	w.cleanup.add(w.schedCancel)
	startWriteSchedulers(schedCtx, &w.schedWG, w.store, w.repo, w.logger)

	// Background workers read through the read-only pool and write through the
	// schedulers: a long read on the single writer connection would hold every
	// scheduled write behind it (#360).
	w.bgRepo = w.repo.WithReads(w.roDB.DB)
}

// startQueueWorker starts the Redis worker that stores span batches, its span
// ledger, and the optional staging flusher.
func (w *writerMode) startQueueWorker() {
	cfg := w.cfg
	boringPolicy := worker.NewCachedBoringPolicy(w.bgRepo, 30*time.Second)
	// The writer is the single SQLite writer, so an in-memory per-minute floor
	// counts boring-trace survivals accurately across batches.
	minuteFloor := sampling.NewMinuteFloor()
	hourFloor := sampling.NewBucketFloor(time.Hour)

	rw := worker.NewRedisWorker(w.writeQueue, &workerRepoAdapter{repo: w.repo}, w.logger)
	rw.SetAccumulator(w.accumulator)
	rw.SetConfig(worker.WorkerConfig{
		SlowThresholdUs: int64(cfg.SlowThresholdMS) * 1000,
		BoringRetention: time.Duration(cfg.Retention.BoringMinutes) * time.Minute,
	})
	rw.SetBoringPolicy(boringPolicy)
	rw.SetMinuteFloor(minuteFloor)
	rw.SetHourFloor(hourFloor)
	rw.SetStagingMode(cfg.TraceBuffer.StagingEnabled)
	w.ledger = startWriterSpanLedger(w.workerCtx, &w.wg, rw, w.repo, w.queryRepo, w.writeQueue, cfg, w.logger)
	w.apiServer.RegisterWorkerCounters(rw.Counts)
	w.apiServer.RegisterQueueEvents(worker.QueueEventNames, rw.QueueEvent)
	safeGo("redis-worker", &w.wg, func() { rw.Run(w.workerCtx) })

	// Span staging (opt-in): the redis worker only appends to spans_staging; this
	// flusher does accumulation + classification + indexed storage per complete
	// trace off the hot path, with a hard-age GC so staging can't grow unbounded.
	if cfg.TraceBuffer.StagingEnabled {
		flusher := newStagingFlusher(cfg, w.queryRepo, w.repo, w.accumulator, boringPolicy, minuteFloor, hourFloor, w.logger)
		safeGo("staging-flusher", &w.wg, func() { flusher.Run(w.workerCtx) })
	}
}

// startConsumers starts the accumulators and the queue consumers for metrics,
// logs, API key touches and key rejections, and the checkpoint loop.
func (w *writerMode) startConsumers() {
	ctx, logger := w.workerCtx, w.logger
	rawMetrics := filteredRawMetrics(w.cfg, w.repo)
	safeGo("accumulator", &w.wg, func() { w.accumulator.Run(ctx) })
	if w.spanRollups != nil {
		safeGo("span-rollups", &w.wg, func() { w.spanRollups.Run(ctx) })
	}
	safeGo("metric-accumulator", &w.wg, func() { w.metricAccumulator.Run(ctx) })
	safeGo("metrics-consumer", &w.wg, func() { runMetricsConsumer(ctx, w.writeQueue.Metrics(), w.metricAccumulator, rawMetrics, logger) })
	safeGo("logs-consumer", &w.wg, func() { runLogsConsumer(ctx, w.writeQueue.Logs(), w.repo, logger) })
	safeGo("apikey-touch-consumer", &w.wg, func() { runTouchConsumer(ctx, w.writeQueue, w.repo, logger) })
	startKeyRejectionCounter(ctx, &w.wg, w.authorizer, storeKeyRejections(w.repo), logger)
	safeGo("key-rejection-consumer", &w.wg, func() { runKeyRejectionConsumer(ctx, w.writeQueue, w.repo, logger) })
	startCheckpoints(ctx, &w.wg, w.store, logger)
}

// startRetention starts retention, the release marker and the compactors. They
// run on a repository copy with a longer query timeout, because retention
// queries (DELETE/SELECT on the full spans table) can take several minutes when
// the backlog is large. The copy shares repo's handles and write schedulers, so
// all writes are still serialised and prioritised per file, and its reads go
// through the read-only pool (#360). The compactors share its query timeout,
// write schedulers and read-only pool.
func (w *writerMode) startRetention() {
	retentionRepo := retentionReads(w.repo.WithQueryTimeout(5*time.Minute), w.roDB)
	retentionRepo.SetDeleteBatchYield(time.Duration(w.cfg.Retention.DeleteBatchYieldMS) * time.Millisecond)

	var retentionCtx context.Context
	retentionCtx, w.retentionCancel = context.WithCancel(w.ctx)
	w.cleanup.add(w.retentionCancel)
	retentionWorker := wireRetention(retentionCtx, &w.wg, w.cfg, w.logger, retentionRepo, retentionRepo)
	registerStorageMetrics(w.selfRec, retentionWorker.Stats)
	safeGo("self-boards", &w.wg, func() { ensureSelfBoards(w.cfg, w.repo, w.logger) })
	releaseMarker := releasemark.New(w.bgRepo, releasemark.DefaultInterval, w.logger)
	safeGo("release-marks", &w.wg, func() { releaseMarker.Run(retentionCtx) })
}

// startAlerts starts the alert runner. Alert reads run on the read-only
// connection; the rare trigger write stays on the writable repo, which keeps
// alert evaluation off the single writer path. SLO counting scans spans on the
// read-only connection; counts and burn state are written on the writable repo.
func (w *writerMode) startAlerts() {
	notifier := alert.NewDefaultNotifier(alert.NotifierConfig{}, w.logger)
	eval := alert.NewEvaluator(w.queryRepo, notifier, w.logger, w.ratio)
	eval.SetTriggerWriter(w.repo)
	eval.SetAggregateInterval(parseAggregationInterval(w.cfg.AggregationInterval))
	runner := alert.NewRunner(eval, w.queryRepo, time.Minute, w.logger)
	runner.SetSLOEvaluator(alert.NewSLOEvaluator(w.queryRepo, w.repo, notifier, w.logger, w.ratio))
	var alertCtx context.Context
	alertCtx, w.alertCancel = context.WithCancel(w.ctx)
	w.cleanup.add(w.alertCancel)
	safeGo("alert-runner", &w.wg, func() { runner.Run(alertCtx) })
}

// drain stops the writer after a shutdown signal. The listener stays up through
// the drain: the kubelet probes readiness until the container exits, and a
// closed port reads as connection refused on every rollout. Readiness answers
// 503 meanwhile.
func (w *writerMode) drain() {
	w.probes.SetReady(false)

	drainStart := time.Now()
	w.alertCancel()
	w.retentionCancel()
	w.workerCancel()
	w.wg.Wait()
	w.logger.Info("writer drain: workers stopped", "duration_ms", time.Since(drainStart).Milliseconds())
	w.accumulator.FlushOnStop(context.Background())
	flushSpanRollupsOnStop(w.spanRollups, w.logger)
	w.ledger.Flush()
	w.schedCancel()
	w.schedWG.Wait()
	w.store.FinalCheckpoint(w.logger)
	w.logger.Info("writer drain: final checkpoint done", "duration_ms", time.Since(drainStart).Milliseconds())
	shutdownHTTP(w.httpServer, w.logger, "writer shutdown error")

	w.logger.Info("writer shutdown complete")
}
