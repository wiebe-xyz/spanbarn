package worker

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
)

func events(rw *RedisWorker) map[string]int64 {
	out := map[string]int64{}
	for _, name := range QueueEventNames {
		out[name] = rw.QueueEvent(name)
	}
	return out
}

func wantEvents(t *testing.T, rw *RedisWorker, want map[string]int64) {
	t.Helper()
	got := events(rw)
	for _, name := range QueueEventNames {
		if got[name] != want[name] {
			t.Errorf("event %s = %d, want %d (all: %v)", name, got[name], want[name], got)
		}
	}
}

func TestQueueEventOfAnUnknownNameIsZero(t *testing.T) {
	rw, _, _ := reclaimWorker(t, &mockRepo{})
	if got := rw.QueueEvent("nope"); got != 0 {
		t.Errorf("QueueEvent(nope) = %d, want 0", got)
	}
	rw.events.add("nope", 5) // an unknown name changes nothing
	wantEvents(t, rw, nil)
}

func TestReclaimCountsTheBatchesAndSpansItMovedBack(t *testing.T) {
	rw, mr, _ := reclaimWorker(t, &mockRepo{})
	mr.Lpush(queue.WriteQueueProcessingKey, reclaimBatch(t, "s1"))
	mr.Lpush(queue.WriteQueueProcessingKey, reclaimBatch(t, "s2", "s3"))

	rw.reclaim(context.Background())

	wantEvents(t, rw, map[string]int64{EventReclaimedBatch: 2, EventReclaimedSpans: 3})
}

func TestReclaimOfNothingCountsNothing(t *testing.T) {
	rw, _, _ := reclaimWorker(t, &mockRepo{})
	rw.reclaim(context.Background())
	wantEvents(t, rw, nil)
}

func TestReclaimFailureIsCounted(t *testing.T) {
	rw, mr, _ := reclaimWorker(t, &mockRepo{})
	mr.Close()
	rw.reclaim(context.Background())
	wantEvents(t, rw, map[string]int64{EventReclaimFailed: 1})
}

// cancelOnLog cancels the worker's context once it logs, so Run returns without
// waiting out its one second backoff.
type cancelOnLog struct {
	slog.Handler
	cancel context.CancelFunc
}

func (h cancelOnLog) Handle(ctx context.Context, r slog.Record) error {
	h.cancel()
	return h.Handler.Handle(ctx, r)
}

func TestFailedConsumeIsCounted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rw, mr, _ := reclaimWorker(t, &mockRepo{})
	rw.logger = slog.New(cancelOnLog{Handler: rw.logger.Handler(), cancel: cancel})
	started := time.Date(2026, 12, 12, 2, 0, 0, 0, time.UTC)
	rw.now = func() time.Time { return started }
	mr.Close()

	rw.Run(ctx)

	wantEvents(t, rw, map[string]int64{EventConsumeFailed: 1})
}

func ledgerCounts() *spanledger.Tally {
	counts := spanledger.New()
	counts.Add(spanledger.Processed, 1, time.Now().UnixMicro(), nil, 1)
	return counts
}

func TestFailedAckIsCounted(t *testing.T) {
	ctx := context.Background()
	rw, mr, _ := reclaimWorker(t, &mockRepo{})
	rw.SetLedger(spanledger.New())
	mr.Lpush(queue.WriteQueueRecentKey, reclaimBatch(t, "s1"))
	batch, err := rw.queue.Consume(ctx)
	if err != nil || batch == nil {
		t.Fatalf("Consume = %+v, %v", batch, err)
	}
	mr.Close()

	rw.ack(ctx, batch, ledgerCounts())

	wantEvents(t, rw, map[string]int64{EventAckFailed: 1})
}

func TestRefusedLedgerCountsAreCountedAndTheAckStillLands(t *testing.T) {
	ctx := context.Background()
	rw, mr, _ := reclaimWorker(t, &mockRepo{})
	rw.SetLedger(spanledger.New())
	if err := mr.Set(queue.SpanLedgerQueueKey, "not a list"); err != nil {
		t.Fatal(err)
	}
	mr.Lpush(queue.WriteQueueRecentKey, reclaimBatch(t, "s1"))
	batch, err := rw.queue.Consume(ctx)
	if err != nil || batch == nil {
		t.Fatalf("Consume = %+v, %v", batch, err)
	}

	rw.ack(ctx, batch, ledgerCounts())

	wantEvents(t, rw, map[string]int64{EventLedgerRefused: 1})
	if mr.Exists(queue.WriteQueueProcessingKey) {
		t.Error("the batch is still on the processing list")
	}
}
