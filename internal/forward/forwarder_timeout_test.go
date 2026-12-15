package forward

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
)

// timeoutThenOK refuses the first fails publishes with the error the queue
// client returns when an LPUSH times out, then accepts.
type timeoutThenOK struct {
	fails int
	calls int
	got   []model.SpanRecord
}

func (p *timeoutThenOK) Publish(_ context.Context, records []model.SpanRecord) error {
	p.calls++
	if p.calls <= p.fails {
		timeout := &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}
		return fmt.Errorf("queue: lpush: %w", timeout)
	}
	p.got = append(p.got, records...)
	return nil
}

// An LPUSH that times out during a node stall (SPA-79, issue 671) must not cost
// the batch: the cursor stays, the same batch goes out on the retry, and the
// ledger counts nothing as failed.
func TestRedisForwarderResendsABatchAfterAnLpushTimeout(t *testing.T) {
	const n = 7
	var logs bytes.Buffer
	tally := spanledger.New()
	pub := &timeoutThenOK{fails: 2}
	f := &RedisForwarder{
		spool:  spoolWith(t, n),
		queue:  pub,
		logger: slog.New(slog.NewTextHandler(&logs, nil)),
		ledger: tally,
	}
	ctx := context.Background()

	cursor := int64(0)
	for attempt := 1; attempt <= 2; attempt++ {
		next, sent, err := f.forwardBatch(ctx, cursor)
		if err == nil || !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("attempt %d: err = %v, want the lpush timeout", attempt, err)
		}
		if next != cursor || sent != 0 {
			t.Fatalf("attempt %d: cursor %d -> %d, sent %d; the batch must stay in the spool", attempt, cursor, next, sent)
		}
		if saved, _ := f.spool.LoadCursor(); saved != cursor {
			t.Fatalf("attempt %d: saved cursor = %d, want %d", attempt, saved, cursor)
		}
	}

	next, sent, err := f.forwardBatch(ctx, cursor)
	if err != nil || sent != n {
		t.Fatalf("retry: sent %d, err %v, want %d and no error", sent, err, n)
	}
	if next <= cursor {
		t.Errorf("retry left the cursor at %d", next)
	}
	if len(pub.got) != n {
		t.Errorf("queue holds %d spans after the retry, want %d once", len(pub.got), n)
	}
	if failed := failedSpans(t, tally); failed != 0 {
		t.Errorf("ledger failed = %d, a timeout the retry absorbs is not a loss", failed)
	}
	if strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("a stall the retry absorbs logged an ERROR:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), "publish recovered") {
		t.Errorf("recovery was not logged:\n%s", logs.String())
	}
}
