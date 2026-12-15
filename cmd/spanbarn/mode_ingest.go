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
	"github.com/wiebe-xyz/spanbarn/internal/spool"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
)

// runIngestMode starts the binary in ingest-only mode: accepts spans, buffers
// to spool, and forwards batches to the writer pod. Also serves the read API
// from the same DB (read-only) so reads survive a writer pod restart and the
// dashboard stays alive during deploys.
func runIngestMode(cfg config.Config, logger *slog.Logger) error {
	if cfg.Server.WriterURL == "" {
		return fmt.Errorf("SPANBARN_WRITER_URL is required in ingest mode")
	}

	logger.Info("starting in ingest mode", "writer_url", cfg.Server.WriterURL)

	eventSpool, err := spool.NewSpool(cfg.Storage.SpoolDir, cfg.Storage.MaxSpoolBytes)
	if err != nil {
		return fmt.Errorf("create spool: %w", err)
	}
	defer eventSpool.Close()

	queue := ingest.NewQueue(32768)
	ingestHandler := ingest.NewHandler(queue, eventSpool, 5*time.Millisecond, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Not ctx: the flush loop keeps writing to the spool until Stop, so the
	// traces the trace buffer decides at shutdown still reach it.
	ingestHandler.Start(context.Background())

	var wg sync.WaitGroup
	exits := startSpanExits(ctx, &wg, logger)
	attachSpanExits(exits, ingestHandler, eventSpool)
	fwd := forward.New(eventSpool, cfg.Server.WriterURL, cfg.Auth.APIKey, logger)
	safeGo("forwarder", &wg, func() { fwd.Run(ctx) })

	// Open the writer's DB read-only so reads can be served when the writer
	// pod is restarting. Mutation handlers will hit SQLite "readonly database"
	// errors and return 5xx, which is the same as if the writer were down.
	read, err := openReadSide(cfg, nil, logger)
	if err != nil {
		return err
	}
	defer read.Close()
	roRepo, querySvc := read.repo, read.query
	sessions, userAuth, queryCache := read.sessions, read.users, read.cache
	if roRepo != nil {
		logger.Info("read-only DB attached for failover reads", "path", cfg.Storage.DBPath)
	}
	authorizer := auth.NewAuthorizer(staticKeyHash(cfg), read.keys, logger)

	serverCfg := serverConfigFrom(cfg)
	// Trace buffer: same tail-based sampling the reader applies. Without it this
	// mode silently ingests everything unsampled, ignoring every
	// ingest.sample_ratio.* setting — the mode is documented in the README, so
	// it must not quietly behave differently from reader mode.
	var ingestRatioLookup tracebuffer.SampleRatioLookup
	if roRepo != nil {
		ingestRatioLookup = tracebuffer.NewCachedRatioLookup(roRepo, time.Minute)
	}
	traceBuffer := newTraceBuffer(cfg, ingestRatioLookup, logger)
	traceDrained := drainTraceBuffer(&wg, traceBuffer, ingestHandler)

	opts := []api.ServerOption{api.WithAuthorizer(authorizer), api.WithTraceBuffer(traceBuffer)}
	if roRepo != nil {
		opts = append(opts, api.WithLogin(userAuth, cfg.RateLimit.LoginPerMinute, cfg.RateLimit.IngestPerMinute, cfg.RateLimit.APIPerMinute), api.WithRepository(roRepo), api.WithPaths(cfg.Storage.DBPath, cfg.Storage.SpoolDir), api.WithCache(queryCache),
			api.WithAdmission(newAdmission(roRepo, cfg, logger)))
	}
	apiServer := api.NewServerWithQuery(serverCfg, ingestHandler, querySvc, sessions, logger, opts...)
	if oidcClient := buildOIDCClient(cfg, logger); oidcClient != nil {
		apiServer.SetOIDCClient(oidcClient)
	}

	if roRepo != nil && queryCache != nil {
		api.WarmCaches(ctx, roRepo, queryCache, logger)
	}

	mux := http.NewServeMux()
	mux.Handle("/", apiServer.Handler())

	httpServer := newHTTPServer(cfg, mux)
	errCh := listenAsync(httpServer, logger, "ingest listening")

	if done, err := waitForShutdown(ctx, errCh, logger, "shutting down ingest"); done {
		return err
	}
	shutdownHTTP(httpServer, logger, "http server shutdown error")

	closeTraceBuffer(traceBuffer, traceDrained, logger)
	ingestHandler.Stop()
	wg.Wait()
	logger.Info("ingest shutdown complete")
	return nil
}
