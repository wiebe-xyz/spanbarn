package queue

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// windowSeconds matches the span ledger's bucket, so the span ledger alert
	// can ask what the queue client saw while the lost spans were in flight.
	windowSeconds = 300
	// windowSlots keeps two hours: the alert fires about 35 to 50 minutes after
	// the bucket it names.
	windowSlots = 24
)

// WindowStats is what one process saw of the queue during one five-minute
// window. Blocking commands wait by design, so they count toward Commands and
// Errors and stay out of MaxMs.
type WindowStats struct {
	Commands int64
	Errors   int64
	// Timeouts is the part of Errors that were network timeouts, the shape of a
	// reply lost to a stall: the server may or may not have run the command.
	Timeouts int64
	MaxMs    int64
}

type windowSlot struct {
	start int64
	WindowStats
}

// windowHook records the latency and errors of every command a RedisQueue sends.
type windowHook struct {
	mu    sync.Mutex
	slots [windowSlots]windowSlot
	now   func() time.Time
}

func newWindowHook() *windowHook { return &windowHook{now: time.Now} }

func (h *windowHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (h *windowHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		start := h.now()
		err := next(ctx, cmd)
		h.record(start, h.now().Sub(start), isBlocking(cmd.Name()), err)
		return err
	}
}

func (h *windowHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		start := h.now()
		err := next(ctx, cmds)
		h.record(start, h.now().Sub(start), false, err)
		return err
	}
}

func isBlocking(name string) bool {
	return name == "blmove" || name == "brpop" || name == "blpop" || name == "brpoplpush"
}

func (h *windowHook) record(start time.Time, took time.Duration, blocking bool, err error) {
	bucket := start.Unix() / windowSeconds * windowSeconds
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &h.slots[(bucket/windowSeconds)%windowSlots]
	if s.start != bucket {
		*s = windowSlot{start: bucket}
	}
	s.Commands++
	if err != nil && !errors.Is(err, redis.Nil) {
		s.Errors++
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			s.Timeouts++
		}
	}
	if ms := took.Milliseconds(); !blocking && ms > s.MaxMs {
		s.MaxMs = ms
	}
}

// Window returns what this process's queue client saw in the five-minute window
// that starts at the given time, floored to the window. A window older than two
// hours reads as empty.
func (q *RedisQueue) Window(at time.Time) WindowStats {
	bucket := at.Unix() / windowSeconds * windowSeconds
	h := q.window
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.slots[(bucket/windowSeconds)%windowSlots]
	if s.start != bucket {
		return WindowStats{}
	}
	return s.WindowStats
}

// Recent returns what this process's queue client saw during the last d up to
// now, at five-minute granularity: counts are summed over the windows that start
// at or after now-d, and MaxMs is the largest of them. A d beyond the two hours
// kept reads as two hours.
func (q *RedisQueue) Recent(now time.Time, d time.Duration) WindowStats {
	from := now.Add(-d).Unix() / windowSeconds * windowSeconds
	to := now.Unix() / windowSeconds * windowSeconds
	h := q.window
	h.mu.Lock()
	defer h.mu.Unlock()
	var out WindowStats
	for _, s := range h.slots {
		if s.start == 0 || s.start < from || s.start > to {
			continue
		}
		out.Commands += s.Commands
		out.Errors += s.Errors
		out.Timeouts += s.Timeouts
		out.MaxMs = max(out.MaxMs, s.MaxMs)
	}
	return out
}
