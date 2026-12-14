package main

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// closedRedisURL is a Redis address nothing listens on, so a mode that connects
// to its write queue waits for it, retrying, for as long as the test lets it.
func closedRedisURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return fmt.Sprintf("redis://%s", addr)
}

// A SIGTERM that lands while the writer still waits for Redis is the
// orchestrator ending the pod. Readiness already answers 200 by then, so a
// rollout sends the signal at exactly this point whenever Redis is slow. The
// writer returns nil, not "connect to write queue: context canceled".
func TestWriterStopsCleanlyOnSIGTERMWhileWaitingForRedis(t *testing.T) {
	cfg, addr := modeTestConfig(t)
	cfg.Queue.URL = closedRedisURL(t)
	logger := slog.New(slog.DiscardHandler)
	runModeAndStop(t, addr, "/api/v1/ready", func() error { return runWriterMode(cfg, logger) })
}

// The reader waits for Redis before it listens, so the test waits for the log
// line that says it is waiting, then sends the signal.
func TestReaderStopsCleanlyOnSIGTERMWhileWaitingForRedis(t *testing.T) {
	cfg, _ := modeTestConfig(t)
	cfg.Queue.URL = closedRedisURL(t)
	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))

	result := make(chan error, 1)
	go func() { result <- runReaderMode(cfg, logger) }()

	deadline := time.Now().Add(60 * time.Second)
	for !strings.Contains(logs.String(), "connecting to write queue") {
		select {
		case err := <-result:
			t.Fatalf("the reader returned before it waited for the queue: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the reader never reached the queue wait")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Errorf("the reader returned %v after SIGTERM, want a clean stop", err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the reader did not stop within 60s of SIGTERM")
	}
}
