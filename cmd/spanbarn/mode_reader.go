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
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/forward"
	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
)

// runReaderMode accepts OTLP spans, serves the read-only dashboard API, and
// publishes batches to the Redis write queue. Multiple reader pods can run in
// parallel; the single writer pod drains the queue.
func runReaderMode(cfg config.Config, logger *slog.Logger) error {
	if cfg.Queue.URL == "" {
		return fmt.Errorf("SPANBARN_REDIS_QUEUE_URL is required in reader mode")
	}

	logger.Info("starting in reader mode", "redis_queue", cfg.Queue.URL)

	readerCtx, readerStop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer readerStop()

	logger.Info("connecting to write queue (retrying until ready)", "url", cfg.Queue.URL)
	writeQueue, err := queue.NewRedisQueueWithRetry(readerCtx, cfg.Queue.URL)
	if err != nil {
		if stoppedWhileWaiting(readerCtx, err) {
			logger.Info("shutdown requested while waiting for the write queue")
			return nil
		}
		return fmt.Errorf("connect to write queue: %w", err)
	}
	defer writeQueue.Close()
	logger.Info("write queue connected")

	eventSpool, err := spool.NewSpool(cfg.Storage.SpoolDir, cfg.Storage.MaxSpoolBytes)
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
	exits := startSpanExits(readerCtx, &wg, logger)
	attachSpanExits(exits, ingestHandler, eventSpool)
	fwd.SetExits(exits)
	// Not readerCtx: the forwarder keeps publishing while the trace buffer
	// drains in order after SIGTERM, so the drained spans reach the writer as
	// they come due instead of in one batch at the end (#451).
	fwdCtx, fwdStop := context.WithCancel(context.Background())
	defer fwdStop()
	safeGo("redis-forwarder", &wg, func() { fwd.Run(fwdCtx) })
	safeGo("metrics-ingest", &wg, func() { readerMetricsHandler.Run(readerCtx) })
	safeGo("logs-ingest", &wg, func() { readerLogsHandler.Run(readerCtx) })

	read, err := openReadSide(cfg, writeQueue, logger)
	if err != nil {
		return err
	}
	defer read.Close()
	roRepo, keyLookup, querySvc := read.repo, read.keys, read.query
	sessions, userAuth, queryCache := read.sessions, read.users, read.cache
	if roRepo != nil {
		defer startShardReaders(readerCtx, &wg, cfg, read.db, roRepo, logger).Close()
		logger.Info("read-only DB attached for dashboard", "path", cfg.Storage.DBPath)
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
		opts = append(opts, api.WithLogin(userAuth, cfg.RateLimit.LoginPerMinute, cfg.RateLimit.IngestPerMinute, cfg.RateLimit.APIPerMinute), api.WithRepository(roRepo), api.WithPaths(cfg.Storage.DBPath, cfg.Storage.SpoolDir), api.WithCache(queryCache),
			api.WithAdmission(newAdmission(roRepo, cfg, logger)))
	}
	apiServer := api.NewServerWithQuery(serverCfg, ingestHandler, querySvc, sessions, logger, opts...)
	if oidcClient := buildOIDCClient(cfg, logger); oidcClient != nil {
		apiServer.SetOIDCClient(oidcClient)
	}

	// Self-metrics for reader/ingest pod: request rates, latency, spool depth, queue depth.
	readerSelfRec := selfmetrics.NewRecorder()
	readerSelfRec.RegisterGauge("spanbarn.spool.bytes", map[string]string{"dir": cfg.Storage.SpoolDir}, func() float64 {
		return float64(eventSpool.Size())
	})
	readerSelfRec.RegisterGauge("spanbarn.spool.undecodable_lines", map[string]string{"dir": cfg.Storage.SpoolDir}, func() float64 {
		return float64(eventSpool.Undecodable())
	})
	registerQueueDepthGauges(readerCtx, readerSelfRec, writeQueue)
	startQueueStallWatch(readerCtx, &wg, cfg, readerSelfRec, writeQueue, logger)
	registerTraceBufferGauges(readerSelfRec, traceBuffer)
	registerMemoryGauges(readerSelfRec)
	registerSpanExitMetrics(readerSelfRec, exits)
	apiServer.SetSelfMetricsRecorder(readerSelfRec)
	startSelfMetrics(readerCtx, cfg, &wg, readerSelfRec, logger)

	startGRPC(readerCtx, cfg, &wg, apiServer, logger)
	startPprof(readerCtx, cfg.Server.PprofAddr, &wg, logger)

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
