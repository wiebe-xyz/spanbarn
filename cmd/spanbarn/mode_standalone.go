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
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/releasemark"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/retention"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
	"github.com/wiebe-xyz/spanbarn/internal/worker"
)

// runStandalone is the all-in-one single-node mode (docker-compose, small
// self-hosted installs). No Redis queue required. Reads go to a dedicated
// read-only DB connection so the writer goroutines are never starved by
// dashboard queries.
func runStandalone(cfg config.Config, logger *slog.Logger) error {
	s := &standaloneMode{cfg: cfg, logger: logger}
	// Cleanups run in reverse order of acquisition, as the defers they replace did.
	defer s.cleanup.run()

	if err := s.openDatabases(); err != nil {
		return err
	}
	if err := s.openIngest(); err != nil {
		return err
	}
	s.startIngest()
	s.startWorker()
	s.startRetention()
	s.startAlerts()
	s.wireAPI()
	s.startSelfMetrics()

	api.WarmCaches(s.ctx, s.queryRepo, s.querySvc.Cache(), logger)
	api.WarmDashboardLoop(s.ctx, s.querySvc, logger)
	api.WarmTraceListsLoop(s.ctx, s.querySvc, s.repo, logger)
	return s.serve()
}

// standaloneMode holds what the standalone startup steps hand to the next one
// and to the shutdown. The steps run in the order runStandalone calls them.
type standaloneMode struct {
	cfg     config.Config
	logger  *slog.Logger
	ctx     context.Context
	cleanup closers
	wg      sync.WaitGroup

	store     *engine.Storage
	repo      *repository.Repository
	roDB      *engine.DB
	queryRepo *repository.Repository

	eventSpool        *spool.Spool
	ingestHandler     *ingest.Handler
	metricsHandler    *ingest.MetricsHandler
	logsHandler       *ingest.LogsHandler
	metricAccumulator *aggregation.MetricAccumulator

	worker          *worker.Worker
	spanRollups     *aggregation.SpanRollups
	retentionWorker *retention.RetentionWorker
	ratioLookup     *tracebuffer.CachedRatioLookup
	querySvc        *service.QueryService
	apiServer       *api.Server

	traceBuffer  *tracebuffer.TraceBuffer
	traceDrained <-chan struct{}

	workerCancel    context.CancelFunc
	retentionCancel context.CancelFunc
	alertCancel     context.CancelFunc
}

// openDatabases opens the write DB (MaxOpenConns(1), used exclusively by the
// worker, retention, aggregation and alerts) and the read-only DB used
// exclusively by the query service for dashboard reads. In WAL mode, readers and
// the single writer don't block each other.
func (s *standaloneMode) openDatabases() error {
	store, repo, err := openWriteRepo(s.cfg, s.logger)
	if err != nil {
		return err
	}
	s.store, s.repo = store, repo
	s.cleanup.addClose(store)

	if err := applySeedKeys(repo, s.cfg, s.logger); err != nil {
		return err
	}

	roDB, queryRepo, err := openQueryRepo(s.cfg)
	if err != nil {
		return err
	}
	s.roDB, s.queryRepo = roDB, queryRepo
	s.cleanup.addClose(roDB)

	if s.cfg.AdminUsername != "" && s.cfg.AdminPassword != "" {
		return bootstrapAdmin(repo, s.cfg, s.logger)
	}
	return nil
}

// openIngest builds the spool and the OTLP span, metric and log handlers.
func (s *standaloneMode) openIngest() error {
	cfg, logger := s.cfg, s.logger
	eventSpool, err := spool.NewSpool(cfg.SpoolDir, cfg.MaxSpoolBytes)
	if err != nil {
		return fmt.Errorf("create spool: %w", err)
	}
	s.eventSpool = eventSpool
	s.cleanup.addClose(eventSpool)
	logger.Info("spool", "dir", cfg.SpoolDir)

	ingestQueue := ingest.NewQueue(32768)
	s.ingestHandler = ingest.NewHandler(ingestQueue, eventSpool, 5*time.Millisecond, logger)
	s.metricsHandler = ingest.NewMetricsHandler(filteredRawMetrics(cfg, s.repo), logger)
	s.logsHandler = ingest.NewLogsHandler(s.repo, logger)

	// Fold every ingested metric data point into downsampled rollups so
	// long-range queries don't scan the raw metrics table. The flush reads its
	// keys on the read-only pool before each write slot (#371).
	s.repo.SetRollupReads(s.roDB.DB)
	s.metricAccumulator = aggregation.NewMetricAccumulator(s.repo, parseAggregationInterval(cfg.AggregationInterval), 30*time.Second, logger)
	s.metricsHandler.SetRollupSink(s.metricAccumulator)
	return nil
}

