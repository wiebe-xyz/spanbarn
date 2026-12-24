package main

import (
	"context"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/worker"
)

// walBytesReader reads the size of the write-ahead log files.
func walBytesReader(repo *repository.Repository, dbPath string) func(context.Context) (int64, bool) {
	return func(ctx context.Context) (int64, bool) {
		space, err := repo.DBSpace(ctx, dbPath)
		if err != nil || !space.Measured() {
			return 0, false
		}
		return space.WALBytes, true
	}
}

// walOverFlushPause reports whether the log is over the size that pauses the
// staging flush, the signal for the cache warmers to stand down.
func walOverFlushPause(repo *repository.Repository, dbPath string) func(context.Context) bool {
	read := walBytesReader(repo, dbPath)
	return func(ctx context.Context) bool {
		size, ok := read(ctx)
		return ok && size >= worker.DefaultPauseAtWALBytes
	}
}
