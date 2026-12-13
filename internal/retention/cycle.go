package retention

import (
	"time"

	"go.opentelemetry.io/otel/trace"
)

// cycle is one retention run: the effective config, the age cutoffs worked out
// once from it, the counters the phases fill in and the span they report on.
// The phases take the cycle and read the pieces they need.
type cycle struct {
	cfg   Config
	cut   cycleCutoffs
	stats cycleStats
	span  trace.Span
}

func newCycle(cfg Config, now time.Time, span trace.Span) *cycle {
	return &cycle{cfg: cfg, cut: newCycleCutoffs(now, cfg), span: span}
}
