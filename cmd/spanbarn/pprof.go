package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"sync"
	"time"
)

// pprofLoopback reports whether addr binds a loopback interface. A bare port
// (":6060") or a wildcard host binds every interface and is refused.
func pprofLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// pprofHandler serves the pprof endpoints on a mux of its own, so nothing
// registers them on the API mux.
func pprofHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

// startPprof serves pprof on addr, which must be a loopback address, so the
// next memory spike can be profiled through `kubectl port-forward` without exec
// (#765). An empty addr leaves it off; a non-loopback addr is refused with a
// warning, since an open profile endpoint leaks heap contents.
func startPprof(ctx context.Context, addr string, wg *sync.WaitGroup, logger *slog.Logger) {
	if addr == "" {
		return
	}
	if !pprofLoopback(addr) {
		logger.Warn("pprof not started: the address must be loopback", "addr", addr)
		return
	}
	srv := &http.Server{Addr: addr, Handler: pprofHandler(), ReadHeaderTimeout: 10 * time.Second}
	safeGo("pprof", wg, func() {
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
		}()
		logger.Info("pprof listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Warn("pprof stopped", "error", err)
		}
	})
}