// startIngest starts the signal context and the ingest loops on it.
func (s *standaloneMode) startIngest() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	s.ctx = ctx
	s.cleanup.add(stop)

	// Not ctx: the flush loop keeps writing to the spool until Stop, so the
	// traces the trace buffer decides at shutdown still reach it.
	s.ingestHandler.Start(context.Background())

	s.cleanup.add(startShardReaders(ctx, &s.wg, s.cfg, s.roDB, s.queryRepo, s.logger).Close)

	metricsCtx, metricsCancel := context.WithCancel(ctx)
	s.cleanup.add(metricsCancel)
	safeGo("metrics-ingest", &s.wg, func() { s.metricsHandler.Run(metricsCtx) })
	safeGo("metric-accumulator", &s.wg, func() { s.metricAccumulator.Run(metricsCtx) })

	logsCtx, logsCancel := context.WithCancel(ctx)
	s.cleanup.add(logsCancel)
	safeGo("logs-ingest", &s.wg, func() { s.logsHandler.Run(logsCtx) })
}

// startWorker starts the spool worker with the span aggregator and rollups, and
// the checkpoint loop.
func (s *standaloneMode) startWorker() {
	aggregator := aggregation.NewAggregator(s.repo, parseAggregationInterval(s.cfg.AggregationInterval), s.logger)
	s.worker = worker.NewWorker(s.eventSpool, &workerRepoAdapter{repo: s.repo}, s.logger)
	s.worker.SetAggregator(aggregator)
	var workerCtx context.Context
	workerCtx, s.workerCancel = context.WithCancel(s.ctx)
	s.cleanup.add(s.workerCancel)
	s.spanRollups = newSpanRollups(s.repo, s.cfg, s.logger)
	if s.spanRollups != nil {
		s.worker.SetSpanRollups(s.spanRollups)
		safeGo("span-rollups", &s.wg, func() { s.spanRollups.Run(workerCtx) })
	}
	safeGo("worker", &s.wg, func() { s.worker.Run(workerCtx) })
	// Run the app-side checkpoint on a fixed interval. Its busy_timeout(30000)
	// lets it wait for a clear write window. Combined (spool) mode has no Redis
	// write-queue backlog to gate on, so no busy skip.
	startCheckpoints(workerCtx, &s.wg, s.store, s.logger)
}

// startRetention starts retention, the release marker and the compactors. They
// read through the read-only pool, so their reads do not hold the single writer
// connection (#360).
func (s *standaloneMode) startRetention() {
	s.repo.SetDeleteBatchYield(time.Duration(s.cfg.Retention.DeleteBatchYieldMS) * time.Millisecond)
	bgRepo := s.repo.WithReads(s.roDB.DB)
	var retentionCtx context.Context
	retentionCtx, s.retentionCancel = context.WithCancel(s.ctx)
	s.cleanup.add(s.retentionCancel)
	s.retentionWorker = wireRetention(retentionCtx, &s.wg, s.cfg, s.logger, retentionReads(s.repo, s.roDB), bgRepo)
	releaseMarker := releasemark.New(bgRepo, releasemark.DefaultInterval, s.logger)
	safeGo("release-marks", &s.wg, func() { releaseMarker.Run(retentionCtx) })
}

// startAlerts starts the alert runner. Alert reads (ListAlerts, QueryAggregates,
// QueryMetricRollups, every interval) run on the read-only connection so they
// never contend with the single writer connection; the rare trigger write stays
// on the writable repo. SLO counting scans spans on the read-only connection;
// counts and burn state are written on the writable repo.
func (s *standaloneMode) startAlerts() {
	s.ratioLookup = tracebuffer.NewCachedRatioLookup(s.queryRepo, time.Minute)
	notifier := alert.NewDefaultNotifier(alert.NotifierConfig{}, s.logger)
	eval := alert.NewEvaluator(s.queryRepo, notifier, s.logger, s.ratioLookup)
	eval.SetTriggerWriter(s.repo)
	eval.SetAggregateInterval(parseAggregationInterval(s.cfg.AggregationInterval))
	runner := alert.NewRunner(eval, s.queryRepo, time.Minute, s.logger)
	runner.SetSLOEvaluator(alert.NewSLOEvaluator(s.queryRepo, s.repo, notifier, s.logger, s.ratioLookup))
	var alertCtx context.Context
	alertCtx, s.alertCancel = context.WithCancel(s.ctx)
	s.cleanup.add(s.alertCancel)
	safeGo("alert-runner", &s.wg, func() { runner.Run(alertCtx) })
}

