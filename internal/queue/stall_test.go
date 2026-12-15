package queue

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestTuneOptionsGivesTheStallPolicyAndKeepsWhatTheURLSet(t *testing.T) {
	opts, err := redis.ParseURL("redis://queue:6379/0")
	if err != nil {
		t.Fatal(err)
	}
	tuneOptions(opts)
	if opts.ReadTimeout != 5*time.Second || opts.WriteTimeout != 5*time.Second || opts.DialTimeout != 5*time.Second {
		t.Errorf("timeouts = %v/%v/%v, want 5 s each", opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout)
	}
	if opts.MaxRetries < 3 {
		t.Errorf("MaxRetries = %d, want at least 3", opts.MaxRetries)
	}
	// Three attempts must span 10 s: with the slowest case of every attempt
	// timing out, two attempts already take 10 s, and a fast failure waits at
	// least minRetryBackoff between attempts.
	if 2*opts.ReadTimeout < 10*time.Second {
		t.Errorf("two timed-out attempts take %v, want at least 10 s", 2*opts.ReadTimeout)
	}
	if opts.MinRetryBackoff < 500*time.Millisecond || opts.MaxRetryBackoff < 4*time.Second {
		t.Errorf("backoff = %v to %v", opts.MinRetryBackoff, opts.MaxRetryBackoff)
	}

	own, err := redis.ParseURL("redis://queue:6379/0?max_retries=2&read_timeout=1s")
	if err != nil {
		t.Fatal(err)
	}
	tuneOptions(own)
	if own.MaxRetries != 2 || own.ReadTimeout != time.Second {
		t.Errorf("URL values replaced: retries %d, read timeout %v", own.MaxRetries, own.ReadTimeout)
	}
}

func TestRecentSumsTheWindowsOfTheLastHour(t *testing.T) {
	clock := time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC)
	h := newWindowHook()
	h.now = func() time.Time { return clock }
	q := &RedisQueue{window: h}
	timeout := &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}

	run(h, &clock, "lpush", 9*time.Second, timeout) // 04:00, inside the last hour at 04:30
	clock = time.Date(2026, 12, 12, 4, 20, 0, 0, time.UTC)
	run(h, &clock, "lpush", 2*time.Second, nil)
	run(h, &clock, "lpush", time.Millisecond, errors.New("LOADING"))
	clock = time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC) // 90 minutes before, outside
	run(h, &clock, "lpush", 30*time.Second, timeout)

	now := time.Date(2026, 12, 12, 4, 30, 0, 0, time.UTC)
	got := q.Recent(now, time.Hour)
	want := WindowStats{Commands: 3, Errors: 2, Timeouts: 1, MaxMs: 9000}
	if got != want {
		t.Errorf("Recent(1h) = %+v, want %+v", got, want)
	}
	if got := q.Recent(now, 5*time.Minute); got != (WindowStats{}) {
		t.Errorf("Recent(5m) at 04:30 = %+v, want empty", got)
	}
	// An hour earlier, the 04:00 and 04:20 windows are still to come.
	want = WindowStats{Commands: 1, Errors: 1, Timeouts: 1, MaxMs: 30000}
	if got := q.Recent(now.Add(-time.Hour), time.Hour); got != want {
		t.Errorf("Recent at 03:30 = %+v, want %+v", got, want)
	}
}

type fakeRecent struct{ stats WindowStats }

func (f *fakeRecent) Recent(time.Time, time.Duration) WindowStats { return f.stats }

func watchWith(stats WindowStats, buf *bytes.Buffer, clock *time.Time) (*StallWatch, *fakeRecent) {
	src := &fakeRecent{stats: stats}
	logger := slog.New(slog.NewTextHandler(buf, nil))
	return newStallWatch(src, DefaultStallThresholds, logger, func() time.Time { return *clock }), src
}

func TestStallWatchStaysQuietBelowTheThresholds(t *testing.T) {
	var buf bytes.Buffer
	clock := time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC)
	w, _ := watchWith(WindowStats{Commands: 900, Errors: 10, Timeouts: 10, MaxMs: 30000}, &buf, &clock)
	if w.Check() || buf.Len() != 0 {
		t.Errorf("alerted at the thresholds (not over them): %q", buf.String())
	}
}

// Production on 2026-12-13 and 14 (#693) held round trips of 6 to 13 s with no
// failed command and at most four failed commands in an hour. The retries
// absorbed those, so they file nothing.
func TestStallWatchStaysQuietOnAStallTheRetriesAbsorbed(t *testing.T) {
	for name, stats := range map[string]WindowStats{
		"slow success": {Commands: 1051, MaxMs: 12890},
		"few failures": {Commands: 18095, Errors: 4, Timeouts: 4, MaxMs: 9846},
	} {
		var buf bytes.Buffer
		clock := time.Date(2026, 12, 14, 19, 23, 0, 0, time.UTC)
		w, _ := watchWith(stats, &buf, &clock)
		if w.Check() || buf.Len() != 0 {
			t.Errorf("%s: alerted on an absorbed stall: %q", name, buf.String())
		}
	}
}

func TestStallWatchAlertsOnASlowRoundTripOrManyTimeouts(t *testing.T) {
	for name, stats := range map[string]WindowStats{
		"slow":     {Commands: 100, MaxMs: 30001},
		"timeouts": {Commands: 100, Errors: 11, Timeouts: 11, MaxMs: 3000},
	} {
		var buf bytes.Buffer
		clock := time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC)
		w, _ := watchWith(stats, &buf, &clock)
		if !w.Check() {
			t.Errorf("%s: no alert", name)
			continue
		}
		out := buf.String()
		if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "stalls out of hand") {
			t.Errorf("%s: log = %q, want an ERROR naming the stalls", name, out)
		}
	}
}

func TestStallWatchAlertsOncePerHour(t *testing.T) {
	var buf bytes.Buffer
	clock := time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC)
	w, _ := watchWith(WindowStats{Timeouts: 40, MaxMs: 9000}, &buf, &clock)
	if !w.Check() {
		t.Fatal("first check did not alert")
	}
	clock = clock.Add(30 * time.Minute)
	if w.Check() {
		t.Error("alerted again within the hour")
	}
	clock = clock.Add(31 * time.Minute)
	if !w.Check() {
		t.Error("no alert an hour later while the stalls continue")
	}
}

func TestNewStallWatchReadsTheQueueWindow(t *testing.T) {
	q := &RedisQueue{window: newWindowHook()}
	w := NewStallWatch(q, DefaultStallThresholds, nil)
	if w.Check() {
		t.Error("an empty window alerted")
	}
}
