package engine

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log/slog"
	"time"
)

// RunPeriodicCheckpoint blocks until ctx is cancelled, issuing a TRUNCATE WAL
// checkpoint on each tick. When a checkpoint returns busy=1 (a reader snapshot
// blocks full WAL backfill) it retries every retryInterval until the readers
// release or the next full-interval tick arrives.
//
// SQLite calls the busy handler while a TRUNCATE checkpoint waits for readers
// to release the WAL, so with the connection's busy_timeout the checkpoint
// would hold the only writer connection for up to 30s and every write would
// queue behind it (SPA-74, #337). checkpointOnce turns busy_timeout off for the
// attempt, so a reader makes it return busy=1 at once, and the retry here waits
// with the connection released.
//
// Call on the same writer *DB as every other writer. An earlier version used a
// dedicated second connection to avoid queueing behind worker transactions, but
// SQLite still only allows one writer at a time at the file level — a second
// connection just moves the contention from Go's pool into SQLite's lock
// machinery, where a deferred-tx upgrade against this connection's RESERVED
// lock returns SQLITE_BUSY immediately and bypasses busy_timeout (root cause of
// SPA-27). In-process serialisation via MaxOpenConns(1) is cheap because the
// write transactions are tiny (small aggregate upserts, short CRUD txs).
//
// The checkpoint runs unconditionally on every tick. An earlier version skipped
// checkpoints while the Redis write-queue backlog was deep, on the theory that a
// checkpoint competes with backlog-draining writes on the single connection. In
// production the stale backlog kept that gate tripped permanently, so no
// checkpoint ever ran and the WAL bloated to hundreds of MB — which made *every*
// write slow (each op walks the WAL), the exact opposite of the intended effect,
// and even stalled a schema migration on first open. Running it every tick
// keeps the WAL small and writes fast, so there is no gate.
//
// Each attempt starts with a PASSIVE pre-pass on a connection of its own (see
// backfill), so the TRUNCATE on the writer only copies what was written since.
func (d *DB) RunPeriodicCheckpoint(ctx context.Context, interval time.Duration, log *slog.Logger) {
	retryInterval := 5 * time.Second
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.PeriodicCheckpoint(ctx, retryInterval, log)
		}
	}
}

// PeriodicCheckpoint is checkpoint with a backfill before every TRUNCATE
// attempt.
//
// A checkpoint ends in fsync of the WAL and the database file. Run as TRUNCATE
// on the handle's single writer connection, every write to the file waits for
// those fsyncs, and on production's shared disk they take seconds and
// sometimes more than 30s: on 2026-10-23 a third of the writer's slow writes
// started within 3s of a checkpoint tick, and at 14:36Z the writers of four
// files waited 32s to 39s behind checkpoints in fsync (SPA-74, #360).
//
// The TRUNCATE has to stay on the writer. Only a checkpoint that keeps the
// writer out can catch up with it and reset the WAL: with PASSIVE alone, and a
// reader pod scanning the file, production's spans WAL grew from 57 MB to
// 283 MB in 22 minutes (#368, reverted in #369). The backfill moves the bulk of
// the copy, and its fsync, off the writer, so the TRUNCATE has only the frames
// written during the backfill left to copy.
func (d *DB) PeriodicCheckpoint(ctx context.Context, retryInterval time.Duration, log *slog.Logger) int {
	frames, times := d.checkpointWith(ctx, retryInterval, log, func() { d.Backfill(ctx, log) })
	times.log(log, d.path, frames)
	return frames
}

// Backfill runs one PASSIVE checkpoint on the handle's checkpoint connection
// and returns the WAL frames it could not copy, or -1 if it did not run.
// PASSIVE takes no write lock, so writes go on beside it. That keeps it clear
// of SPA-27, where a TRUNCATE on a second connection took the write lock and a
// deferred write transaction on the writer got SQLITE_BUSY at once. A handle
// without a file (in-memory, read-only) has nothing to backfill.
func (d *DB) Backfill(ctx context.Context, log *slog.Logger) int {
	ckpt, err := d.checkpointer()
	if ckpt == nil || err != nil {
		if err != nil {
			log.Warn("wal backfill: open connection", "error", err)
		}
		return -1
	}
	var busy, walFrames, checkpointed int
	if err := ckpt.QueryRowContext(ctx, "PRAGMA main.wal_checkpoint(PASSIVE)").Scan(&busy, &walFrames, &checkpointed); err != nil {
		if ctx.Err() == nil {
			log.Warn("wal backfill error", "error", err)
		}
		return -1
	}
	if walFrames < 0 || checkpointed < 0 {
		// -1 means the file is not in WAL mode.
		return 0
	}
	return walFrames - checkpointed
}