// wireAPI builds the query service, the trace buffer and the API server.
func (s *standaloneMode) wireAPI() {
	cfg, logger := s.cfg, s.logger
	authorizer := auth.NewAuthorizer(staticKeyHash(cfg), &keyLookupAdapter{repo: s.repo}, logger)
	startKeyRejectionCounter(s.ctx, &s.wg, authorizer, storeKeyRejections(s.repo), logger)
	userAuth := auth.NewUserAuthenticator(&userLookupAdapter{repo: s.repo}, logger)
	sessions := newSessionService(s.repo, cfg, logger)

	// Query service reads from the read-only DB, never contesting the write connection.
	s.querySvc = service.NewQueryService(s.queryRepo, logger, s.ratioLookup)
	applySpanRollupReads(s.querySvc, cfg)

	queryCache := newQueryCache(cfg, logger, true)
	s.querySvc.SetCache(queryCache)
	s.cleanup.addClose(queryCache)

	serverCfg := serverConfigFrom(cfg)
	serverCfg.MetricsToken = cfg.MetricsToken
	// Trace buffer: same tail-based sampling the reader applies. Without it,
	// single-node installs silently ingest everything unsampled and every
	// ingest.sample_ratio.* setting reads back fine while doing nothing.
	s.traceBuffer = newTraceBuffer(cfg, tracebuffer.NewCachedRatioLookup(s.queryRepo, time.Minute), logger)
	s.traceDrained = drainTraceBuffer(&s.wg, s.traceBuffer, s.ingestHandler)
	// Mutations (trace exclusions, alerts CRUD) still use the write repo.
	s.apiServer = api.NewServerWithQuery(serverCfg, s.ingestHandler, s.querySvc, sessions, logger,
		api.WithRepository(s.repo),
		api.WithLogin(userAuth, cfg.RateLimit.LoginPerMinute, cfg.RateLimit.IngestPerMinute, cfg.RateLimit.APIPerMinute),
		api.WithAuthorizer(authorizer),
		api.WithTraceBuffer(s.traceBuffer),
		api.WithPaths(cfg.DBPath, cfg.SpoolDir),
		api.WithCache(s.querySvc.Cache()),
		api.WithMetricsHandler(s.metricsHandler),
		api.WithLogsHandler(s.logsHandler),
	)
	s.apiServer.RegisterWorkerCounters(func() (int64, int64) {
		processed, failed, _ := s.worker.GetMetrics()
		return processed, failed
	})
	if oidcClient := buildOIDCClient(cfg, logger); oidcClient != nil {
		s.apiServer.SetOIDCClient(oidcClient)
	}
}

// startSelfMetrics has SpanBarn report its own OTLP metrics for dogfooding.
func (s *standaloneMode) startSelfMetrics() {
	selfRec := selfmetrics.NewRecorder()
	selfRec.RegisterGauge("spanbarn.spool.bytes", map[string]string{"dir": s.cfg.SpoolDir}, func() float64 {
		return float64(s.eventSpool.Size())
	})
	registerTraceBufferGauges(selfRec, s.traceBuffer)
	registerMemoryGauges(selfRec)
	registerStorageMetrics(selfRec, s.retentionWorker.Stats)
	safeGo("self-boards", &s.wg, func() { ensureSelfBoards(s.cfg, s.repo, s.logger) })
	s.metricAccumulator.SetOnPersist(selfRec.AddRollups)
	s.apiServer.SetSelfMetricsRecorder(selfRec)
	startSelfMetrics(s.ctx, s.cfg, &s.wg, selfRec, s.logger)
}

// serve listens until a shutdown signal, then stops the HTTP server, the trace
// buffer, the workers and the database in that order.
func (s *standaloneMode) serve() error {
	mux := http.NewServeMux()
	mux.Handle("/", s.apiServer.Handler())

	httpServer := newHTTPServer(s.cfg, mux)
	errCh := listenAsync(httpServer, s.logger, "listening")

	startGRPC(s.ctx, s.cfg, &s.wg, s.apiServer, s.logger)

	if done, err := waitForShutdown(s.ctx, errCh, s.logger, "shutting down"); done {
		return err
	}
	shutdownHTTP(httpServer, s.logger, "http server shutdown error")
	closeTraceBuffer(s.traceBuffer, s.traceDrained, s.logger)

	s.alertCancel()
	s.retentionCancel()
	s.ingestHandler.Stop()
	s.workerCancel()
	s.wg.Wait()
	// The worker has stopped feeding the rollups; write what is still in memory
	// before the final checkpoint, as writer mode does.
	flushSpanRollupsOnStop(s.spanRollups, s.logger)
	s.store.FinalCheckpoint(s.logger)

	s.logger.Info("shutdown complete")
	return nil
}
