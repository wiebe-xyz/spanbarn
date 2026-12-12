package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

// newDeadQueue returns a queue whose Redis server is gone: every command fails.
func newDeadQueue(t *testing.T) *RedisQueue {
	t.Helper()
	q, mr := newTestQueue(t)
	mr.Close()
	return q
}

func spanAt(id string, start time.Time) model.SpanRecord {
	return model.SpanRecord{ProjectID: 1, TraceID: "t1", SpanID: id, StartTimeUs: start.UnixMicro()}
}

func decodeSpans(t *testing.T, raw string) []model.SpanRecord {
	t.Helper()
	var out []model.SpanRecord
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Fresh spans go to the queue the writer drains first; a replayed old trace must
// not starve them.
func TestPublishRoutesByAgeOfTheNewestSpan(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	cases := []struct {
		name    string
		records []model.SpanRecord
		wantKey string
	}{
		{"fresh spans", []model.SpanRecord{spanAt("a", now)}, WriteQueueRecentKey},
		{"old spans", []model.SpanRecord{spanAt("a", now.Add(-time.Hour))}, WriteQueueBacklogKey},
		{"one fresh span among old ones", []model.SpanRecord{spanAt("a", now.Add(-time.Hour)), spanAt("b", now)}, WriteQueueRecentKey},
		{"spans without a start time", []model.SpanRecord{{ProjectID: 1, SpanID: "a"}}, WriteQueueBacklogKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, mr := newTestQueue(t)
			if err := q.Publish(ctx, tc.records); err != nil {
				t.Fatal(err)
			}
			items, _ := mr.List(tc.wantKey)
			if len(items) != 1 {
				t.Fatalf("%s holds %d items, want 1 (recent=%v backlog=%v)", tc.wantKey, len(items), mr.Exists(WriteQueueRecentKey), mr.Exists(WriteQueueBacklogKey))
			}
			if got := decodeSpans(t, items[0]); len(got) != len(tc.records) {
				t.Errorf("item carries %d spans, want %d", len(got), len(tc.records))
			}
		})
	}
}

func TestPublishSplitsLargeBatchesIntoItems(t *testing.T) {
	q, mr := newTestQueue(t)
	records := make([]model.SpanRecord, 2*maxRecordsPerItem+1)
	for i := range records {
		records[i] = spanAt(fmt.Sprintf("s%d", i), time.Now())
	}
	if err := q.Publish(context.Background(), records); err != nil {
		t.Fatal(err)
	}
	items, _ := mr.List(WriteQueueRecentKey)
	if len(items) != 3 {
		t.Fatalf("queue holds %d items, want 3", len(items))
	}
	total := 0
	for _, raw := range items {
		n := len(decodeSpans(t, raw))
		if n > maxRecordsPerItem {
			t.Errorf("an item carries %d spans, over the %d cap", n, maxRecordsPerItem)
		}
		total += n
	}
	if total != len(records) {
		t.Errorf("items carry %d spans in all, want %d", total, len(records))
	}
}

func TestPublishReportsAnUnreachableQueue(t *testing.T) {
	err := newDeadQueue(t).Publish(context.Background(), []model.SpanRecord{spanAt("a", time.Now())})
	if err == nil || !strings.Contains(err.Error(), "queue: lpush") {
		t.Fatalf("Publish error = %v, want an lpush failure", err)
	}
}

