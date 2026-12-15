package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
	"github.com/wiebe-xyz/spanbarn/internal/worker"
)

const (
	// spanLedgerFinalReportTimeout bounds the last report of a stopping pod,
	// which has to finish inside the termination grace period.
	spanLedgerFinalReportTimeout = 5 * time.Second

	// spanLedgerRetryWait keeps the consumer from spinning on a batch it cannot
	// store.
	spanLedgerRetryWait = 5 * time.Second
)

// startSpanLedgerReports reports the tally's counts until the returned func is
// called, which stops the reports and makes the last one. Call it once the work
// the tally counts has stopped. The reports run on their own context, so a pod
// that has had SIGTERM keeps reporting through its drain.
func startSpanLedgerReports(tally *spanledger.Tally, sink spanledger.Sink, logger *slog.Logger) (finish func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	safeGo("span-ledger-reports", &wg, func() { tally.Run(ctx, spanledger.ReportInterval, sink, logger) })
	return func() {
		cancel()
		wg.Wait()
		finalCtx, done := context.WithTimeout(context.Background(), spanLedgerFinalReportTimeout)
		defer done()
		if err := tally.Report(finalCtx, sink); err != nil {
			logger.Warn("span ledger: last report failed, its spans will read as lost", "error", err)
		}
	}
}

// spanLedgerStore is the ledger's storage side.
type spanLedgerStore interface {
	AddSpanLedgerRows(rows []model.SpanLedgerRow) error
}

// runSpanLedgerConsumer stores the ledger rows on the queue: the readers' reports
// and the counts the writer sends with each span batch ack (#646). A batch it
// cannot store stays on the processing list for the reclaim, because a missing
// exit count reads as loss. The store is one transaction, so a failed one leaves
// nothing to count twice. A writer killed after the commit does replay the batch:
// the ledger then reads high by those rows, and the reclaim warning names it.
func runSpanLedgerConsumer(ctx context.Context, q batchSource[model.SpanLedgerRow], repo spanLedgerStore, logger *slog.Logger) {
	newBatchConsumer("span ledger", q, func(_ context.Context, rows []model.SpanLedgerRow) bool {
		if err := repo.AddSpanLedgerRows(rows); err != nil {
			logger.Warn("span ledger: store failed, leaving rows for the reclaim", "rows", len(rows), "error", err)
			waitSpanLedgerRetry(ctx)
			return false
		}
		return true
	}, logger).run(ctx)
}

func waitSpanLedgerRetry(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(spanLedgerRetryWait):
	}
}

// writerSpanLedger is the writer's whole share of the span ledger in one place:
// the tally of the spans its worker stores, the reports of that tally, the
// consumer that stores the rows on the queue (the readers' reports and the
// counts sent with each batch ack), and the watch that compares the two sides.
type writerSpanLedger struct {
	finish func()
}

// startWriterSpanLedger counts rw's batches and starts the consumer and the
// watch on ctx. The reports run on their own context, so they outlive ctx
// through the drain; Flush ends them.
func startWriterSpanLedger(ctx context.Context, wg *sync.WaitGroup, rw *worker.RedisWorker, repo, queryRepo *repository.Repository, writeQueue *queue.RedisQueue, cfg config.Config, logger *slog.Logger) *writerSpanLedger {
	tally := spanledger.New()
	rw.SetLedger(tally)
	finish := startSpanLedgerReports(tally, func(_ context.Context, rows []model.SpanLedgerRow) error {
		return repo.AddSpanLedgerRows(rows)
	}, logger)
	safeGo("span-ledger-consumer", wg, func() { runSpanLedgerConsumer(ctx, writeQueue.SpanLedger(), repo, logger) })
	watch := service.NewSpanLedgerWatch(queryRepo, writeQueue.Len, logger)
	watch.SetQueueWindow(func(bucket time.Time) service.QueueWindow {
		return service.QueueWindow(writeQueue.Window(bucket))
	})
	watch.SetRecheck(time.Duration(cfg.Storage.SpanLedgerRecheckMinutes) * time.Minute)
	safeGo("span-ledger-watch", wg, func() { watch.Run(ctx) })
	return &writerSpanLedger{finish: finish}
}

// Flush stops the reports and makes the last one. Call it once the worker has
// stopped, so the tally is complete.
func (l *writerSpanLedger) Flush() { l.finish() }
