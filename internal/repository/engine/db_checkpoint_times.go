package engine

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"syscall"
	"time"
)

// slowCheckpoint is the time at or above which a periodic checkpoint logs its
// phases. Below it a checkpoint is routine, and at 30s ticks on several files a
// line for each one would outnumber the rest of the writer's log.
const slowCheckpoint = 500 * time.Millisecond

// checkpointTimes is where one periodic checkpoint spent its time. The stored
// writescheduler.job spans cannot show this: a checkpoint holds the writer
// connection outside the write scheduler, so the time lands on whichever job
// started next, as duration with no wait (#431, #370).
type checkpointTimes struct {
	// backfill is the PASSIVE pre-pass on the checkpoint connection. Writes go
	// on beside it.
	backfill time.Duration
	// connWait is the time spent waiting for the writer connection. It holds
	// nothing, so it does not count towards slowCheckpoint.
	connWait time.Duration
	// truncate is the TRUNCATE on the writer connection. Every write to the
	// file waits for it.
	truncate time.Duration
	// vacuum is the incremental vacuum after the reset, also on the writer
	// connection, including any wait for it.
	vacuum   time.Duration
	attempts int
}

// log writes one line when the checkpoint of file took slowCheckpoint or longer.
func (t checkpointTimes) log(log *slog.Logger, file string, walFrames int) {
	if t.backfill+t.truncate+t.vacuum < slowCheckpoint {
		return
	}
	log.Info("slow wal checkpoint",
		"file", filepath.Base(file),
		"backfill_ms", t.backfill.Milliseconds(),
		"conn_wait_ms", t.connWait.Milliseconds(),
		"truncate_ms", t.truncate.Milliseconds(),
		"vacuum_ms", t.vacuum.Milliseconds(),
		"attempts", t.attempts,
		"wal_frames", walFrames,
	)
}

// vacuumPages is how many freed pages (~20 MiB) one checkpoint reclaims at
// most, and vacuumStep how many of them one statement takes (~2 MiB). A
// statement holds the writer connection until it ends, and a waiting write runs
// between two of them. As a single statement the vacuum held the connection
// 12.6 s on production while a one-row update waited (#422).
const (
	vacuumPages = 5000
	vacuumStep  = 500
)

// vacuumBelowFreeShare is the share of the volume that must be free for a
// checkpoint to leave freed pages in the file. SQLite reuses them for new rows,
// so returning them buys nothing while there is room, and it costs random I/O on
// the writer: with 2.9M free pages one checkpoint's vacuum took 162 s and the
// staging flush stood still behind it (#780). It matches the retention ladder's
// elevated level (75% used).
const vacuumBelowFreeShare = 0.25

// volumeFreeShare reports the free share of the volume that holds path, false
// when it cannot be read. A variable so tests do not depend on the host's disk.
var volumeFreeShare = func(path string) (float64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(filepath.Dir(path), &st); err != nil || st.Blocks == 0 {
		return 0, false
	}
	return float64(st.Bavail) / float64(st.Blocks), true
}

// vacuumFreed reclaims freed pages after a checkpoint when the volume is short
// of room, or cannot be measured. It is a no-op when auto_vacuum != INCREMENTAL
// (i.e. before migration 018 has run).
func (d *DB) vacuumFreed(ctx context.Context, times *checkpointTimes) {
	if share, ok := volumeFreeShare(d.path); ok && d.path != "" && share > vacuumBelowFreeShare {
		return
	}
	start := time.Now()
	d.vacuumInSteps(ctx, func() {})
	times.vacuum += time.Since(start)
}

// vacuumInSteps reclaims up to vacuumPages freed pages, vacuumStep at a time,
// and calls between after each step, with the connection released. It stops
// when the freelist is empty or a statement fails; the next checkpoint goes on.
func (d *DB) vacuumInSteps(ctx context.Context, between func()) {
	step := fmt.Sprintf("PRAGMA main.incremental_vacuum(%d)", vacuumStep)
	for taken := 0; taken < vacuumPages; taken += vacuumStep {
		var free int
		if err := d.QueryRowContext(ctx, "PRAGMA main.freelist_count").Scan(&free); err != nil || free == 0 {
			return
		}
		if _, err := d.ExecContext(ctx, step); err != nil {
			return
		}
		between()
	}
}
