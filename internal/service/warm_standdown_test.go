package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

func TestAwaitWarmRoomWaitsUntilTheHoldClears(t *testing.T) {
	asked := 0
	s := &QueryService{logger: slog.New(slog.DiscardHandler), warmPoll: time.Millisecond}
	s.SetWarmHold(func(context.Context) bool { asked++; return asked < 3 })
	if err := s.AwaitWarmRoom(t.Context()); err != nil {
		t.Fatalf("AwaitWarmRoom = %v, want room", err)
	}
	if asked != 3 {
		t.Fatalf("hold asked %d times, want 3", asked)
	}
}

func TestAwaitWarmRoomEndsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s := &QueryService{logger: slog.New(slog.DiscardHandler), warmPoll: time.Millisecond}
	s.SetWarmHold(func(context.Context) bool { cancel(); return true })
	if err := s.AwaitWarmRoom(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("AwaitWarmRoom = %v, want context.Canceled", err)
	}
}

func TestAwaitWarmRoomWithoutAHoldDoesNotWait(t *testing.T) {
	if err := (&QueryService{}).AwaitWarmRoom(t.Context()); err != nil {
		t.Fatalf("AwaitWarmRoom = %v, want room", err)
	}
}
