package worker

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
)

// queuedProcessed adds up the processed counts waiting on the ledger queue.
func queuedProcessed(t *testing.T, mr *miniredis.Miniredis) (processed int64) {
	t.Helper()
	if !mr.Exists(queue.SpanLedgerQueueKey) {
		return 0
	}
	items, err := mr.List(queue.SpanLedgerQueueKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		var rows []model.SpanLedgerRow
		if err := json.Unmarshal([]byte(item), &rows); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			processed += r.Processed
		}
	}
	return processed
}

// A writer killed after the store and before the ack has published no count, so
// the next writer's replay counts the batch once (#646).
func TestAWriterKilledBeforeTheAckCountsTheReplayOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo := &stagedThenCancel{cancel: cancel}
	rw, mr, _ := reclaimWorker(t, repo)
	rw.SetLedger(spanledger.New())
	mr.Lpush(queue.WriteQueueRecentKey, reclaimBatch(t, "s1", "s2", "s3"))

	batch, err := rw.queue.Consume(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Stored, then killed: no ack, and the batch's tally goes with the process.
	killed := &RedisWorker{repo: &mockRepo{}, logger: rw.logger, stageOnly: true}
	killed.processBatch(context.Background(), batch.Records, spanledger.New())
	if got := queuedProcessed(t, mr); got != 0 {
		t.Fatalf("processed = %d before the ack, want 0", got)
	}

	started := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	calls := 0
	rw.now = func() time.Time {
		calls++
		if calls == 1 {
			return started
		}
		return started.Add(queue.ReclaimDelay)
	}
	rw.Run(ctx)

	if got := queuedProcessed(t, mr); got != 3 {
		t.Errorf("processed = %d, want the 3 spans counted once", got)
	}
	if mr.Exists(queue.WriteQueueProcessingKey) {
		t.Error("batch still on the processing list")
	}
}

// A queue that refuses the push still has to give up the batch, and its counts
// wait for the periodic report. A ledger key of the wrong type stands in for the
// refusal a queue at its maxmemory gives.
func TestARefusedLedgerPushKeepsTheCountsAndAcks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo := &stagedThenCancel{cancel: cancel}
	rw, mr, logs := reclaimWorker(t, repo)
	tally := spanledger.New()
	rw.SetLedger(tally)
	if err := mr.Set(queue.SpanLedgerQueueKey, "not a list"); err != nil {
		t.Fatal(err)
	}
	mr.Lpush(queue.WriteQueueRecentKey, reclaimBatch(t, "s1", "s2"))

	rw.Run(ctx)

	if processed, _ := ledgerTotals(t, tally); processed != 2 {
		t.Errorf("tally holds %d processed, want 2:\n%s", processed, logs)
	}
	if mr.Exists(queue.WriteQueueProcessingKey) {
		t.Errorf("batch still on the processing list:\n%s", logs)
	}
}
