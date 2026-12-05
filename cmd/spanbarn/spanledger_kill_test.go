package main

import (
	"context"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/service"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
	"github.com/wiebe-xyz/spanbarn/internal/worker"
)

// stopAfterStaging stops the worker once its batch is stored.
type stopAfterStaging struct {
	workerRepoAdapter
	stop context.CancelFunc
}

func (s *stopAfterStaging) InsertSpansStaging(ctx context.Context, spans []repository.Span) error {
	defer s.stop()
	return s.workerRepoAdapter.InsertSpansStaging(ctx, spans)
}

// drainLedgerQueue stores what waits on the ledger queue, as the next writer's
// consumer does.
func drainLedgerQueue(t *testing.T, mr *miniredis.Miniredis, q *queue.RedisQueue, repo *repository.Repository) {
	t.Helper()
	for mr.Exists(queue.SpanLedgerQueueKey) {
		batch, err := q.SpanLedger().Consume(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.AddSpanLedgerRows(batch.Records); err != nil {
			t.Fatal(err)
		}
		if err := q.SpanLedger().Ack(context.Background(), batch); err != nil {
			t.Fatal(err)
		}
	}
}

// A writer killed after it stored a batch and before its next report leaves the
// ledger complete: the processed counts left the process with the ack (#646).
func TestKilledWriterLeavesNoFalseLedgerLoss(t *testing.T) {
	repo, _ := testRepo(t)
	project, err := repo.CreateProject("ledger", "Ledger")
	if err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	q, err := queue.NewRedisQueueWithRetry(context.Background(), "redis://"+mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close() })

	// A bucket old enough to be settled, so a missing exit reads as loss.
	start := time.Now().Add(-2 * time.Hour)
	records := make([]model.SpanRecord, 60)
	for i := range records {
		records[i] = model.SpanRecord{ProjectID: project.ID, TraceID: "t1", SpanID: "s" + strconv.Itoa(i),
			Name: "op", Service: "svc", Status: "OK", StartTimeUs: start.UnixMicro()}
	}
	bucket := model.SpanLedgerBucket(start.UnixMicro())
	reader := []model.SpanLedgerRow{{Bucket: bucket, ProjectID: project.ID, Accepted: 60, Forwarded: 60}}
	if err := repo.AddSpanLedgerRows(reader); err != nil {
		t.Fatal(err)
	}
	if err := q.Publish(context.Background(), records); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &stopAfterStaging{workerRepoAdapter: workerRepoAdapter{repo: repo}, stop: cancel}
	rw := worker.NewRedisWorker(q, store, slog.New(slog.DiscardHandler))
	rw.SetStagingMode(true)
	rw.SetLedger(spanledger.New())
	rw.Run(ctx)
	// The kill: the tally is never reported and goes with the process.

	drainLedgerQueue(t, mr, q, repo)

	entries, err := service.NewQueryService(repo, slog.New(slog.DiscardHandler), nil).
		SpanLedger(context.Background(), project.ID, time.Unix(bucket, 0), time.Unix(bucket+1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].Settled {
		t.Fatalf("entries = %+v, want one settled bucket", entries)
	}
	if entries[0].Processed != 60 || entries[0].LostSpans != 0 {
		t.Errorf("processed = %d, lost = %d, want 60 stored spans and no loss", entries[0].Processed, entries[0].LostSpans)
	}
}
