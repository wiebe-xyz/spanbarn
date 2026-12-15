package queue

import (
	"context"
	"log/slog"
	"time"
)

// StallThresholds is when ssd2 stalls count as out of hand. Below them the
// client counts what it saw and nothing is reported.
type StallThresholds struct {
	// MaxRoundTrip is the slowest non-blocking command the client may see within
	// an hour before the alert fires.
	MaxRoundTrip time.Duration
	// TimeoutsPerHour is the number of network timeouts within an hour above
	// which the alert fires.
	TimeoutsPerHour int64
}

// DefaultStallThresholds is a round trip over 30 s, or more than 10 timeouts in
// an hour. The window times a whole command, retries included, so a round trip
// of 5 to 13 s is a stall the client's retries absorbed: the command succeeded.
// The first values (2026-12-12) were 5 s and 10; two days of production events
// showed fifteen alerts on absorbed stalls with at most four failed commands in
// the hour (#693). Past 30 s a command has used up most of its retry budget, so
// it alerts even when it finally succeeds.
var DefaultStallThresholds = StallThresholds{MaxRoundTrip: 30 * time.Second, TimeoutsPerHour: 10}

const (
	stallWindow = time.Hour
	// stallAlertEvery keeps one sustained stall from filing an event per check.
	stallAlertEvery = time.Hour
	stallCheckEvery = time.Minute
)

type recentSource interface {
	Recent(now time.Time, d time.Duration) WindowStats
}

// StallWatch reports stalls that got out of hand: one ERROR (which files a
// BugBarn issue) when the last hour crossed a threshold, at most once an hour.
type StallWatch struct {
	src       recentSource
	th        StallThresholds
	logger    *slog.Logger
	now       func() time.Time
	lastAlert time.Time
}

// NewStallWatch watches q's client window against th.
func NewStallWatch(q *RedisQueue, th StallThresholds, logger *slog.Logger) *StallWatch {
	return newStallWatch(q, th, logger, time.Now)
}

func newStallWatch(src recentSource, th StallThresholds, logger *slog.Logger, now func() time.Time) *StallWatch {
	if logger == nil {
		logger = slog.Default()
	}
	return &StallWatch{src: src, th: th, logger: logger, now: now}
}

// Check reads the last hour and reports whether it logged the alert.
func (w *StallWatch) Check() bool {
	now := w.now()
	s := w.src.Recent(now, stallWindow)
	over := time.Duration(s.MaxMs)*time.Millisecond > w.th.MaxRoundTrip || s.Timeouts > w.th.TimeoutsPerHour
	if !over || (!w.lastAlert.IsZero() && now.Sub(w.lastAlert) < stallAlertEvery) {
		return false
	}
	w.lastAlert = now
	w.logger.Error("redis queue stalls out of hand",
		"max_round_trip_ms", s.MaxMs, "max_round_trip_threshold_ms", w.th.MaxRoundTrip.Milliseconds(),
		"timeouts_last_hour", s.Timeouts, "timeouts_threshold", w.th.TimeoutsPerHour,
		"errors_last_hour", s.Errors, "commands_last_hour", s.Commands)
	return true
}

// Run checks every minute until ctx ends.
func (w *StallWatch) Run(ctx context.Context) {
	t := time.NewTicker(stallCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Check()
		}
	}
}
