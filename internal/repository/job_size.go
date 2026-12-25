package repository

import (
	"sync/atomic"
	"time"
)

// writeJobTarget is how long one expiry delete job should hold the spans
// writer before the staging flush, which outranks it, gets its turn.
const writeJobTarget = time.Second

// jobSize sizes the next delete job from the time the last one ran. A fixed
// row count has no bound on a slow disk: 250 spans held the writer 82 s and 88
// trace summaries 41 s (2026-12-24). The zero value starts at the ceiling.
type jobSize struct{ last atomic.Int64 }

// rows is the size of the next job, at most ceiling.
func (s *jobSize) rows(ceiling int) int {
	if n := int(s.last.Load()); n > 0 && n < ceiling {
		return n
	}
	return ceiling
}

// ran records that a job of rows rows took took: a slow one shrinks the next
// in proportion, down to floor, and a fast one doubles it, up to ceiling.
func (s *jobSize) ran(rows int, took time.Duration, floor, ceiling int) {
	next := rows
	switch {
	case took > writeJobTarget:
		next = int(int64(rows) * int64(writeJobTarget) / int64(took))
	case took < writeJobTarget/2:
		next = 2 * rows
	}
	s.last.Store(int64(min(max(next, floor), ceiling)))
}
