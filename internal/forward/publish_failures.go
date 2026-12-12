package forward

import (
	"log/slog"
	"time"
)

const (
	// publishTimeout bounds one Publish call. The queue client retries a command
	// on its own for longer than 10 s, so the call needs room for that.
	publishTimeout = 30 * time.Second

	// sustainedFailure is how long publishes must keep failing before the
	// forwarder reports an ERROR. A stall on the node under the queue Redis ends
	// well inside it, and the spool keeps the batch meanwhile, so a shorter run
	// is a WARN line and a counter in the pod log.
	sustainedFailure = time.Minute

	// failureReportInterval caps the ERROR of one sustained outage at one line
	// per pod per interval.
	failureReportInterval = 5 * time.Minute
)

// publishFailures tracks a run of failed publishes. Run and Drain use it from
// one goroutine.
type publishFailures struct {
	since      time.Time
	attempts   int
	lastReport time.Time
}

// failed records one failed publish at now and returns the level to log it at:
// WARN until the run has lasted sustainedFailure, then ERROR once per
// failureReportInterval and WARN in between.
func (p *publishFailures) failed(now time.Time) slog.Level {
	if p.since.IsZero() {
		p.since = now
	}
	p.attempts++
	if now.Sub(p.since) < sustainedFailure {
		return slog.LevelWarn
	}
	if !p.lastReport.IsZero() && now.Sub(p.lastReport) < failureReportInterval {
		return slog.LevelWarn
	}
	p.lastReport = now
	return slog.LevelError
}

// ok ends a run. It returns how many publishes failed and for how long, with
// attempts 0 when there was no run.
func (p *publishFailures) ok(now time.Time) (attempts int, lasted time.Duration) {
	if p.since.IsZero() {
		return 0, 0
	}
	attempts, lasted = p.attempts, now.Sub(p.since)
	*p = publishFailures{}
	return attempts, lasted
}

func (f *RedisForwarder) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}
