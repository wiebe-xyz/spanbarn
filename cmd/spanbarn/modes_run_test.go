package main

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/wiebe-xyz/spanbarn/internal/config"
)

// modeTestConfig is a config for starting a whole run mode in a test: temp
// storage, a free loopback port, no gRPC, no self metrics and no ballast file.
func modeTestConfig(t *testing.T) (config.Config, string) {
	t.Helper()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "SPANBARN_") {
			t.Setenv(name, "")
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	dir := t.TempDir()
	t.Setenv("SPANBARN_ADDR", addr)
	t.Setenv("SPANBARN_DB_PATH", filepath.Join(dir, "spanbarn.db"))
	t.Setenv("SPANBARN_SPOOL_DIR", filepath.Join(dir, "spool"))
	t.Setenv("SPANBARN_GRPC_ADDR", "")
	t.Setenv("SPANBARN_SELF_METRICS_DISABLED", "1")
	t.Setenv("SPANBARN_DB_BALLAST_MB", "0")
	t.Setenv("SPANBARN_SQLITE_CACHE_MB", "2")
	t.Setenv("SPANBARN_SQLITE_MMAP_MB", "0")
	t.Setenv("SPANBARN_SQLITE_RO_CACHE_MB", "2")
	t.Setenv("SPANBARN_SQLITE_RO_MMAP_MB", "0")
	t.Setenv("SPANBARN_SESSION_SECRET", "test-session-secret-for-a-mode-run")
	return config.Load(), addr
}

// runModeAndStop starts run, waits until path answers on addr, then ends it with
// the SIGTERM an orchestrator sends, and requires a clean return. The mode
// registers its signal handler before it listens, so the signal reaches the
// mode and not the test process.
func runModeAndStop(t *testing.T, addr, path string, run func() error) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- run() }()

	deadline := time.Now().Add(60 * time.Second)
	for {
		select {
		case err := <-result:
			t.Fatalf("the mode returned before it served: %v", err)
		default:
		}
		resp, err := http.Get("http://" + addr + path)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the mode never answered 200 on %s%s", addr, path)
		}
		time.Sleep(50 * time.Millisecond)
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Errorf("the mode returned %v after SIGTERM, want a clean stop", err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the mode did not stop within 60s of SIGTERM")
	}
}

// Standalone mode starts every step, serves, and stops on SIGTERM through its
// shutdown order. Before this nothing ran the run function, so a step that
// failed to start or hung on stop showed only in a deploy.
func TestRunStandaloneServesAndStopsOnSIGTERM(t *testing.T) {
	cfg, addr := modeTestConfig(t)
	logger := slog.New(slog.DiscardHandler)
	runModeAndStop(t, addr, "/api/v1/version", func() error { return runStandalone(cfg, logger) })
}

// Writer mode likewise, against a Redis-compatible server.
func TestRunWriterModeServesAndStopsOnSIGTERM(t *testing.T) {
	mr := miniredis.RunT(t)
	cfg, addr := modeTestConfig(t)
	cfg.RedisQueueURL = fmt.Sprintf("redis://%s", mr.Addr())
	logger := slog.New(slog.DiscardHandler)
	runModeAndStop(t, addr, "/api/v1/ready", func() error { return runWriterMode(cfg, logger) })
}
