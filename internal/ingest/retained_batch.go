package ingest

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// retainedBatch holds the records a handler has taken in and not yet stored. A
// flush the queue refuses keeps its records for the next flush, up to max, so a
// queue that times out for a second or two loses nothing; a longer outage drops
// the oldest beyond max, and that drop is the ERROR line. A timed-out push may
// have landed, so a retry can store a record twice; a duplicate costs less than
// a lost one. The handler's Run goroutine owns it.
type retainedBatch[T any] struct {
	recs     []T
	max      int
	name     string
	logger   *slog.Logger
	insert   func(context.Context, []T) error
	failures flushFailures
	retained bool
}

// newRetainedBatch returns a batch for name ("logs", "metrics"), which words
// its log lines.
func newRetainedBatch[T any](name string, max int, logger *slog.Logger, insert func(context.Context, []T) error) *retainedBatch[T] {
	return &retainedBatch[T]{
		max:      max,
		name:     name,
		logger:   logger,
		insert:   insert,
		failures: flushFailures{logger: logger, msg: name + " insert failed"},
	}
}

// add takes in records for the next flush.
func (b *retainedBatch[T]) add(recs []T) { b.recs = append(b.recs, recs...) }

// size is the number of records waiting.
func (b *retainedBatch[T]) size() int { return len(b.recs) }

// flush stores the waiting records. On failure they stay, beyond max the oldest
// go and are counted.
func (b *retainedBatch[T]) flush() {
	b.failures.report(time.Now(), false)
	if len(b.recs) == 0 {
		return
	}
	if err := b.insert(context.Background(), b.recs); err != nil {
		b.retained = true
		if over := len(b.recs) - b.max; over > 0 {
			b.failures.add(over, err, time.Now())
			b.recs = append(b.recs[:0], b.recs[over:]...)
		}
		return
	}
	if b.retained {
		b.logger.Warn(b.name+" insert recovered after a failed flush", "count", len(b.recs))
		b.retained = false
	}
	b.recs = b.recs[:0]
}

// finish is the last flush before the handler stops: records still waiting
// after it are lost, and are counted. It then writes the failure line that is
// due.
func (b *retainedBatch[T]) finish() {
	b.flush()
	if len(b.recs) > 0 {
		b.failures.add(len(b.recs), errors.New("flush failed at shutdown"), time.Now())
	}
	b.failures.report(time.Now(), true)
}
