package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestPprofLoopbackAcceptsOnlyLoopbackAddresses(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:6060": true, "[::1]:6060": true, "localhost:6060": true,
		":6060": false, "0.0.0.0:6060": false, "10.1.2.3:6060": false, "6060": false, "": false,
	} {
		if got := pprofLoopback(addr); got != want {
			t.Errorf("pprofLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestPprofHandlerServesTheHeapProfile(t *testing.T) {
	ts := httptest.NewServer(pprofHandler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/debug/pprof/heap")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || len(body) == 0 {
		t.Errorf("heap profile = %d with %d bytes, want 200 and a body", resp.StatusCode, len(body))
	}
}

// A non-loopback address starts nothing: the port stays closed.
func TestStartPprofRefusesANonLoopbackAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())
	startPprof(ctx, net.JoinHostPort("0.0.0.0", strconv.Itoa(port)), &wg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer func() { cancel(); wg.Wait() }()
	for i := 0; i < 6; i++ {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 200*time.Millisecond); err == nil {
			c.Close()
			t.Fatal("pprof listens on a wildcard address")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// A loopback address serves pprof until the context ends.
func TestStartPprofServesOnLoopbackUntilCancelled(t *testing.T) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())
	startPprof(ctx, addr, &wg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ {
		if resp, err = http.Get("http://" + addr + "/debug/pprof/heap"); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("pprof never answered on %s: %v", addr, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d, want 200", resp.StatusCode)
	}
	cancel()
	wg.Wait()
}