func TestPublishNothingTouchesNoQueue(t *testing.T) {
	q, mr := newTestQueue(t)
	if err := q.Publish(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if keys := mr.Keys(); len(keys) != 0 {
		t.Errorf("publishing nothing created %v", keys)
	}
}

func TestLenAndDepthsCountEveryQueue(t *testing.T) {
	ctx := context.Background()
	q, mr := newTestQueue(t)
	mr.Lpush(WriteQueueRecentKey, testBatch(t, "a"))
	mr.Lpush(WriteQueueRecentKey, testBatch(t, "b"))
	mr.Lpush(WriteQueueBacklogKey, testBatch(t, "c"))
	mr.Lpush(MetricsQueueKey, "[]")
	mr.Lpush(LogsQueueKey, "[]")
	mr.Lpush(LogsQueueKey, "[]")
	// A batch being written is not backlog.
	mr.Lpush(WriteQueueProcessingKey, testBatch(t, "d"))

	n, err := q.Len(ctx)
	if err != nil || n != 3 {
		t.Fatalf("Len = %d, %v, want 3 batches over recent and backlog", n, err)
	}
	want := map[string]int64{"spans": 3, "metrics": 1, "logs": 2}
	got := q.Depths(ctx)
	for label, depth := range want {
		if got[label] != depth {
			t.Errorf("Depths[%q] = %d, want %d", label, got[label], depth)
		}
	}
	if len(got) != len(want) {
		t.Errorf("Depths = %v, want only %v", got, want)
	}
}

// A queue that cannot be read reports nothing rather than a depth of zero, so a
// dashboard shows a gap and not an empty queue.
func TestLenAndDepthsOnAnUnreachableQueue(t *testing.T) {
	q := newDeadQueue(t)
	if _, err := q.Len(context.Background()); err == nil {
		t.Error("Len on a dead queue returned no error")
	}
	if got := q.Depths(context.Background()); len(got) != 0 {
		t.Errorf("Depths on a dead queue = %v, want no labels", got)
	}
	if _, _, ok := q.MemoryUse(context.Background()); ok {
		t.Error("MemoryUse on a dead queue reported ok")
	}
}

func TestNewRedisQueue(t *testing.T) {
	t.Run("connects", func(t *testing.T) {
		_, mr := newTestQueue(t)
		q, err := NewRedisQueue("redis://" + mr.Addr())
		if err != nil {
			t.Fatal(err)
		}
		if err := q.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Run("rejects a malformed url", func(t *testing.T) {
		if _, err := NewRedisQueue("http://localhost:6379"); err == nil || !strings.Contains(err.Error(), "parse redis url") {
			t.Fatalf("error = %v, want a parse failure", err)
		}
	})
	t.Run("fails when nothing answers", func(t *testing.T) {
		_, mr := newTestQueue(t)
		addr := mr.Addr()
		mr.Close()
		if _, err := NewRedisQueue("redis://" + addr + fastRetry); err == nil || !strings.Contains(err.Error(), "redis ping") {
			t.Fatalf("error = %v, want a ping failure", err)
		}
	})
}

func TestNewRedisQueueWithRetry(t *testing.T) {
	t.Run("rejects a malformed url", func(t *testing.T) {
		if _, err := NewRedisQueueWithRetry(context.Background(), "http://localhost:6379"); err == nil || !strings.Contains(err.Error(), "parse redis url") {
			t.Fatalf("error = %v, want a parse failure", err)
		}
	})
	// The writer pod can start before the queue pod; it keeps trying until its
	// own shutdown cancels it.
	t.Run("stops retrying when cancelled", func(t *testing.T) {
		_, mr := newTestQueue(t)
		addr := mr.Addr()
		mr.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err := NewRedisQueueWithRetry(ctx, "redis://"+addr)
		if err == nil || !strings.Contains(err.Error(), "context cancelled") {
			t.Fatalf("error = %v, want the cancelled wait", err)
		}
	})
}

func TestAckWithLedger(t *testing.T) {
	ctx := context.Background()
	rows := []model.SpanLedgerRow{{ProjectID: 1, Accepted: 3}, {ProjectID: 2, Accepted: 4}}

	// Without counts there is nothing to queue, and the ack is the plain one.
	t.Run("no rows acks the batch alone", func(t *testing.T) {
		q, mr := newTestQueue(t)
		mr.Lpush(WriteQueueRecentKey, testBatch(t, "a"))
		batch, err := q.Consume(ctx)
		if err != nil || batch == nil {
			t.Fatalf("Consume = %+v, %v", batch, err)
		}
		if err := q.AckWithLedger(ctx, batch, nil); err != nil {
			t.Fatal(err)
		}
		if mr.Exists(WriteQueueProcessingKey) || mr.Exists(SpanLedgerQueueKey) {
			t.Errorf("keys after ack: %v, want none", mr.Keys())
		}
	})

	// The counts and the ack land together, so a batch that replays has counted
	// nothing yet (#646).
	t.Run("rows are queued as the batch leaves the processing list", func(t *testing.T) {
		q, mr := newTestQueue(t)
		mr.Lpush(WriteQueueRecentKey, testBatch(t, "a"))
		batch, err := q.Consume(ctx)
		if err != nil || batch == nil {
			t.Fatalf("Consume = %+v, %v", batch, err)
		}
		if err := q.AckWithLedger(ctx, batch, rows); err != nil {
			t.Fatal(err)
		}
		if mr.Exists(WriteQueueProcessingKey) {
			t.Error("batch still on the processing list")
		}
		queued, _ := mr.List(SpanLedgerQueueKey)
		if len(queued) != 1 {
			t.Fatalf("ledger queue holds %d items, want 1", len(queued))
		}
		var got []model.SpanLedgerRow
		if err := json.Unmarshal([]byte(queued[0]), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(rows) || got[0] != rows[0] || got[1] != rows[1] {
			t.Errorf("queued rows = %+v, want %+v", got, rows)
		}
		// The writer's own ledger consumer reads them back.
		read, err := q.SpanLedger().Consume(ctx)
		if err != nil || read == nil || len(read.Records) != len(rows) {
			t.Fatalf("SpanLedger().Consume = %+v, %v", read, err)
		}
	})

	t.Run("an unreachable queue is an error", func(t *testing.T) {
		q := newDeadQueue(t)
		err := q.AckWithLedger(ctx, &SpanBatch{raw: "x"}, rows)
		if err == nil || !strings.Contains(err.Error(), "ack with span ledger") {
			t.Fatalf("error = %v, want the transaction failure", err)
		}
		if ServerRefused(err) {
			t.Error("a dead connection reads as the server refusing the command")
		}
	})

	// A server that answers with an error ran no command; a lost reply leaves
	// that open. The writer retries only the first.
	t.Run("a refusal by the server is told apart from a lost reply", func(t *testing.T) {
		q, mr := newTestQueue(t)
		if err := mr.Set(SpanLedgerQueueKey, "not a list"); err != nil {
			t.Fatal(err)
		}
		mr.Lpush(WriteQueueRecentKey, testBatch(t, "a"))
		batch, err := q.Consume(ctx)
		if err != nil || batch == nil {
			t.Fatalf("Consume = %+v, %v", batch, err)
		}
		err = q.AckWithLedger(ctx, batch, rows)
		if err == nil {
			t.Fatal("AckWithLedger onto a key of the wrong type returned no error")
		}
		if !ServerRefused(err) {
			t.Errorf("ServerRefused(%v) = false, want true", err)
		}
	})
}

func TestServerRefused(t *testing.T) {
	if !ServerRefused(fmt.Errorf("wrapped: %w", redis.Error(nil))) && ServerRefused(errors.New("plain")) {
		t.Fatal("a plain error reads as a server refusal")
	}
	if ServerRefused(nil) {
		t.Error("ServerRefused(nil) = true")
	}
	if ServerRefused(errors.New("i/o timeout")) {
		t.Error("a lost reply reads as a server refusal")
	}
}

// The three small queues share publishBatch, so one table covers the batch size,
// the key and the error text of each.
func TestPublishBatchSplitsAtTheBatchSize(t *testing.T) {
	ctx := context.Background()
	over := 500 + 1
	cases := []struct {
		name    string
		key     string
		publish func(*RedisQueue) error
	}{
		{"logs", LogsQueueKey, func(q *RedisQueue) error {
			return q.PublishLogs(ctx, make([]model.LogRecord, over))
		}},
		{"metrics", MetricsQueueKey, func(q *RedisQueue) error {
			return q.PublishMetrics(ctx, make([]model.MetricRecord, over))
		}},
		{"span-ledger", SpanLedgerQueueKey, func(q *RedisQueue) error {
			return q.PublishSpanLedger(ctx, make([]model.SpanLedgerRow, over))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, mr := newTestQueue(t)
			if err := tc.publish(q); err != nil {
				t.Fatal(err)
			}
			if items, _ := mr.List(tc.key); len(items) != 2 {
				t.Fatalf("%s holds %d items, want 2 (500 + 1)", tc.key, len(items))
			}
			err := tc.publish(newDeadQueue(t))
			if err == nil || !strings.Contains(err.Error(), "lpush "+tc.name) {
				t.Errorf("error on a dead queue = %v, want an lpush %s failure", err, tc.name)
			}
		})
	}
}

// The reader pods hand logs and metrics to the writer through these wrappers.
func TestPublishersHandRecordsToTheWriter(t *testing.T) {
	ctx := context.Background()
	q, _ := newTestQueue(t)

	if err := NewLogsPublisher(q).InsertLogs(ctx, []model.LogRecord{{ProjectID: 1, Body: "a"}}); err != nil {
		t.Fatal(err)
	}
	logs, err := q.Logs().Consume(ctx)
	if err != nil || logs == nil || len(logs.Records) != 1 || logs.Records[0].Body != "a" {
		t.Fatalf("Logs().Consume = %+v, %v", logs, err)
	}

	if err := NewMetricsPublisher(q).InsertMetrics(ctx, []model.MetricRecord{{ProjectID: 1, Name: "m"}}); err != nil {
		t.Fatal(err)
	}
	metrics, err := q.Metrics().Consume(ctx)
	if err != nil || metrics == nil || len(metrics.Records) != 1 || metrics.Records[0].Name != "m" {
		t.Fatalf("Metrics().Consume = %+v, %v", metrics, err)
	}
}

func TestBatchQueueOnAnUnreachableQueue(t *testing.T) {
	ctx := context.Background()
	q := newDeadQueue(t)
	b := q.Logs()
	if _, err := b.Consume(ctx); err == nil || !strings.Contains(err.Error(), "claim logs") {
		t.Errorf("Consume error = %v, want a claim failure", err)
	}
	if err := b.Ack(ctx, &Batch[model.LogRecord]{raw: "x"}); err == nil || !strings.Contains(err.Error(), "lrem") {
		t.Errorf("Ack error = %v, want an lrem failure", err)
	}
	if _, err := b.Reclaim(ctx); err == nil || !strings.Contains(err.Error(), "reclaim") {
		t.Errorf("Reclaim error = %v, want a reclaim failure", err)
	}
	if _, err := q.Consume(ctx); err == nil || !strings.Contains(err.Error(), "queue: claim") {
		t.Errorf("span Consume error = %v, want a claim failure", err)
	}
}

// A batch that does not parse counts no records but still leaves the list.
func TestReclaimCountsABatchThatDoesNotParseAsNoRecords(t *testing.T) {
	q, mr := newTestQueue(t)
	mr.Lpush(WriteQueueProcessingKey, "not json")
	mr.Lpush(WriteQueueProcessingKey, testBatch(t, "a", "b"))

	got, err := q.Reclaim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != (Reclaimed{Batches: 2, Records: 2}) {
		t.Errorf("Reclaim = %+v, want 2 batches carrying 2 records", got)
	}
}

func TestConsumeBatchErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("unparsable item", func(t *testing.T) {
		q, mr := newTestQueue(t)
		mr.Lpush(TouchQueueKey, "not json")
		if _, err := q.ConsumeAPIKeyTouches(ctx); err == nil || !strings.Contains(err.Error(), "unmarshal apikey-touch") {
			t.Fatalf("error = %v, want an unmarshal failure", err)
		}
	})
	t.Run("unreachable queue", func(t *testing.T) {
		q := newDeadQueue(t)
		if _, err := q.ConsumeAPIKeyTouches(ctx); err == nil || !strings.Contains(err.Error(), "brpop apikey-touch") {
			t.Fatalf("error = %v, want a brpop failure", err)
		}
	})
	t.Run("empty queue", func(t *testing.T) {
		q, _ := newTestQueue(t)
		q.client.Options().ReadTimeout = 50 * time.Millisecond
		ids, err := q.ConsumeAPIKeyTouches(ctx)
		if err != nil || ids != nil {
			t.Fatalf("ConsumeAPIKeyTouches = %v, %v, want nil, nil", ids, err)
		}
	})
}

func TestTouchPublisherPublishesOncePerInterval(t *testing.T) {
	ctx := context.Background()
	q, _ := newTestQueue(t)
	p := NewTouchPublisher(q, time.Minute, nil)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	p.now = func() time.Time { return now }

	for i := 0; i < 5; i++ {
		if err := p.TouchAPIKey(7); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.TouchAPIKey(8); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if err := p.TouchAPIKey(7); err != nil {
		t.Fatal(err)
	}

	var got []int64
	for {
		ids, err := q.ConsumeAPIKeyTouches(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if ids == nil {
			break
		}
		got = append(got, ids...)
	}
	if len(got) != 3 {
		t.Fatalf("published touches = %v, want key 7, key 8, key 7 again", got)
	}
}

// Authorize ignores the result, so a dead queue must not fail a request.
func TestTouchPublisherLogsAFailureAndReportsSuccess(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	p := NewTouchPublisher(newDeadQueue(t), time.Minute, logger)

	if err := p.TouchAPIKey(7); err != nil {
		t.Fatalf("TouchAPIKey = %v, want nil: a failed touch must not fail authentication", err)
	}
	if !strings.Contains(buf.String(), "failed to publish api key touch") {
		t.Errorf("log = %q, want the failed touch", buf.String())
	}

	// Without a logger the failure is dropped silently.
	if err := NewTouchPublisher(newDeadQueue(t), time.Minute, nil).TouchAPIKey(7); err != nil {
		t.Errorf("TouchAPIKey with no logger = %v, want nil", err)
	}
}
