package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/wiebe-xyz/spanbarn/internal/config"
	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/queue"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/worker"
)

// lockedBuffer lets a test read what goroutines logged.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitGroupDone reports whether wg finishes within d.
func waitGroupDone(wg *sync.WaitGroup, d time.Duration) bool {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

func defaultConfig(t *testing.T) config.Config {
	t.Helper()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "SPANBARN_") {
			t.Setenv(name, "")
		}
	}
	return config.Load()
}

// wireRetention is the one place both modes start retention and the two
// compactors. It must warn about the obsolete env once, hand back the worker
// for its stats, and leave every goroutine it started stopping on ctx.
func TestWireRetentionStartsWorkersAndStopsThemOnCancel(t *testing.T) {
	repo, _ := testRepo(t)
	cfg := defaultConfig(t)
	cfg.Retention.FullHours = 48
	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	got := wireRetention(ctx, &wg, cfg, logger, repo, repo)
	if got == nil {
		t.Fatal("wireRetention returned no worker: the storage stats have nothing to read")
	}
	cancel()
	if !waitGroupDone(&wg, 5*time.Second) {
		t.Fatal("a goroutine wireRetention started still runs after its context ended")
	}

	out := logs.String()
	if n := strings.Count(out, "SPANBARN_RETENTION_FULL_HOURS is obsolete"); n != 1 {
		t.Errorf("obsolete-env warning logged %d times, want once:\n%s", n, out)
	}
	if !strings.Contains(out, "retention worker stopped") {
		t.Errorf("the retention worker never ran to its stop:\n%s", out)
	}
}

func TestWireRetentionStaysQuietWithoutObsoleteEnv(t *testing.T) {
	repo, _ := testRepo(t)
	cfg := defaultConfig(t)
	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wireRetention(ctx, &wg, cfg, logger, repo, repo)
	cancel()
	if !waitGroupDone(&wg, 5*time.Second) {
		t.Fatal("a goroutine wireRetention started still runs after its context ended")
	}
	if strings.Contains(logs.String(), "obsolete") {
		t.Errorf("warned about an env that is not set:\n%s", logs.String())
	}
}

// startWriterSpanLedger owns the writer's consumer for the rows on the ledger
// queue and ends it with its context; Flush is safe to call once the worker
// stopped.
func TestWriterSpanLedgerStoresQueuedRowsAndStops(t *testing.T) {
	// A file database: the consumer stores from its own goroutine, and every
	// connection to ":memory:" is a database of its own.
	store, err := engine.OpenStorage(context.Background(), filepath.Join(t.TempDir(), "spanbarn.db"),
		engine.StorageOptions{CacheMB: 2, AttachCacheMB: 2})
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	repo := repository.ForStorage(store)
	queryRepo := repo
	project, err := repo.CreateProject("ledger-start", "Ledger start")
	if err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	q, err := queue.NewRedisQueueWithRetry(context.Background(), "redis://"+mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close() })

	logger := slog.New(slog.DiscardHandler)
	rw := worker.NewRedisWorker(q, &workerRepoAdapter{repo: repo}, logger)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	ledger := startWriterSpanLedger(ctx, &wg, rw, repo, queryRepo, q, defaultConfig(t), logger)

	bucket := model.SpanLedgerBucket(time.Now().Add(-2 * time.Hour).UnixMicro())
	rows := []model.SpanLedgerRow{{Bucket: bucket, ProjectID: project.ID, Accepted: 7, Forwarded: 7}}
	if err := q.PublishSpanLedger(context.Background(), rows); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		stored, err := repo.ListSpanLedger(context.Background(), project.ID, time.Unix(bucket, 0), time.Unix(bucket+1, 0))
		if err != nil {
			t.Fatal(err)
		}
		if len(stored) == 1 && stored[0].Accepted == 7 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the consumer never stored the queued ledger rows; stored = %+v", stored)
		}
		time.Sleep(20 * time.Millisecond)
	}

	cancel()
	// The consumer sits in a blocking claim of up to five seconds, and go-redis
	// does not end that call when the context is cancelled. Waiting for it to run
	// out raced the five-second wait below on a busy host. A row on the queue ends
	// the claim at once, which is the signal the consumer stops on: it stores the
	// row, sees the cancelled context and returns.
	if err := q.PublishSpanLedger(context.Background(), []model.SpanLedgerRow{{Bucket: bucket + model.SpanLedgerBucketSeconds, ProjectID: project.ID, Accepted: 1, Forwarded: 1}}); err != nil {
		t.Fatal(err)
	}
	if !waitGroupDone(&wg, 5*time.Second) {
		t.Fatal("the ledger consumer or watch still runs after its context ended")
	}
	done := make(chan struct{})
	go func() { ledger.Flush(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Flush did not return")
	}
}
