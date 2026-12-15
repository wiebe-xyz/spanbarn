package forward

import (
	"context"
	"errors"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/spanexit"
)

// A batch the queue refuses at maxmemory is gone. It counts as an exit at the
// publish, with its spans and traces, besides the ledger's failed count (#671).
func TestRedisForwarderCountsADroppedBatchAsAnExit(t *testing.T) {
	n := defaultBatchSize + 3
	f, _, _ := droppingForwarder(t, n)
	exits := spanexit.New(quiet())
	f.SetExits(exits)

	if _, err := f.Drain(context.Background()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if got := exits.Total(spanexit.PublishDropped); got.Spans != int64(n) || got.Traces < 1 {
		t.Errorf("publish exits = %+v, want %d spans in at least 1 trace", got, n)
	}
}

// A shutdown drain that cannot publish leaves the spool to go with the pod. The
// bytes it leaves are the size of that loss.
func TestRedisForwarderCountsWhatTheShutdownDrainLeaves(t *testing.T) {
	sp := spoolWith(t, 5)
	f := &RedisForwarder{spool: sp, queue: &fakePublisher{fail: errors.New("queue: lpush: i/o timeout")}, logger: quiet()}
	exits := spanexit.New(quiet())
	f.SetExits(exits)

	if _, err := f.Drain(context.Background()); err == nil {
		t.Fatal("Drain = nil, want the publish error")
	}
	if got := exits.Total(spanexit.ShutdownUnforwarded); got.Bytes != sp.Size() || got.Bytes == 0 {
		t.Errorf("shutdown exits = %+v, want the spool's %d bytes", got, sp.Size())
	}
}
