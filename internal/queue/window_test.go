package queue

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// run sends one command through the hook the way the client does, with the
// clock moving by took while the command runs.
func run(h *windowHook, clock *time.Time, name string, took time.Duration, err error) {
	cmd := redis.NewCmd(context.Background(), name)
	next := func(context.Context, redis.Cmder) error {
		*clock = clock.Add(took)
		return err
	}
	_ = h.ProcessHook(next)(context.Background(), cmd)
}

func TestWindowRecordsWhatTheClientSawPerFiveMinutes(t *testing.T) {
	clock := time.Date(2026, 12, 12, 2, 26, 0, 0, time.UTC)
	h := newWindowHook()
	h.now = func() time.Time { return clock }
	q := &RedisQueue{window: h}
	timeout := &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}

	run(h, &clock, "lpush", 20*time.Millisecond, nil)
	run(h, &clock, "lmove", 4*time.Second, nil)
	run(h, &clock, "lmove", time.Millisecond, redis.Nil) // an empty queue is no error
	run(h, &clock, "lrem", time.Millisecond, errors.New("WRONGTYPE"))
	run(h, &clock, "lpush", 3*time.Second, timeout)
	// A block that waits its five seconds out is not latency.
	run(h, &clock, "blmove", 5*time.Second, nil)

	got := q.Window(time.Date(2026, 12, 12, 2, 25, 0, 0, time.UTC))
	want := WindowStats{Commands: 6, Errors: 2, Timeouts: 1, MaxMs: 4000}
	if got != want {
		t.Fatalf("window 02:25 = %+v, want %+v", got, want)
	}
	// Any time inside the window reads the same window.
	if inside := q.Window(time.Date(2026, 12, 12, 2, 29, 59, 0, time.UTC)); inside != want {
		t.Errorf("window read at 02:29:59 = %+v, want %+v", inside, want)
	}
	if other := q.Window(time.Date(2026, 12, 12, 2, 30, 0, 0, time.UTC)); other != (WindowStats{}) {
		t.Errorf("window 02:30 = %+v, want empty", other)
	}
}

// The slot of a window is reused after two hours; a read of the old window must
// not return the new window's counts.
func TestWindowSlotsAreReusedAfterTwoHours(t *testing.T) {
	clock := time.Date(2026, 12, 12, 2, 25, 0, 0, time.UTC)
	h := newWindowHook()
	h.now = func() time.Time { return clock }
	q := &RedisQueue{window: h}

	run(h, &clock, "lpush", time.Millisecond, nil)
	old := time.Date(2026, 12, 12, 2, 25, 0, 0, time.UTC)
	clock = old.Add(windowSlots * windowSeconds * time.Second)
	run(h, &clock, "lpush", time.Millisecond, nil)
	run(h, &clock, "lpush", time.Millisecond, nil)

	if got := q.Window(old); got != (WindowStats{}) {
		t.Errorf("window two hours ago = %+v, want empty after its slot was reused", got)
	}
	if got := q.Window(clock); got.Commands != 2 {
		t.Errorf("current window commands = %d, want 2", got.Commands)
	}
}

func TestWindowRecordsPipelines(t *testing.T) {
	clock := time.Date(2026, 12, 12, 2, 26, 0, 0, time.UTC)
	h := newWindowHook()
	h.now = func() time.Time { return clock }
	q := &RedisQueue{window: h}
	next := func(context.Context, []redis.Cmder) error {
		clock = clock.Add(700 * time.Millisecond)
		return errors.New("EXECABORT")
	}
	_ = h.ProcessPipelineHook(next)(context.Background(), nil)

	got := q.Window(clock)
	if got.Commands != 1 || got.Errors != 1 || got.MaxMs != 700 {
		t.Errorf("window = %+v, want one failed pipeline of 700 ms", got)
	}
}

// The hook sits on the real client, so a dead server shows as errors and a
// working one as commands.
func TestQueueClientFeedsTheWindow(t *testing.T) {
	ctx := context.Background()
	q, mr := newTestQueue(t)
	if _, err := q.Len(ctx); err != nil {
		t.Fatal(err)
	}
	if got := q.Window(time.Now()); got.Commands < 2 || got.Errors != 0 {
		t.Errorf("window with a live server = %+v, want commands and no errors", got)
	}
	mr.Close()
	_, _ = q.Len(ctx)
	if got := q.Window(time.Now()); got.Errors == 0 {
		t.Errorf("window after the server went away = %+v, want errors", got)
	}
}
