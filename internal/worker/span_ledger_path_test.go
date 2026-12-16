package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
)

// A known number of spans goes through the whole ledger path: two readers count
// them as accepted and forwarded, a report fails once and is kept for the next,
// the records cross the spool and queue as JSON, the writer settles them, and
// the stored rows are read per bucket. Every environment and project of every
// bucket must read zero loss (#671).
func TestSpanLedgerPathCountsEverySpanOnceAcrossBucketsAndPods(t *testing.T) {
	db, err := engine.NewDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := engine.MigrateSingleFile(context.Background(), db.DB); err != nil {
		t.Fatal(err)
	}
	store := repository.NewRepository(db.DB)

	boundary := time.Now().Add(-2 * time.Hour).Truncate(5 * time.Minute)
	envs := []string{"", "production", "staging", "Testing", "dev <x>&y", "ünï"}
	var records []model.SpanRecord
	for i := 0; i < 3000; i++ {
		attrs := `{"http.method":"GET"}`
		if env := envs[i%len(envs)]; env != "" {
			b, _ := json.Marshal(map[string]any{"deployment.environment": env, "http.method": "GET"})
			attrs = string(b)
		}
		start := boundary.Add(time.Duration(i-1500) * 200 * time.Millisecond)
		records = append(records, model.SpanRecord{
			ProjectID: int64(1 + i%3), TraceID: fmt.Sprintf("t%d", i/4), SpanID: fmt.Sprintf("s%d", i),
			Name: "op", Service: "svc", Status: "OK", DurationUs: 10, StartTimeUs: start.UnixMicro(),
			Attributes: json.RawMessage(attrs),
		})
	}

	failFirst := true
	sink := func(_ context.Context, rows []model.SpanLedgerRow) error {
		if failFirst {
			failFirst = false
			return errors.New("queue timeout")
		}
		return store.AddSpanLedgerRows(rows)
	}
	readers := []*spanledger.Tally{spanledger.New(), spanledger.New()}
	for i := range records {
		r := readers[i%2]
		r.Add(spanledger.Accepted, records[i].ProjectID, records[i].StartTimeUs, records[i].Attributes, 1)
		r.Add(spanledger.Forwarded, records[i].ProjectID, records[i].StartTimeUs, records[i].Attributes, 1)
	}
	ctx := context.Background()
	for _, r := range readers {
		_ = r.Report(ctx, sink) // the first one fails and keeps its counts
		if err := r.Report(ctx, sink); err != nil {
			t.Fatal(err)
		}
	}

	writer := spanledger.New()
	rw := &RedisWorker{repo: &mockRepo{}, logger: slog.Default()}
	rw.SetAccumulator(&mockAccumulator{})
	rw.SetConfig(WorkerConfig{SlowThresholdUs: 1_000_000})
	for i := 0; i < len(records); i += 100 {
		batch := records[i:min(i+100, len(records))]
		wire, err := json.Marshal(batch) // the spool and the queue carry JSON
		if err != nil {
			t.Fatal(err)
		}
		var got []model.SpanRecord
		if err := json.Unmarshal(wire, &got); err != nil {
			t.Fatal(err)
		}
		rw.processBatch(ctx, got, writer)
	}
	if err := store.AddSpanLedgerRows(writer.Take()); err != nil {
		t.Fatal(err)
	}

	rows, err := store.ListSpanLedger(ctx, 0, boundary.Add(-time.Hour), boundary.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var accepted, processed int64
	for _, r := range rows {
		accepted += r.Accepted
		processed += r.Processed
		if r.Accepted != r.Processed {
			t.Errorf("bucket %d project %d environment %q: accepted %d, processed %d", r.Bucket, r.ProjectID, r.Environment, r.Accepted, r.Processed)
		}
	}
	if accepted != int64(len(records)) || processed != int64(len(records)) {
		t.Errorf("accepted %d, processed %d, want %d each", accepted, processed, len(records))
	}
}
