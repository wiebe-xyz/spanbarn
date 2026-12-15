package worker

import (
	"context"

	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/spanexit"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
)

// SetLedger makes the worker count the spans it handles (#471). The counts of a
// batch leave for the ledger queue with its ack. t holds only those the queue
// refused, for the periodic report.
func (w *RedisWorker) SetLedger(t *spanledger.Tally) {
	w.ledger = t
}

// SetExits makes the worker count the spans it gives up on (#671).
func (w *RedisWorker) SetExits(c *spanexit.Counter) {
	w.exits = c
}

// noteLost counts spans the worker gave up on at reason.
func (w *RedisWorker) noteLost(reason spanexit.Reason, lost []repository.Span) {
	ids := make([]string, len(lost))
	for i := range lost {
		ids[i] = lost[i].TraceID
	}
	w.exits.AddIDs(reason, ids)
}

// batchLedger returns the tally of one batch, nil in a mode without a ledger.
func (w *RedisWorker) batchLedger() *spanledger.Tally {
	if w.ledger == nil {
		return nil
	}
	return spanledger.New()
}

// settleLedger counts a handled batch: every span as processed except those in
// lost, which the worker gave up on. A batch that goes back to the queue is not
// handled yet and is counted when it comes round again.
func settleLedger(counts *spanledger.Tally, spans, lost []repository.Span) {
	for i := range spans {
		counts.Add(spanledger.Processed, spans[i].ProjectID, spans[i].StartTimeUs, []byte(spans[i].Attributes), 1)
	}
	for i := range lost {
		counts.Add(spanledger.Processed, lost[i].ProjectID, lost[i].StartTimeUs, []byte(lost[i].Attributes), -1)
		counts.Add(spanledger.Failed, lost[i].ProjectID, lost[i].StartTimeUs, []byte(lost[i].Attributes), 1)
	}
}

// ack removes a finished batch from the processing list and hands its counts to
// the ledger queue in the same step. Counted in memory until the next report, a
// writer killed in between had stored and acked spans that then read as lost
// (#646). A shutdown does not cancel it, or the next writer would replay a batch
// this one stored.
func (w *RedisWorker) ack(ctx context.Context, batch *queue.SpanBatch, counts *spanledger.Tally) {
	ctx = context.WithoutCancel(ctx)
	rows := counts.Take()
	err := w.queue.AckWithLedger(ctx, batch, rows)
	if queue.ServerRefused(err) {
		// A queue at its maxmemory refuses the push. The batch still has to leave
		// the list, so its counts wait in memory for the periodic report.
		w.events.add(EventLedgerRefused, 1)
		w.logger.Warn("redis worker: queue refused the ledger counts, keeping them for the next report", "error", err)
		if err = w.queue.Ack(ctx, batch); err == nil {
			w.ledger.Merge(rows)
		}
	}
	if err != nil {
		// A batch still on the list replays and is counted then.
		w.events.add(EventAckFailed, 1)
		w.logger.Warn("redis worker: ack failed, the batch will replay", "spans", len(batch.Records), "error", err)
	}
}
