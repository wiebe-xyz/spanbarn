package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCheckpointTimesLogOnlySlowCheckpoints checks the line is written at
// slowCheckpoint, that waiting for the connection does not count towards it,
// and that the line names the file and each phase.
func TestCheckpointTimesLogOnlySlowCheckpoints(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	checkpointTimes{truncate: slowCheckpoint - 1, connWait: time.Hour}.log(log, "/data/x.db", 0)
	if buf.Len() != 0 {
		t.Fatalf("a checkpoint under the line logged: %s", buf.String())
	}

	checkpointTimes{backfill: 200 * time.Millisecond, truncate: 250 * time.Millisecond, vacuum: 50 * time.Millisecond, attempts: 2}.log(log, "/data/x.db", 7)
	line := buf.String()
	for _, want := range []string{"slow wal checkpoint", "file=x.db", "backfill_ms=200", "truncate_ms=250", "vacuum_ms=50", "attempts=2", "wal_frames=7"} {
		if !strings.Contains(line, want) {
			t.Errorf("line %q lacks %q", line, want)
		}
	}
}

// TestCheckpointTimesCoverEveryPhase checks that a periodic checkpoint reports
// the time of each attempt's backfill and TRUNCATE.
func TestCheckpointTimesCoverEveryPhase(t *testing.T) {
	shortOfRoom(t)
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := NewDB(filepath.Join(t.TempDir(), "cp.db"))
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	// A write leaves frames in the WAL for the checkpoint to reset.
	if _, err := db.Exec("CREATE TABLE t (x); INSERT INTO t VALUES (1)"); err != nil {
		t.Fatalf("write: %v", err)
	}

	backfilled := false
	frames, times := db.checkpointWith(context.Background(), 0, discard, func() {
		backfilled = true
		time.Sleep(time.Millisecond)
	})
	if frames != 0 || !backfilled {
		t.Fatalf("frames = %d, backfilled = %v", frames, backfilled)
	}
	if times.attempts != 1 || times.backfill < time.Millisecond || times.truncate <= 0 || times.vacuum <= 0 {
		t.Fatalf("times = %+v", times)
	}
}

// TestVacuumLetsAWriteRunBetweenSteps checks that the vacuum after a
// checkpoint gives up the single writer connection after every step, that a
// run stops at vacuumPages, and that the next run takes the rest.
func TestVacuumLetsAWriteRunBetweenSteps(t *testing.T) {
	ctx := context.Background()
	db, err := NewDB(filepath.Join(t.TempDir(), "vac.db"))
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := enableIncrementalVacuum(ctx, db.DB); err != nil {
		t.Fatalf("auto_vacuum: %v", err)
	}
	// One row fills about one page, so dropping the table frees more pages
	// than one run takes.
	for _, q := range []string{
		"CREATE TABLE t (x)",
		"CREATE TABLE junk (b BLOB)",
		fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < %d)
			INSERT INTO junk SELECT zeroblob(4000) FROM n`, vacuumPages+2*vacuumStep),
		"DROP TABLE junk",
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	freelist := func() (n int) {
		t.Helper()
		if err := db.QueryRowContext(ctx, "PRAGMA main.freelist_count").Scan(&n); err != nil {
			t.Fatalf("freelist_count: %v", err)
		}
		return n
	}
	free := freelist()
	if free <= vacuumPages {
		t.Fatalf("freelist = %d, want more than %d", free, vacuumPages)
	}

	var after []int
	db.vacuumInSteps(ctx, func() {
		// The handle has one connection: this write gets it only if the
		// vacuum gave it back.
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, err := db.ExecContext(wctx, "INSERT INTO t VALUES (1)"); err != nil {
			t.Fatalf("write between steps: %v", err)
		}
		after = append(after, freelist())
	})
	if len(after) != vacuumPages/vacuumStep {
		t.Fatalf("steps = %d, want %d", len(after), vacuumPages/vacuumStep)
	}
	prev := free
	for _, n := range after {
		if got := prev - n; got <= 0 || got > vacuumStep {
			t.Fatalf("a step took %d pages, want 1 to %d (freelist after each: %v)", got, vacuumStep, after)
		}
		prev = n
	}
	if left := freelist(); left == 0 || left > free-vacuumPages+vacuumStep/10 {
		t.Fatalf("freelist after one run = %d, started at %d", left, free)
	}

	db.vacuumInSteps(ctx, func() {})
	if left := freelist(); left != 0 {
		t.Fatalf("freelist after the second run = %d, want 0", left)
	}
}

// shortOfRoom makes the volume read as nearly full, so a checkpoint vacuums
// whatever the host's disk holds.
func shortOfRoom(t *testing.T) { setVolumeFreeShare(t, 0.05) }

func setVolumeFreeShare(t *testing.T, share float64) {
	t.Helper()
	was := volumeFreeShare
	volumeFreeShare = func(string) (float64, bool) { return share, true }
	t.Cleanup(func() { volumeFreeShare = was })
}

// A checkpoint leaves freed pages in the file while the volume has room (#780),
// and returns them when it is short.
func TestCheckpointVacuumsOnlyWhenTheVolumeIsShort(t *testing.T) {
	ctx := context.Background()
	db, err := NewDB(filepath.Join(t.TempDir(), "v.db"))
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		"PRAGMA auto_vacuum = INCREMENTAL", "VACUUM", "CREATE TABLE junk (b BLOB)",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 200) INSERT INTO junk SELECT zeroblob(4000) FROM n",
		"DELETE FROM junk",
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	freelist := func() (n int) {
		if err := db.QueryRowContext(ctx, "PRAGMA main.freelist_count").Scan(&n); err != nil {
			t.Fatalf("freelist_count: %v", err)
		}
		return n
	}
	free := freelist()
	if free == 0 {
		t.Fatal("no freed pages to test with")
	}
	setVolumeFreeShare(t, 0.6)
	db.vacuumFreed(ctx, &checkpointTimes{})
	if got := freelist(); got != free {
		t.Fatalf("freelist with room on the volume = %d, want %d left alone", got, free)
	}
	setVolumeFreeShare(t, 0.1)
	db.vacuumFreed(ctx, &checkpointTimes{})
	if got := freelist(); got != 0 {
		t.Fatalf("freelist on a short volume = %d, want 0", got)
	}
}
