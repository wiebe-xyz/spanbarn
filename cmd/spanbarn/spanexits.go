package main

import (
	"context"
	"log/slog"
	"sync"

	"github.com/wiebe-xyz/spanbarn/internal/ingest"
	"github.com/wiebe-xyz/spanbarn/internal/selfmetrics"
	"github.com/wiebe-xyz/spanbarn/internal/spanexit"
	"github.com/wiebe-xyz/spanbarn/internal/spool"
)

// startSpanExits creates the counter of spans that leave the pipeline without
// being written, and starts its log flush on ctx (#671).
func startSpanExits(ctx context.Context, wg *sync.WaitGroup, logger *slog.Logger) *spanexit.Counter {
	exits := spanexit.New(logger)
	safeGo("span-exits", wg, func() { exits.Run(ctx) })
	return exits
}

// attachSpanExits makes the reader-side parts count what they drop: the ingest
// queue and the spool.
func attachSpanExits(exits *spanexit.Counter, handler *ingest.Handler, sp *spool.Spool) {
	handler.SetExits(exits)
	sp.SetOnDrop(func(n int64) { exits.AddBytes(spanexit.SpoolOverwritten, n) })
}

// byteReasons are the exits counted in bytes, because the spans in a file are
// not decoded where they are dropped.
var byteReasons = map[spanexit.Reason]bool{
	spanexit.SpoolOverwritten:    true,
	spanexit.ShutdownUnforwarded: true,
}

// registerSpanExitMetrics publishes the exit totals as self-metrics, one series
// per reason, so a flat zero shows that a point was watched.
func registerSpanExitMetrics(rec *selfmetrics.Recorder, exits *spanexit.Counter) {
	for _, r := range spanexit.Reasons {
		attrs := map[string]string{"reason": string(r)}
		if byteReasons[r] {
			rec.RegisterCounter("spanbarn.span.exit.bytes", attrs, func() float64 { return float64(exits.Total(r).Bytes) })
			continue
		}
		rec.RegisterCounter("spanbarn.span.exit.spans", attrs, func() float64 { return float64(exits.Total(r).Spans) })
		rec.RegisterCounter("spanbarn.span.exit.traces", attrs, func() float64 { return float64(exits.Total(r).Traces) })
	}
}