// checkpointer returns the connection the backfill runs on: a pool of one
// connection to the handle's file with no attachments, opened on first use,
// or nil for a handle without a file.
func (d *DB) checkpointer() (*sql.DB, error) {
	if d.path == "" {
		return nil, nil
	}
	d.ckptOnce.Do(func() {
		db, err := sql.Open("sqlite", buildDSN(d.path, false, 1, 0, ""))
		if err != nil {
			d.ckptErr = err
			return
		}
		db.SetMaxOpenConns(1)
		d.ckptDB = db
	})
	return d.ckptDB, d.ckptErr
}

// FinalCheckpoint runs one WAL checkpoint on a fresh context. Call after all
// writers have stopped (e.g. after wg.Wait()) and before db.Close(), so the
// WAL is merged into the main file on every clean shutdown. With
// wal_autocheckpoint(0), db.Close() does not checkpoint automatically.
// It returns the WAL size in frames after the attempt, or -1 if it errored or
// timed out.
func (d *DB) FinalCheckpoint(log *slog.Logger) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return d.Checkpoint(ctx, 0, log)
}

// Checkpoint runs one wal_checkpoint(TRUNCATE) on the handle's own file. Both
// pragmas name main: unqualified, wal_checkpoint would also try every attached
// file, and those are attached read-only and checkpointed by their own writer.
// It returns the WAL size in frames after the attempt (the pragma's `log` column), or -1 if it errored.
// It retries on busy=1 (reader snapshot blocking backfill) so the WAL is
// actually reset once the reader releases.
func (d *DB) Checkpoint(ctx context.Context, retryInterval time.Duration, log *slog.Logger) int {
	frames, _ := d.checkpointWith(ctx, retryInterval, log, func() {})
	return frames
}

// checkpointWith is checkpoint with before run ahead of every attempt. It also
// returns where the attempts spent their time.
func (d *DB) checkpointWith(ctx context.Context, retryInterval time.Duration, log *slog.Logger, before func()) (int, checkpointTimes) {
	var times checkpointTimes
	for {
		times.attempts++
		start := time.Now()
		before()
		times.backfill += time.Since(start)
		busy, walFrames, checkpointed, err := d.checkpointOnce(ctx, &times)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("wal checkpoint error", "error", err)
			}
			return -1, times
		}
		if busy == 0 {
			d.vacuumFreed(ctx, &times)
			return walFrames, times
		}
		log.Debug("wal checkpoint blocked by reader, retrying", "wal_frames", walFrames, "checkpointed", checkpointed)
		if retryInterval == 0 {
			return walFrames, times
		}
		select {
		case <-ctx.Done():
			return walFrames, times
		case <-time.After(retryInterval):
		}
	}
}

// checkpointOnce runs one TRUNCATE checkpoint with busy_timeout off on the
// connection it uses, and restores busy_timeout before the connection goes
// back to the pool.
func (d *DB) checkpointOnce(ctx context.Context, times *checkpointTimes) (busy, walFrames, checkpointed int, err error) {
	start := time.Now()
	conn, err := d.Conn(ctx)
	times.connWait += time.Since(start)
	if err != nil {
		return 0, 0, 0, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = 0"); err != nil {
		return 0, 0, 0, err
	}
	defer func() {
		if _, rerr := conn.ExecContext(context.Background(), fmt.Sprintf("PRAGMA busy_timeout = %d", busyTimeoutMs)); rerr != nil {
			// A connection left without a busy timeout would fail writes
			// with SQLITE_BUSY, so drop it from the pool instead.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			if err == nil {
				err = fmt.Errorf("restore busy_timeout: %w", rerr)
			}
		}
	}()
	start = time.Now()
	err = conn.QueryRowContext(ctx, "PRAGMA main.wal_checkpoint(TRUNCATE)").Scan(&busy, &walFrames, &checkpointed)
	times.truncate += time.Since(start)
	return busy, walFrames, checkpointed, err
}
