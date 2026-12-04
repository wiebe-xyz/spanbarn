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

	"github.com/wiebe-xyz/spanbarn/internal/api"
	"github.com/wiebe-xyz/spanbarn/internal/auth"
	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/forward"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/session"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
)

// runReaderMode accepts OTLP spans, serves the read-only dashboard API, and
// publishes batches to the Redis write queue. Multiple reader pods can run in
// parallel; the single writer pod drains the queue.
func runReaderMode(cfg config.Config, logger *slog.Logger) error {
	if cfg.RedisQueueURL == "" {
		return fmt.Errorf("SPANBARN_REDIS_QUEUE_URL is required in reader mode")
	}

	logger.Info("starting in reader mode", "redis_queue", cfg.RedisQueueURL)

	readerCtx, readerStop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer readerStop()

	logger.Info("connecting to write queue (retrying until ready)", "url", cfg.RedisQueueURL)
	writeQueue, err := queue.NewRedisQueueWithRetry(readerCtx, cfg.RedisQueueURL)
	if err != nil {
		return fmt.Errorf("connect to write queue: %w", err)
	}
	defer writeQueue.Close()
	logger.Info("write queue connected")

	eventSpool, err := spool.NewSpool(cfg.SpoolDir, cfg.MaxSpoolBytes)
	if err != nil {
		return fmt.Errorf("create spool: %w", err)
	}
	defer eventSpool.Close()

	ingestQueue := ingest.NewQueue(32768)
	ingestHandler := ingest.NewHandler(ingestQueue, eventSpool, 5*time.Millisecond, logger)

	// Not ctx: the flush loop keeps writing to the spool until Stop, so the
	// traces the trace buffer decides at shutdown still reach it.
	ingestHandler.Start(context.Background())

	metricsPublisher := queue.NewMetricsPublisher(writeQueue)
	readerMetricsHandler := ingest.NewMetricsHandler(metricsPublisher, logger)

	logsPublisher := queue.NewLogsPublisher(writeQueue)
	readerLogsHandler := ingest.NewLogsHandler(logsPublisher, logger)

	var wg sync.WaitGroup
	ledger := spanledger.New()
	fwd := forward.NewRedisForwarder(eventSpool, writeQueue, logger)
	fwd.SetLedger(ledger)
	// Not readerCtx: the forwarder keeps publishing while the trace buffer
	// drains in order after SIGTERM, so the drained spans reach the writer as
	// they come due instead of in one batch at the end (#451).
	fwdCtx, fwdStop := context.WithCancel(context.Background())
	defer fwdStop()
	safeGo("redis-forwarder", &wg, func() { fwd.Run(fwdCtx) })
	safeGo("metrics-ingest", &wg, func() { readerMetricsHandler.Run(readerCtx) })
	safeGo("logs-ingest", &wg, func() { readerLogsHandler.Run(readerCtx) })

	var (
		roRepo     *repository.Repository
		keyLookup  auth.KeyLookup
		querySvc   *service.QueryService
		sessions   *session.Service
		userAuth   *auth.UserAuthenticator
		queryCache *cache.Cache
	)
	if cfg.DBPath != "" {
		// The handle connects on use: a database that cannot be opened yet
		// fails the queries, not this call, and they recover by themselves.
		db, err := openReadDB(cfg)
		if err != nil {
			return fmt.Errorf("open read-only database: %w", err)
		}
		defer db.Close()
		roRepo = repository.NewReadOnlyRepository(db.DB)
		if cfg.QueryTimeoutSeconds > 0 {
			roRepo.SetQueryTimeout(time.Duration(cfg.QueryTimeoutSeconds) * time.Second)
		}
		defer startShardReaders(readerCtx, &wg, cfg, db, roRepo, logger).Close()
		keyLookup = newReadOnlyKeyLookup(roRepo, writeQueue, logger)

		sessions = newSessionService(roRepo, cfg, logger)
		userAuth = auth.NewUserAuthenticator(&userLookupAdapter{repo: roRepo}, logger)
		querySvc = service.NewQueryService(roRepo, logger, tracebuffer.NewCachedRatioLookup(roRepo, time.Minute))
		applySpanRollupReads(querySvc, cfg)

		queryCache = newQueryCache(cfg, logger, false)
		querySvc.SetCache(queryCache)
		defer queryCache.Close()

		logger.Info("read-only DB attached for dashboard", "path", cfg.DBPath)
	}

	authorizer := auth.NewAuthorizer(staticKeyHash(cfg), keyLookup, logger)
	startKeyRejectionCounter(readerCtx, &wg, authorizer, writeQueue.PublishKeyRejections, logger)

	serverCfg := serverConfigFrom(cfg)
	// Trace buffer: holds spans for up to 10 min then applies ratio-based
	// sampling per (project, operation). Error traces always pass intact.
	var ratioLookup tracebuffer.SampleRatioLookup
	if roRepo != nil {
		ratioLookup = tracebuffer.NewCachedRatioLookup(roRepo, time.Minute)
	}
	traceBuffer := newTraceBuffer(cfg, ratioLookup, logger)
	traceBuffer.SetLedger(ledger)
	finishLedger := startSpanLedgerReports(ledger, writeQueue.PublishSpanLedger, logger)
	traceDrained := drainTraceBuffer(&wg, traceBuffer, ingestHandler)

	opts := []api.ServerOption{api.WithAuthorizer(authorizer), api.WithTraceBuffer(traceBuffer), api.WithMetricsHandler(readerMetricsHandler), api.WithLogsHandler(readerLogsHandler)}
	if roRepo != nil {
		opts = append(opts, api.WithLogin(userAuth, cfg.LoginRatePerMinute, cfg.IngestRatePerMinute, cfg.APIRatePerMinute), api.WithRepository(roRepo), api.WithPaths(cfg.DBPath, cfg.SpoolDir), api.WithCache(queryCache),
			api.WithAdmission(newAdmission(roRepo, cfg, logger)))
	}
	apiServer := api.NewServerWithQuery(serverCfg, ingestHandler, querySvc, sessions, logger, opts...)
	if oidcClient := buildOIDCClient(cfg, logger); oidcClient != nil {
		apiServer.SetOIDCClient(oidcClient)
	}

	// Self-metrics for reader/ingest pod: request rates, latency, spool depth, queue depth.
	readerSelfRec := selfmetrics.NewRecorder()
	readerSelfRec.RegisterGauge("spanbarn.spool.bytes", map[string]string{"dir": cfg.SpoolDir}, func() float64 {
		return float64(eventSpool.Size())
	})
	readerSelfRec.RegisterGauge("spanbarn.spool.undecodable_lines", map[string]string{"dir": cfg.SpoolDir}, func() float64 {
		return float64(eventSpool.Undecodable())
	})
	registerQueueDepthGauges(readerCtx, readerSelfRec, writeQueue)
	registerTraceBufferGauges(readerSelfRec, traceBuffer)
	registerMemoryGauges(readerSelfRec)
	apiServer.SetSelfMetricsRecorder(readerSelfRec)
	startSelfMetrics(readerCtx, cfg, &wg, readerSelfRec, logger)

	startGRPC(readerCtx, cfg, &wg, apiServer, logger)

	if roRepo != nil && queryCache != nil {
		api.WarmCaches(readerCtx, roRepo, queryCache, logger)
		api.WarmDashboardLoop(readerCtx, querySvc, logger)
		api.WarmTraceListsLoop(readerCtx, querySvc, roRepo, logger)
	}

	mux := http.NewServeMux()
	mux.Handle("/", apiServer.Handler())

	httpServer := newHTTPServer(cfg, mux)
	errCh := listenAsync(httpServer, logger, "reader listening")

	if done, err := waitForShutdown(readerCtx, errCh, logger, "shutting down reader"); done {
		return err
	}
	shutdownHTTP(httpServer, logger, "reader shutdown error")

	closeTraceBuffer(traceBuffer, traceDrained, logger)
	ingestHandler.Stop()
	fwdStop()
	wg.Wait()
	forwardSpoolOnShutdown(fwd, logger)
	finishLedger()
	logger.Info("reader shutdown complete")
	return nil
}
