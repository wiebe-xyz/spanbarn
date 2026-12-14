package repository

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
	"github.com/wiebe-xyz/spanbarn/internal/writescheduler"
)

// With logs sharded, main's logs table is dropped once empty. The per-project
// log cap must not fail on the missing table, and has to trim the shard files
// where the rows now live, sparing pinned traces.
func TestDeleteProjectLogsOlderThanOnShardedLogs(t *testing.T) {
	path, store, repo, clock := expiryFixture(t)
	ctx := context.Background()
	const file = "logs-20261004.db"

	// The shard holds the rows; two expiry passes retire and then drop main's
	// emptied table, like production did.
	cut := ShardCutoffs{Logs: clock.Add(-30 * 24 * time.Hour), ErrorLogs: errorLogsSince}
	for _, at := range []time.Time{*clock, clock.Add(engine.ShardDeleteDelay + time.Hour)} {
		if _, err := repo.ExpireShards(ctx, at, cut); err != nil {
			t.Fatal(err)
		}
	}
	if has, err := engine.HasTable(ctx, store.Main.DB, "logs"); err != nil || has {
		t.Fatalf("main still has logs (has=%v err=%v), the fixture does not reproduce the sharded layout", has, err)
	}

	n, err := repo.DeleteProjectLogsOlderThan(ctx, 1, mustTime(t, "2026-10-05T00:00:00Z"))
	if err != nil {
		t.Fatalf("DeleteProjectLogsOlderThan: %v", err)
	}
	if n != 2 {
		t.Errorf("deleted %d logs, want 2 (the error-sampled and the plain trace)", n)
	}
	if got := shardRows(t, path, file, "logs"); got != 1 {
		t.Errorf("shard keeps %d logs, want only the pinned trace", got)
	}

	// Another project's logs and a cutoff before the rows leave them alone.
	if n, err := repo.DeleteProjectLogsOlderThan(ctx, 2, mustTime(t, "2026-10-05T00:00:00Z")); err != nil || n != 0 {
		t.Errorf("other project: deleted %d, err %v, want nothing", n, err)
	}
	if n, err := repo.DeleteProjectLogsOlderThan(ctx, 1, mustTime(t, "2026-10-03T00:00:00Z")); err != nil || n != 0 {
		t.Errorf("early cutoff: deleted %d, err %v, want nothing", n, err)
	}
}

// The shard path used to delete 1000 rows per job with its victim select inside
// the DELETE, unreported. It now runs through the same chunked deleter as main:
// a short read job and then one job per projectLogCapChunk rows, each reporting
// its rows, with pinned traces and other projects spared.
func TestDeleteProjectLogsOnShardRunsInChunksAndReportsRows(t *testing.T) {
	jobRows := recordJobRows(t)
	path := filepath.Join(t.TempDir(), "spanbarn.db")
	clock := mustTime(t, "2026-10-04T10:00:00Z")
	store := openShardedStorage(t, path, &clock)
	repo := ForStorage(store)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const file = "logs-20261004.db"
	insertProjectLogs(t, repo, 1, "", projectLogCapChunk*2+3)
	insertProjectLogs(t, repo, 1, "pin", 1)
	insertProjectLogs(t, repo, 2, "", 1)
	if err := repo.PinTrace(ctx, 1, "pin", "kept"); err != nil {
		t.Fatalf("PinTrace: %v", err)
	}
	stampFile(t, filepath.Join(engine.ShardsDir(path), file), "logs", "2026-10-04 10:00:00")

	s := writescheduler.New()
	store.Shards.SetScheduler(engine.FamilyLogs, s)
	go s.Run(ctx)

	n, err := repo.DeleteProjectLogsOlderThan(ctx, 1, mustTime(t, "2026-10-05T00:00:00Z"))
	if err != nil {
		t.Fatalf("DeleteProjectLogsOlderThan: %v", err)
	}
	if want := int64(projectLogCapChunk*2 + 3); n != want {
		t.Errorf("deleted %d, want %d", n, want)
	}
	label := "DeleteProjectLogsOlderThan:" + engine.FamilyLogs.String()
	if got, want := jobRows()[label], []int64{projectLogCapChunk, projectLogCapChunk, 3}; !slices.Equal(got, want) {
		t.Errorf("%s job rows = %v, want %v", label, got, want)
	}
	if got := shardRows(t, path, file, "logs"); got != 2 {
		t.Errorf("shard keeps %d logs, want the pinned one and the other project's", got)
	}
}
