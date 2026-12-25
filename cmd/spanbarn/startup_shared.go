package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/alert"
	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/tracebuffer"
)

// dataHandles are the database handles the standalone and writer modes hold:
// the write handle (MaxOpenConns(1), used by the worker, retention, aggregation
// and alerts) and the read-only handle the query service reads through. In WAL
// mode, readers and the single writer don't block each other.
type dataHandles struct {
	store     *engine.Storage
	repo      *repository.Repository
	roDB      *engine.DB
	queryRepo *repository.Repository
}

// openDataHandles opens the write DB and runs migrations, registers the seed
// keys and the bootstrap admin, then opens the read-only DB. Each handle is
// closed by cleanup, in reverse order of opening.
func openDataHandles(cfg config.Config, logger *slog.Logger, cleanup *closers) (dataHandles, error) {
	store, repo, err := openWriteRepo(cfg, logger)
	if err != nil {
		return dataHandles{}, err
	}
	h := dataHandles{store: store, repo: repo}
	cleanup.addClose(store)

	if err := applySeedKeys(repo, cfg, logger); err != nil {
		return dataHandles{}, err
	}
	if cfg.Auth.AdminUsername != "" && cfg.Auth.AdminPassword != "" {
		if err := bootstrapAdmin(repo, cfg, logger); err != nil {
			return dataHandles{}, err
		}
	}

	roDB, queryRepo, err := openQueryRepo(cfg)
	if err != nil {
		return dataHandles{}, err
	}
	applySpanAttrIndex(queryRepo, cfg, logger)
	h.roDB, h.queryRepo = roDB, queryRepo
	cleanup.addClose(roDB)
	return h, nil
}

// startAlertRunner starts the alert runner and returns the function that stops
// it; cleanup stops it too. Alert reads (ListAlerts, QueryAggregates,
// QueryMetricRollups, every interval) run on the read-only connection so they
// never contend with the single writer connection; the rare trigger write stays
// on the writable repo. SLO counting scans spans on the read-only connection;
// counts and burn state are written on the writable repo.
func startAlertRunner(ctx context.Context, wg *sync.WaitGroup, cleanup *closers, cfg config.Config, logger *slog.Logger, h dataHandles, ratio *tracebuffer.CachedRatioLookup) context.CancelFunc {
	notifier := alert.NewDefaultNotifier(alert.NotifierConfig{}, logger)
	eval := alert.NewEvaluator(h.queryRepo, notifier, logger, ratio)
	eval.SetTriggerWriter(h.repo)
	eval.SetAggregateInterval(parseAggregationInterval(cfg.Tuning.AggregationInterval))
	runner := alert.NewRunner(eval, h.queryRepo, time.Minute, logger)
	runner.SetSLOEvaluator(alert.NewSLOEvaluator(h.queryRepo, h.repo, notifier, logger, ratio))
	alertCtx, cancel := context.WithCancel(ctx)
	cleanup.add(cancel)
	safeGo("alert-runner", wg, func() { runner.Run(alertCtx) })
	return cancel
}
