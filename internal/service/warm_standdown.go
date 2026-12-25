package service

import (
	"context"
	"time"
)

// A warm read holds a WAL snapshot while it runs, and the checkpoint can only
// truncate the log while nobody does. Warm reads run back to back on a busy
// disk left it no such moment: the log stayed past the size that pauses the
// staging flush. The warmer therefore starts no read while the log is that
// large, and goes on once the checkpoint has truncated it.
const warmHoldPoll = 5 * time.Second

// SetWarmHold sets what tells the warmer to stand down. held reports whether
// the write-ahead log is over the size that pauses the staging flush.
func (s *QueryService) SetWarmHold(held func(context.Context) bool) {
	s.warmHold = held
}

// AwaitWarmRoom returns once a warm read may start, and ctx's error when ctx
// ends first.
func (s *QueryService) AwaitWarmRoom(ctx context.Context) error {
	if s.warmHold == nil || !s.warmHold(ctx) {
		return ctx.Err()
	}
	start := time.Now()
	s.logger.Info("warm reads standing down: the write-ahead log is over the flush pause limit")
	poll := s.warmPoll
	if poll == 0 {
		poll = warmHoldPoll
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		if !s.warmHold(ctx) {
			s.logger.Info("warm reads going on", "stood_down", time.Since(start))
			return ctx.Err()
		}
	}
}
